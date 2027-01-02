package org.ombrine.browser;

import android.app.Activity;
import android.app.AlertDialog;
import android.app.PendingIntent;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.hardware.usb.UsbDevice;
import android.hardware.usb.UsbManager;
import android.nfc.NfcAdapter;
import android.nfc.Tag;
import android.nfc.tech.IsoDep;
import android.os.Build;
import android.os.Handler;
import android.os.Looper;
import android.text.InputType;
import android.view.ViewGroup;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.TextView;

import java.util.List;
import java.util.concurrent.atomic.AtomicBoolean;

/**
 * Runs one WebAuthn get() against a YubiKey (or any FIDO2 key) over NFC or USB, with a dialog.
 * No Google Play Services: talks CTAP2 directly.
 */
public final class SecurityKey {

    public interface Callback {
        void onSuccess(Ctap2.Assertion a);

        void onError(String name, String message);
    }

    private static final String ACTION_USB_PERMISSION = "org.ombrine.browser.LOGIN_USB_PERMISSION";

    private final Activity act;
    private final String rpId;
    private final byte[] clientDataHash;
    private final List<byte[]> allowIds;
    private final boolean needPin;
    private final Callback cb;
    private final Handler main = new Handler(Looper.getMainLooper());
    private final AtomicBoolean done = new AtomicBoolean(false);
    private final AtomicBoolean busy = new AtomicBoolean(false);

    private AlertDialog dialog;
    private TextView status;
    private EditText pinField;
    private volatile String pinValue = null;
    private NfcAdapter nfc;
    private BroadcastReceiver usbReceiver;
    private Runnable usbPoll;

    public SecurityKey(Activity act, String rpId, byte[] clientDataHash, List<byte[]> allowIds,
                       boolean needPin, Callback cb) {
        this.act = act;
        this.rpId = rpId;
        this.clientDataHash = clientDataHash;
        this.allowIds = allowIds;
        this.needPin = needPin;
        this.cb = cb;
    }

    public void start() {
        LinearLayout box = new LinearLayout(act);
        box.setOrientation(LinearLayout.VERTICAL);
        int pad = (int) (20 * act.getResources().getDisplayMetrics().density);
        box.setPadding(pad, pad / 2, pad, 0);
        status = new TextView(act);
        status.setTextSize(16);
        status.setText("Sign in to " + rpId + "\n\nHold your security key against the back of the phone, "
                + "or plug it in and touch it when it blinks.");
        box.addView(status);
        {
            pinField = new EditText(act);
            pinField.setHint(needPin ? "Security key PIN (required by this site)"
                    : "Security key PIN (leave empty unless asked)");
            pinField.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_PASSWORD);
            pinField.addTextChangedListener(new android.text.TextWatcher() {
                public void beforeTextChanged(CharSequence c, int a, int b, int d) {}
                public void onTextChanged(CharSequence c, int a, int b, int d) {}
                public void afterTextChanged(android.text.Editable e) { pinValue = e.toString(); }
            });
            box.addView(pinField, new LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT,
                    ViewGroup.LayoutParams.WRAP_CONTENT));
        }
        dialog = new AlertDialog.Builder(act)
                .setTitle("Security key")
                .setView(box)
                .setCancelable(false)
                .setNegativeButton("Cancel", new android.content.DialogInterface.OnClickListener() {
                    @Override
                    public void onClick(android.content.DialogInterface d, int w) {
                        finish(null, "NotAllowedError", "Cancelled");
                    }
                })
                .create();
        dialog.show();

        nfc = NfcAdapter.getDefaultAdapter(act);
        if (nfc != null && nfc.isEnabled()) {
            nfc.enableReaderMode(act, new NfcAdapter.ReaderCallback() {
                @Override
                public void onTagDiscovered(Tag tag) {
                    IsoDep iso = IsoDep.get(tag);
                    if (iso != null) runNfc(iso);
                }
            }, NfcAdapter.FLAG_READER_NFC_A | NfcAdapter.FLAG_READER_NFC_B
                    | NfcAdapter.FLAG_READER_SKIP_NDEF_CHECK | NfcAdapter.FLAG_READER_NO_PLATFORM_SOUNDS, null);
        } else if (nfc != null) {
            appendStatus("(NFC is off. Turn it on to tap the key, or use USB.)");
        }

        final UsbManager usb = (UsbManager) act.getSystemService(Context.USB_SERVICE);
        if (usb != null) {
            usbReceiver = new BroadcastReceiver() {
                @Override
                public void onReceive(Context c, Intent i) {
                    UsbDevice dev = i.getParcelableExtra(UsbManager.EXTRA_DEVICE);
                    if (ACTION_USB_PERMISSION.equals(i.getAction())) {
                        if (dev != null && i.getBooleanExtra(UsbManager.EXTRA_PERMISSION_GRANTED, false)) {
                            runUsb(usb, dev);
                        } else {
                            appendStatus("USB permission denied.");
                        }
                    }
                }
            };
            IntentFilter f = new IntentFilter(ACTION_USB_PERMISSION);
            if (Build.VERSION.SDK_INT >= 33) act.registerReceiver(usbReceiver, f, Context.RECEIVER_NOT_EXPORTED);
            else act.registerReceiver(usbReceiver, f);
            usbPoll = new Runnable() {
                boolean asked = false;

                @Override
                public void run() {
                    if (done.get()) return;
                    if (!busy.get()) {
                        for (UsbDevice dev : usb.getDeviceList().values()) {
                            if (UsbCtap.findFidoInterface(dev) == null) continue;
                            if (usb.hasPermission(dev)) {
                                runUsb(usb, dev);
                                return;
                            } else if (!asked) {
                                asked = true;
                                Intent pi = new Intent(ACTION_USB_PERMISSION).setPackage(act.getPackageName());
                                int flags = Build.VERSION.SDK_INT >= 31 ? PendingIntent.FLAG_MUTABLE : 0;
                                usb.requestPermission(dev, PendingIntent.getBroadcast(act, 0, pi, flags));
                            }
                        }
                    }
                    main.postDelayed(this, 700);
                }
            };
            main.post(usbPoll);
        }
    }


    private void runNfc(final IsoDep iso) {
        if (needPin && (pinValue == null || pinValue.isEmpty())) {
            setStatus("This site requires your security key PIN. Enter it above, then tap or reconnect the key.");
            return;
        }
        if (!busy.compareAndSet(false, true)) return;
        setStatus("Key detected over NFC. Keep holding it…");
        final String pin = readPinSync();
        new Thread(new Runnable() {
            @Override
            public void run() {
                NfcCtap t = null;
                try {
                    t = NfcCtap.open(iso);
                    Ctap2.Assertion a;
                    try {
                        a = new Ctap2(t).getAssertion(rpId, clientDataHash, allowIds, pin);
                    } catch (NfcCtap.Ctap2Unsupported u) {
                        a = t.u2fAuthenticate(rpId, clientDataHash, allowIds);
                    }
                    finish(a, null, null);
                } catch (Exception e) {
                    retryable(e);
                } finally {
                    if (t != null) t.close();
                    busy.set(false);
                }
            }
        }).start();
    }

    private void runUsb(final UsbManager usb, final UsbDevice dev) {
        if (needPin && (pinValue == null || pinValue.isEmpty())) {
            setStatus("This site requires your security key PIN. Enter it above, then tap or reconnect the key.");
            return;
        }
        if (!busy.compareAndSet(false, true)) return;
        setStatus("Key connected over USB. Touch it when it blinks…");
        final String pin = readPinSync();
        new Thread(new Runnable() {
            @Override
            public void run() {
                UsbCtap t = null;
                try {
                    t = new UsbCtap(usb, dev);
                    Ctap2.Assertion a = new Ctap2(t).getAssertion(rpId, clientDataHash, allowIds, pin);
                    finish(a, null, null);
                } catch (Exception e) {
                    retryable(e);
                    main.postDelayed(usbPoll, 1500);
                } finally {
                    if (t != null) t.close();
                    busy.set(false);
                }
            }
        }).start();
    }

    private String readPinSync() {
        return pinValue;
    }

    private void retryable(Exception e) {
        String msg = e.getMessage() == null ? e.toString() : e.getMessage();
        if (e instanceof Ctap2.CtapException) {
            int s = ((Ctap2.CtapException) e).status;
            if (s == 0x2E) {
                if ((allowIds == null || allowIds.isEmpty()) && (pinValue == null || pinValue.isEmpty())) {
                    // passkeys often need the PIN before the key will reveal them
                    setStatus("No passkey found without the PIN. Enter your security key PIN above, then tap again.");
                    return;
                }
                finish(null, "NotAllowedError", msg);
                return;
            }
            if (s == 0x36 || s == 0x35) {
                setStatus(msg + "\n\nEnter your PIN above, then tap or reconnect the key.");
                return;
            }
        }
        setStatus(msg + "\n\nTry again: tap or reconnect the key.");
    }

    private void setStatus(final String s) {
        main.post(new Runnable() {
            @Override
            public void run() {
                if (status != null) status.setText(s);
            }
        });
    }

    private void appendStatus(final String s) {
        main.post(new Runnable() {
            @Override
            public void run() {
                if (status != null) status.append("\n\n" + s);
            }
        });
    }

    private void finish(final Ctap2.Assertion a, final String errName, final String errMsg) {
        if (!done.compareAndSet(false, true)) return;
        main.post(new Runnable() {
            @Override
            public void run() {
                cleanup();
                if (a != null) cb.onSuccess(a);
                else cb.onError(errName, errMsg);
            }
        });
    }

    public void cancel() {
        finish(null, "AbortError", "Aborted");
    }

    private void cleanup() {
        try {
            if (nfc != null) nfc.disableReaderMode(act);
        } catch (Exception ignored) {
        }
        if (usbReceiver != null) {
            try {
                act.unregisterReceiver(usbReceiver);
            } catch (Exception ignored) {
            }
        }
        if (usbPoll != null) main.removeCallbacks(usbPoll);
        if (dialog != null && dialog.isShowing()) dialog.dismiss();
    }
}
