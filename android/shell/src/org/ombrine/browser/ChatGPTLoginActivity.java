package org.ombrine.browser;

import android.app.Activity;
import android.graphics.Bitmap;
import android.net.Uri;
import android.os.Bundle;
import android.util.Base64;
import android.view.WindowManager;
import android.webkit.CookieManager;
import android.webkit.WebMessage;
import android.webkit.WebMessagePort;
import android.webkit.WebResourceRequest;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.LinearLayout;
import android.widget.Button;
import android.widget.TextView;
import org.json.JSONArray;
import org.json.JSONObject;
import java.io.ByteArrayOutputStream;
import java.io.InputStream;
import java.net.InetSocketAddress;
import java.net.Proxy;
import java.net.Socket;
import java.nio.charset.StandardCharsets;
import java.security.SecureRandom;
import java.util.ArrayList;
import java.util.List;

/** A dedicated sign-in surface, not a general-purpose or privileged browser tab. */
public final class ChatGPTLoginActivity extends Activity {
    private static final String AUTH = "auth.openai.com";
    private static final Uri AUTH_ORIGIN = Uri.parse("https://" + AUTH);
    private static boolean dataDirectorySet;
    private WebView web;
    private TextView banner;
    private Button close;
    private Uri callback;
    private String state, script;
    private SecurityKey key;
    private int keyRequest;
    private WebMessagePort port;
    private int generation;
    private boolean done;

    private static boolean https(Uri uri) {
        return uri != null && "https".equals(uri.getScheme()) && uri.getUserInfo() == null
                && (uri.getPort() == -1 || uri.getPort() == 443)
                && (AUTH.equals(uri.getHost()) || "chatgpt.com".equals(uri.getHost())
                || "openai.com".equals(uri.getHost()) || "www.openai.com".equals(uri.getHost()));
    }

    private static boolean auth(Uri uri) { return https(uri) && AUTH.equals(uri.getHost()); }
    private static boolean loopback(Uri uri) {
        return uri != null && "http".equals(uri.getScheme()) && "127.0.0.1".equals(uri.getHost())
                && uri.getUserInfo() == null && uri.getPort() > 0 && uri.getPort() <= 65535
                && "/auth/callback".equals(uri.getEncodedPath()) && uri.getFragment() == null;
    }
    private static String b64(byte[] b) { return Base64.encodeToString(b, Base64.NO_PADDING | Base64.NO_WRAP | Base64.URL_SAFE); }
    private static byte[] unb64(String s, int max) {
        if (s.length() > max * 2 || !s.matches("[A-Za-z0-9_-]+")) throw new IllegalArgumentException();
        byte[] b = Base64.decode(s, Base64.NO_PADDING | Base64.NO_WRAP | Base64.URL_SAFE);
        if (b.length == 0 || b.length > max || !b64(b).equals(s)) throw new IllegalArgumentException();
        return b;
    }

    @Override public void onCreate(Bundle saved) {
        super.onCreate(saved);
        getWindow().addFlags(WindowManager.LayoutParams.FLAG_SECURE);
        Uri start = getIntent().getData();
        if (!auth(start) || !"/api/accounts/authorize".equals(start.getEncodedPath())
                || start.toString().length() > 8192 || start.getFragment() != null) { finish(); return; }
        callback = Uri.parse(start.getQueryParameter("redirect_uri") == null ? "" : start.getQueryParameter("redirect_uri"));
        state = start.getQueryParameter("state");
        if (!loopback(callback) || callback.getQuery() != null || state == null || !state.matches("[A-Za-z0-9_-]{43}")) { finish(); return; }
        try {
            if (!dataDirectorySet) { WebView.setDataDirectorySuffix("chatgpt_login"); dataDirectorySet = true; }
            script = loadScript();
            web = new WebView(this);
        } catch (Exception e) { finish(); return; }
        LinearLayout layout = new LinearLayout(this);
        layout.setOrientation(LinearLayout.VERTICAL);
        layout.setFitsSystemWindows(true);
        banner = new TextView(this);
        int pad = (int) (12 * getResources().getDisplayMetrics().density);
        banner.setPadding(pad, pad, pad, pad);
        banner.setText("ChatGPT sign-in · OpenAI\nIf asked for a security key, tap or plug in your key.");
        layout.addView(banner);
        close = new Button(this);
        close.setText("Back to Ombrine");
        close.setVisibility(android.view.View.GONE);
        close.setOnClickListener(new android.view.View.OnClickListener() {
            public void onClick(android.view.View ignored) { onBackPressed(); }
        });
        layout.addView(close);
        layout.addView(web, new LinearLayout.LayoutParams(-1, 0, 1));
        setContentView(layout);
        CookieManager cookies = CookieManager.getInstance();
        cookies.setAcceptCookie(true);
        cookies.setAcceptThirdPartyCookies(web, false);
        WebSettings settings = web.getSettings();
        settings.setJavaScriptEnabled(true);
        settings.setDomStorageEnabled(true);
        settings.setAllowFileAccess(false);
        settings.setAllowContentAccess(false);
        settings.setMixedContentMode(WebSettings.MIXED_CONTENT_NEVER_ALLOW);
        settings.setSupportMultipleWindows(false);
        settings.setJavaScriptCanOpenWindowsAutomatically(false);
        settings.setSaveFormData(false);
        web.setWebViewClient(new WebViewClient() {
            @Override public boolean shouldOverrideUrlLoading(WebView v, WebResourceRequest r) {
                Uri target = r.getUrl();
                if (r.isForMainFrame() && loopback(target)) { complete(target); return true; }
                if (r.isForMainFrame() && !https(target)) showBlocked(target);
                return r.isForMainFrame() ? !https(target) : !"https".equals(target.getScheme());
            }
            @Override public void onPageStarted(WebView v, String url, Bitmap icon) {
                closeChannel();
                Uri target = Uri.parse(url);
                if (loopback(target)) { v.stopLoading(); complete(target); }
                else if (!https(target)) { v.stopLoading(); showBlocked(target); }
            }
            @Override public void onReceivedError(WebView v, WebResourceRequest r, android.webkit.WebResourceError error) {
                if (!r.isForMainFrame() || done) return;
                if (loopback(r.getUrl())) complete(r.getUrl());
                else if (https(r.getUrl())) showFailure("The OpenAI page could not load (WebView error " + error.getErrorCode() + ").");
            }
            @Override public void onPageFinished(WebView v, String url) { installChannel(v, url); }
        });
        cookies.removeAllCookies(new android.webkit.ValueCallback<Boolean>() {
            public void onReceiveValue(Boolean ignored) { if (!done && web != null) web.loadUrl(start.toString()); }
        });
    }

    private String loadScript() throws Exception {
        int id = getResources().getIdentifier("chatgpt_key", "raw", getPackageName());
        try (InputStream in = getResources().openRawResource(id); ByteArrayOutputStream out = new ByteArrayOutputStream()) {
            byte[] buf = new byte[4096]; int n;
            while ((n = in.read(buf)) != -1) { out.write(buf, 0, n); if (out.size() > 32 * 1024) throw new IllegalStateException(); }
            return new String(out.toByteArray(), StandardCharsets.UTF_8);
        }
    }

    private void showBlocked(Uri target) {
        String host = target.getHost();
        // Never show a callback URL, its query, or values supplied by the page.
        String destination = host != null && host.matches("[A-Za-z0-9.-]{1,253}") ? " (" + host + ")" : "";
        showFailure("OpenAI redirected to a destination this sign-in screen does not open" + destination + ".");
    }

    private void showFailure(String reason) {
        banner.setText(reason + " Return to Ombrine to retry or use another browser.");
        close.setVisibility(android.view.View.VISIBLE);
        if (web != null) { web.stopLoading(); web.setVisibility(android.view.View.GONE); }
        closeChannel();
    }

    private void installChannel(WebView view, String url) {
        if (done || port != null || !auth(Uri.parse(url)) || !url.equals(view.getUrl())) return;
        int current = generation;
        byte[] secret = new byte[24]; new SecureRandom().nextBytes(secret);
        String marker = b64(secret);
        view.evaluateJavascript(script.replace("__OMBRINE_CHANNEL__", marker), new android.webkit.ValueCallback<String>() { public void onReceiveValue(String ignored) {
            if (done || web != view || generation != current || !url.equals(view.getUrl()) || port != null) return;
            WebMessagePort[] pair = view.createWebMessageChannel();
            port = pair[0];
            port.setWebMessageCallback(new WebMessagePort.WebMessageCallback() {
                @Override public void onMessage(WebMessagePort channel, WebMessage message) {
                    if (!done && generation == current && port == channel && auth(Uri.parse(String.valueOf(view.getUrl())))) {
                        handleKey(channel, message.getData());
                    }
                }
            });
            view.postWebMessage(new WebMessage(marker, new WebMessagePort[]{pair[1]}), AUTH_ORIGIN);
        }});
    }

    private void closeChannel() {
        generation++;
        WebMessagePort old = port; port = null;
        if (old != null) old.close();
        SecurityKey k = key; key = null;
        if (k != null) k.cancel();
    }

    private void handleKey(WebMessagePort channel, String data) {
        if (data == null || data.length() > 24 * 1024) return;
        int id = 0;
        try {
            JSONObject m = new JSONObject(data);
            id = m.getInt("id");
            if (id <= 0) return;
            if (m.optBoolean("cancel")) { if (key != null && keyRequest == id) key.cancel(); return; }
            if (key != null) { error(channel, id, "NotAllowedError", "A security key request is already open."); return; }
            final int requestID = id;
            JSONObject q = m.getJSONObject("request");
            String rp = q.isNull("rpId") ? AUTH : q.getString("rpId");
            if (!AUTH.equals(rp) && !"openai.com".equals(rp)) { error(channel, id, "SecurityError", "Invalid relying party."); return; }
            String challenge = q.getString("challenge"); unb64(challenge, 1024);
            byte[] clientData = new JSONObject().put("type", "webauthn.get").put("origin", AUTH_ORIGIN.toString())
                    .put("crossOrigin", false).put("challenge", challenge).toString().getBytes(StandardCharsets.UTF_8);
            List<byte[]> allowed = new ArrayList<>();
            JSONArray creds = q.optJSONArray("allowCredentials");
            if (creds != null) {
                if (creds.length() > 16) throw new IllegalArgumentException();
                for (int i = 0; i < creds.length(); i++) allowed.add(unb64(creds.getJSONObject(i).getString("id"), 1024));
            }
            keyRequest = id;
            key = new SecurityKey(this, rp, Ctap2.sha256(clientData), allowed, "required".equals(q.optString("userVerification")), new SecurityKey.Callback() {
                @Override public void onSuccess(Ctap2.Assertion a) {
                    if (port != channel || keyRequest != requestID) return;
                    key = null;
                    try {
                        JSONObject result = new JSONObject().put("id", b64(a.credentialId)).put("clientDataJSON", b64(clientData))
                                .put("authenticatorData", b64(a.authenticatorData)).put("signature", b64(a.signature));
                        if (a.userHandle != null) result.put("userHandle", b64(a.userHandle));
                        reply(channel, requestID, true, result);
                    } catch (Exception e) { error(channel, requestID, "UnknownError", "Could not read the security key response."); }
                }
                @Override public void onError(String name, String ignored) {
                    if (port != channel || keyRequest != requestID) return;
                    key = null;
                    error(channel, requestID, name, "Security key request did not complete.");
                }
            });
            key.start();
        } catch (Exception e) { if (id > 0) error(channel, id, "NotAllowedError", "Invalid security key request."); }
    }

    private void error(WebMessagePort channel, int id, String type, String message) {
        try { reply(channel, id, false, new JSONObject().put("name", type).put("message", message)); }
        catch (Exception ignored) { }
    }
    private void reply(WebMessagePort channel, int id, boolean ok, JSONObject data) throws Exception {
        if (!done && port == channel && auth(Uri.parse(String.valueOf(web.getUrl())))) {
            channel.postMessage(new WebMessage(new JSONObject().put("id", id).put("ok", ok).put("payload", data).toString()));
        }
    }

    // The existing Go listener still validates state, code, client ID and PKCE;
    // only the exact pending loopback destination is ever contacted.
    private void complete(Uri uri) {
        if (done) return;
        if (uri.getPort() != callback.getPort() || !state.equals(uri.getQueryParameter("state"))) {
            showFailure("The sign-in return did not match this attempt.");
            return;
        }
        String query = uri.getEncodedQuery();
        if (query == null || query.length() > 8192 || !query.matches("[!-~]+")) {
            showFailure("The sign-in return was incomplete.");
            return;
        }
        done = true; closeChannel(); web.stopLoading(); web.setVisibility(android.view.View.GONE);
        banner.setText("Returning to Ombrine…");
        new Thread(new Runnable() { public void run() {
            String failure = "Ombrine did not receive the sign-in return (callback unavailable).";
            try (Socket conn = new Socket(Proxy.NO_PROXY)) {
                conn.connect(new InetSocketAddress("127.0.0.1", callback.getPort()), 3000);
                conn.setSoTimeout(5000);
                conn.getOutputStream().write(("GET /auth/callback?" + query + " HTTP/1.1\r\nHost: 127.0.0.1:"
                        + callback.getPort() + "\r\nConnection: close\r\n\r\n").getBytes(StandardCharsets.US_ASCII));
                byte[] status = new byte[12]; InputStream in = conn.getInputStream();
                int read = 0, n; while (read < status.length && (n = in.read(status, read, status.length-read)) > 0) read += n;
                if (read == status.length) {
                    String line = new String(status, StandardCharsets.US_ASCII);
                    if (line.equals("HTTP/1.1 200")) failure = null;
                    else if (line.matches("HTTP/1.[01] [0-9]{3}")) failure = "Ombrine did not accept the sign-in return (HTTP " + line.substring(9) + ").";
                }
            } catch (Exception ignored) { }
            final String result = failure;
            runOnUiThread(new Runnable() { public void run() { if (result == null) finish(); else if (!isDestroyed()) showFailure(result); }});
        }}, "ombrine-login-callback").start();
    }

    @Override public void onBackPressed() {
        if (!done && callback != null && web != null) {
            complete(callback.buildUpon().appendQueryParameter("error", "access_denied").appendQueryParameter("state", state).build());
        } else { finish(); }
    }

    @Override protected void onDestroy() {
        done = true; closeChannel();
        if (web != null) {
            web.stopLoading(); web.clearHistory(); web.clearCache(true);
            CookieManager.getInstance().removeAllCookies(null);
            android.webkit.WebStorage.getInstance().deleteAllData();
            web.destroy(); web = null;
        }
        super.onDestroy();
    }
}
