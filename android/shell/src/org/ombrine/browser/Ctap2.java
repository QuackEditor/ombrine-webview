package org.ombrine.browser;

import java.io.IOException;
import java.math.BigInteger;
import java.nio.charset.StandardCharsets;
import java.security.KeyFactory;
import java.security.KeyPair;
import java.security.KeyPairGenerator;
import java.security.MessageDigest;
import java.security.interfaces.ECPublicKey;
import java.security.spec.ECGenParameterSpec;
import java.security.spec.ECPoint;
import java.security.spec.ECPublicKeySpec;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;

import javax.crypto.Cipher;
import javax.crypto.KeyAgreement;
import javax.crypto.Mac;
import javax.crypto.spec.IvParameterSpec;
import javax.crypto.spec.SecretKeySpec;

/** CTAP2 client: authenticatorGetAssertion with optional PIN protocol v1. */
public final class Ctap2 {

    /** A way to send one CTAP2 CBOR command and get "status byte || CBOR" back. */
    public interface Transport {
        byte[] ctapCbor(byte[] request) throws IOException;
    }

    public static final class CtapException extends IOException {
        public final int status;

        CtapException(int status) {
            super(describe(status));
            this.status = status;
        }
    }

    public static final class Assertion {
        public byte[] credentialId;
        public byte[] authenticatorData;
        public byte[] signature;
        public byte[] userHandle;
    }

    public static final int CMD_GET_ASSERTION = 0x02;
    public static final int CMD_GET_INFO = 0x04;
    public static final int CMD_CLIENT_PIN = 0x06;

    private final Transport t;

    public Ctap2(Transport t) {
        this.t = t;
    }

    private Object call(int cmd, Map<Object, Object> params) throws IOException {
        byte[] body = params == null ? new byte[0] : Cbor.encode(params);
        byte[] req = new byte[body.length + 1];
        req[0] = (byte) cmd;
        System.arraycopy(body, 0, req, 1, body.length);
        byte[] resp = t.ctapCbor(req);
        if (resp == null || resp.length == 0) throw new IOException("empty response from security key");
        int status = resp[0] & 0xff;
        if (status != 0) throw new CtapException(status);
        if (resp.length == 1) return null;
        return Cbor.decode(resp, 1, resp.length - 1);
    }

    @SuppressWarnings("unchecked")
    public Map<Object, Object> getInfo() throws IOException {
        return (Map<Object, Object>) call(CMD_GET_INFO, null);
    }

    /**
     * @param allowIds credential ids the site accepts (may be empty for discoverable credentials)
     * @param pin      PIN to use for user verification, or null to skip UV
     */
    @SuppressWarnings("unchecked")
    public Assertion getAssertion(String rpId, byte[] clientDataHash, List<byte[]> allowIds,
                                  String pin) throws IOException {
        byte[] pinAuth = null;
        if (pin != null && pin.length() > 0) {
            byte[] token = getPinToken(pin);
            pinAuth = Arrays.copyOf(hmac(token, clientDataHash), 16);
        }
        Map<Object, Object> p = new LinkedHashMap<Object, Object>();
        p.put(1, rpId);
        p.put(2, clientDataHash);
        if (allowIds != null && !allowIds.isEmpty()) {
            List<Object> list = new ArrayList<Object>();
            for (byte[] id : allowIds) {
                Map<Object, Object> d = new LinkedHashMap<Object, Object>();
                d.put("id", id);
                d.put("type", "public-key");
                list.add(d);
            }
            p.put(3, list);
        }
        Map<Object, Object> opts = new LinkedHashMap<Object, Object>();
        opts.put("up", Boolean.TRUE);
        p.put(5, opts);
        if (pinAuth != null) {
            p.put(6, pinAuth);
            p.put(7, 1);
        }
        Map<Object, Object> r = (Map<Object, Object>) call(CMD_GET_ASSERTION, p);
        if (r == null) throw new IOException("security key returned no assertion");
        Assertion a = new Assertion();
        Map<Object, Object> cred = (Map<Object, Object>) Cbor.get(r, 1);
        if (cred != null) a.credentialId = (byte[]) cred.get("id");
        if (a.credentialId == null && allowIds != null && allowIds.size() == 1) {
            a.credentialId = allowIds.get(0);
        }
        a.authenticatorData = (byte[]) Cbor.get(r, 2);
        a.signature = (byte[]) Cbor.get(r, 3);
        Map<Object, Object> user = (Map<Object, Object>) Cbor.get(r, 4);
        if (user != null) a.userHandle = (byte[]) user.get("id");
        if (a.credentialId == null || a.authenticatorData == null || a.signature == null) {
            throw new IOException("incomplete assertion from security key");
        }
        return a;
    }

    // ---- PIN protocol v1 ----

    @SuppressWarnings("unchecked")
    private byte[] getPinToken(String pin) throws IOException {
        try {
            Map<Object, Object> p = new LinkedHashMap<Object, Object>();
            p.put(1, 1);
            p.put(2, 2); // getKeyAgreement
            Map<Object, Object> r = (Map<Object, Object>) call(CMD_CLIENT_PIN, p);
            Map<Object, Object> cose = (Map<Object, Object>) Cbor.get(r, 1);
            byte[] ax = (byte[]) Cbor.get(cose, -2);
            byte[] ay = (byte[]) Cbor.get(cose, -3);

            KeyPairGenerator kpg = KeyPairGenerator.getInstance("EC");
            kpg.initialize(new ECGenParameterSpec("secp256r1"));
            KeyPair kp = kpg.generateKeyPair();
            ECPublicKey mine = (ECPublicKey) kp.getPublic();
            ECPublicKeySpec theirSpec = new ECPublicKeySpec(
                    new ECPoint(new BigInteger(1, ax), new BigInteger(1, ay)), mine.getParams());
            ECPublicKey theirs = (ECPublicKey) KeyFactory.getInstance("EC").generatePublic(theirSpec);
            KeyAgreement ka = KeyAgreement.getInstance("ECDH");
            ka.init(kp.getPrivate());
            ka.doPhase(theirs, true);
            byte[] shared = sha256(ka.generateSecret());

            byte[] pinHash = Arrays.copyOf(sha256(pin.getBytes(StandardCharsets.UTF_8)), 16);
            byte[] pinHashEnc = aes(Cipher.ENCRYPT_MODE, shared, pinHash);

            Map<Object, Object> myCose = new LinkedHashMap<Object, Object>();
            myCose.put(1, 2);
            myCose.put(3, -25);
            myCose.put(-1, 1);
            myCose.put(-2, fixed32(mine.getW().getAffineX()));
            myCose.put(-3, fixed32(mine.getW().getAffineY()));

            Map<Object, Object> q = new LinkedHashMap<Object, Object>();
            q.put(1, 1);
            q.put(2, 5); // getPINToken
            q.put(3, myCose);
            q.put(6, pinHashEnc);
            Map<Object, Object> tr = (Map<Object, Object>) call(CMD_CLIENT_PIN, q);
            byte[] tokenEnc = (byte[]) Cbor.get(tr, 2);
            return aes(Cipher.DECRYPT_MODE, shared, tokenEnc);
        } catch (IOException e) {
            throw e;
        } catch (Exception e) {
            throw new IOException("PIN exchange failed: " + e.getMessage(), e);
        }
    }

    static byte[] fixed32(BigInteger v) {
        byte[] b = v.toByteArray();
        byte[] out = new byte[32];
        int n = Math.min(32, b.length);
        System.arraycopy(b, b.length - n, out, 32 - n, n);
        return out;
    }

    static byte[] sha256(byte[] b) {
        try {
            return MessageDigest.getInstance("SHA-256").digest(b);
        } catch (Exception e) {
            throw new RuntimeException(e);
        }
    }

    private static byte[] aes(int mode, byte[] key, byte[] data) throws Exception {
        Cipher c = Cipher.getInstance("AES/CBC/NoPadding");
        c.init(mode, new SecretKeySpec(key, "AES"), new IvParameterSpec(new byte[16]));
        return c.doFinal(data);
    }

    private static byte[] hmac(byte[] key, byte[] data) {
        try {
            Mac m = Mac.getInstance("HmacSHA256");
            m.init(new SecretKeySpec(key, "HmacSHA256"));
            return m.doFinal(data);
        } catch (Exception e) {
            throw new RuntimeException(e);
        }
    }

    public static String describe(int status) {
        switch (status) {
            case 0x2E: return "This security key isn't registered with this account.";
            case 0x36: return "This sign-in needs your security key PIN.";
            case 0x31: return "Wrong PIN.";
            case 0x32: return "PIN is blocked. Reset the security key or use another sign-in method.";
            case 0x34: return "Too many wrong PINs. Remove and reinsert the key, then try again.";
            case 0x35: return "This sign-in needs a PIN, but no PIN is set on the security key.";
            case 0x27: return "The security key denied the request.";
            case 0x2F: return "Timed out waiting for a touch on the security key.";
            case 0x01: return "The security key doesn't support this command.";
            default: return String.format("Security key error 0x%02X", status);
        }
    }
}
