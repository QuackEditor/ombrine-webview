package org.ombrine.browser;

import android.nfc.tech.IsoDep;

import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.security.MessageDigest;
import java.util.Arrays;
import java.util.List;

/**
 * CTAP2 over NFC (ISO 7816-4 APDUs with command and response chaining), plus a CTAP1/U2F
 * authenticate fallback for keys or credentials that only speak U2F.
 *
 * Note: SELECT answers "U2F_V2" on keys that support BOTH U2F and FIDO2 (e.g. YubiKey 5 NFC);
 * only FIDO2-only keys answer "FIDO_2_0". So the version string can't gate CTAP2.
 */
public final class NfcCtap implements Ctap2.Transport {
    /** Raw APDU exchange (IsoDep in the app, a fake card in tests). */
    public interface Apdu {
        byte[] transceive(byte[] apdu) throws IOException;
    }

    /** The card rejected the CTAP2 instruction (SW 6D00/6E00): it only supports U2F. */
    public static final class Ctap2Unsupported extends IOException {
        Ctap2Unsupported(int sw) {
            super(String.format("This key doesn't support FIDO2 over NFC (SW %04X)", sw));
        }
    }

    private static final byte[] SELECT_FIDO = {
            0x00, (byte) 0xA4, 0x04, 0x00, 0x08,
            (byte) 0xA0, 0x00, 0x00, 0x06, 0x47, 0x2F, 0x00, 0x01, 0x00};

    private final Apdu card;
    private final IsoDep iso;
    public final String version;

    public static NfcCtap open(final IsoDep iso) throws IOException {
        iso.connect();
        iso.setTimeout(30000);
        return new NfcCtap(new Apdu() {
            @Override
            public byte[] transceive(byte[] apdu) throws IOException {
                return iso.transceive(apdu);
            }
        }, iso);
    }

    public NfcCtap(Apdu card, IsoDep iso) throws IOException {
        this.card = card;
        this.iso = iso;
        byte[] r = card.transceive(SELECT_FIDO);
        int sw = sw(r);
        if (sw != 0x9000) throw new IOException(String.format("FIDO applet not found on this tag (SW %04X)", sw));
        version = new String(r, 0, r.length - 2);
    }

    static int sw(byte[] r) {
        if (r == null || r.length < 2) return 0;
        return ((r[r.length - 2] & 0xff) << 8) | (r[r.length - 1] & 0xff);
    }

    /** Sends an APDU body with command chaining and collects the full response (data only). */
    private byte[] exchange(int cla, int ins, int p1, int p2, byte[] data, boolean ctap) throws IOException {
        byte[] resp = null;
        int off = 0;
        do {
            int n = Math.min(255, data.length - off);
            boolean last = off + n >= data.length;
            byte[] apdu = new byte[5 + n + 1];
            apdu[0] = (byte) (last ? cla : (cla | 0x10));
            apdu[1] = (byte) ins;
            apdu[2] = (byte) p1;
            apdu[3] = (byte) p2;
            apdu[4] = (byte) n;
            System.arraycopy(data, off, apdu, 5, n);
            apdu[5 + n] = 0x00; // Le
            resp = card.transceive(apdu);
            off += n;
            int s = sw(resp);
            if (s == 0x6D00 || s == 0x6E00) throw new Ctap2Unsupported(s);
            if (!last && s != 0x9000) throw new IOException(String.format("NFC chaining failed (SW %04X)", s));
        } while (off < data.length);

        ByteArrayOutputStream out = new ByteArrayOutputStream();
        while (true) {
            int s = sw(resp);
            if (ctap && s == 0x9100) { // CTAP status update (keep-alive): poll with NFCCTAP_GETRESPONSE
                resp = card.transceive(new byte[]{(byte) 0x80, 0x11, 0x00, 0x00, 0x00});
                continue;
            }
            out.write(resp, 0, resp.length - 2);
            if ((s & 0xff00) == 0x6100) {
                resp = card.transceive(new byte[]{0x00, (byte) 0xC0, 0x00, 0x00, (byte) (s & 0xff)});
                continue;
            }
            if (s != 0x9000) throw new SwException(s);
            break;
        }
        return out.toByteArray();
    }

    public static final class SwException extends IOException {
        public final int sw;

        SwException(int sw) {
            super(String.format("NFC error (SW %04X)", sw));
            this.sw = sw;
        }
    }

    @Override
    public byte[] ctapCbor(byte[] request) throws IOException {
        return exchange(0x80, 0x10, 0x00, 0x00, request, true);
    }

    /** CTAP1/U2F authenticate. Needs credential ids (U2F has no discoverable credentials). */
    public Ctap2.Assertion u2fAuthenticate(String rpId, byte[] clientDataHash, List<byte[]> allowIds) throws IOException {
        if (allowIds == null || allowIds.isEmpty()) {
            throw new IOException("This key only supports U2F, which can't do passkey sign-in. Use “Try another way” "
                    + "and choose security key, or enter your email first.");
        }
        byte[] appParam = Ctap2.sha256(rpId.getBytes("UTF-8"));
        for (byte[] kh : allowIds) {
            ByteArrayOutputStream d = new ByteArrayOutputStream();
            d.write(clientDataHash, 0, 32);
            d.write(appParam, 0, 32);
            d.write(kh.length);
            d.write(kh, 0, kh.length);
            byte[] r;
            try {
                r = exchange(0x00, 0x02, 0x03, 0x00, d.toByteArray(), false);
            } catch (SwException e) {
                if (e.sw == 0x6A80) continue; // not this key's credential
                if (e.sw == 0x6985) throw new IOException("Touch the key (user presence required) and try again.");
                throw e;
            }
            if (r.length < 6) throw new IOException("Short U2F response");
            Ctap2.Assertion a = new Ctap2.Assertion();
            a.credentialId = kh;
            byte[] ad = new byte[37];
            System.arraycopy(appParam, 0, ad, 0, 32);
            ad[32] = r[0];                       // flags (user presence)
            System.arraycopy(r, 1, ad, 33, 4);   // counter
            a.authenticatorData = ad;
            a.signature = Arrays.copyOfRange(r, 5, r.length);
            return a;
        }
        throw new Ctap2.CtapException(0x2E);
    }

    public void close() {
        if (iso == null) return;
        try {
            iso.close();
        } catch (IOException ignored) {
        }
    }

    static byte[] sha256(byte[] b) throws Exception {
        return MessageDigest.getInstance("SHA-256").digest(b);
    }
}
