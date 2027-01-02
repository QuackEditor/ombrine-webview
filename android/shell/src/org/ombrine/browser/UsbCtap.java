package org.ombrine.browser;

import android.hardware.usb.UsbConstants;
import android.hardware.usb.UsbDevice;
import android.hardware.usb.UsbDeviceConnection;
import android.hardware.usb.UsbEndpoint;
import android.hardware.usb.UsbInterface;
import android.hardware.usb.UsbManager;

import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.security.SecureRandom;
import java.util.Arrays;

/** CTAP2 over USB HID (CTAPHID framing, 64-byte reports). */
public final class UsbCtap implements Ctap2.Transport {
    private static final int CMD_INIT = 0x86;
    private static final int CMD_CBOR = 0x90;
    private static final int CMD_KEEPALIVE = 0xBB;
    private static final int CMD_ERROR = 0xBF;

    private final UsbDeviceConnection conn;
    private final UsbInterface iface;
    private final UsbEndpoint in;
    private final UsbEndpoint out;
    private final int packetSize;
    private byte[] cid = {(byte) 0xff, (byte) 0xff, (byte) 0xff, (byte) 0xff};

    /** Finds the FIDO HID interface: HID class with both interrupt IN and OUT endpoints. */
    public static UsbInterface findFidoInterface(UsbDevice dev) {
        for (int i = 0; i < dev.getInterfaceCount(); i++) {
            UsbInterface f = dev.getInterface(i);
            if (f.getInterfaceClass() != UsbConstants.USB_CLASS_HID) continue;
            boolean hasIn = false, hasOut = false;
            for (int e = 0; e < f.getEndpointCount(); e++) {
                UsbEndpoint ep = f.getEndpoint(e);
                if (ep.getType() != UsbConstants.USB_ENDPOINT_XFER_INT) continue;
                if (ep.getDirection() == UsbConstants.USB_DIR_IN) hasIn = true;
                else hasOut = true;
            }
            if (hasIn && hasOut) return f;
        }
        return null;
    }

    public UsbCtap(UsbManager mgr, UsbDevice dev) throws IOException {
        iface = findFidoInterface(dev);
        if (iface == null) throw new IOException("No FIDO interface on " + dev.getProductName());
        UsbEndpoint i = null, o = null;
        for (int e = 0; e < iface.getEndpointCount(); e++) {
            UsbEndpoint ep = iface.getEndpoint(e);
            if (ep.getType() != UsbConstants.USB_ENDPOINT_XFER_INT) continue;
            if (ep.getDirection() == UsbConstants.USB_DIR_IN) i = ep;
            else o = ep;
        }
        in = i;
        out = o;
        packetSize = Math.max(64, in.getMaxPacketSize());
        conn = mgr.openDevice(dev);
        if (conn == null) throw new IOException("Couldn't open the USB security key");
        if (!conn.claimInterface(iface, true)) {
            conn.close();
            throw new IOException("Couldn't claim the USB security key");
        }
        init();
    }

    private void init() throws IOException {
        byte[] nonce = new byte[8];
        new SecureRandom().nextBytes(nonce);
        byte[] r = transact(CMD_INIT, nonce);
        if (r.length < 12 || !Arrays.equals(Arrays.copyOf(r, 8), nonce)) {
            throw new IOException("Bad CTAPHID INIT response");
        }
        cid = Arrays.copyOfRange(r, 8, 12);
    }

    @Override
    public byte[] ctapCbor(byte[] request) throws IOException {
        return transact(CMD_CBOR, request);
    }

    private byte[] transact(int cmd, byte[] data) throws IOException {
        // send
        byte[] pkt = new byte[64];
        System.arraycopy(cid, 0, pkt, 0, 4);
        pkt[4] = (byte) cmd;
        pkt[5] = (byte) (data.length >> 8);
        pkt[6] = (byte) data.length;
        int n = Math.min(57, data.length);
        System.arraycopy(data, 0, pkt, 7, n);
        write(pkt);
        int off = n;
        int seq = 0;
        while (off < data.length) {
            pkt = new byte[64];
            System.arraycopy(cid, 0, pkt, 0, 4);
            pkt[4] = (byte) seq++;
            n = Math.min(59, data.length - off);
            System.arraycopy(data, off, pkt, 5, n);
            write(pkt);
            off += n;
        }
        // receive
        long deadline = System.currentTimeMillis() + 60000;
        while (true) {
            if (System.currentTimeMillis() > deadline) throw new IOException("Timed out waiting for the security key");
            byte[] r = read(1000);
            if (r == null) continue;
            if (!Arrays.equals(Arrays.copyOf(r, 4), cid)) continue;
            int rcmd = r[4] & 0xff;
            if (rcmd == CMD_KEEPALIVE) continue;
            if (rcmd == CMD_ERROR) throw new IOException(String.format("CTAPHID error 0x%02X", r[7]));
            if (rcmd != cmd) continue;
            int len = ((r[5] & 0xff) << 8) | (r[6] & 0xff);
            ByteArrayOutputStream buf = new ByteArrayOutputStream();
            buf.write(r, 7, Math.min(57, len));
            int expectSeq = 0;
            while (buf.size() < len) {
                byte[] c = read(5000);
                if (c == null) throw new IOException("Security key stopped responding");
                if (!Arrays.equals(Arrays.copyOf(c, 4), cid)) continue;
                if ((c[4] & 0xff) != expectSeq++) throw new IOException("CTAPHID sequence error");
                buf.write(c, 5, Math.min(59, len - buf.size()));
            }
            return buf.toByteArray();
        }
    }

    private void write(byte[] pkt) throws IOException {
        int w = conn.bulkTransfer(out, pkt, pkt.length, 2000);
        if (w != pkt.length) throw new IOException("USB write failed");
    }

    private byte[] read(int timeoutMs) {
        byte[] b = new byte[packetSize];
        int r = conn.bulkTransfer(in, b, b.length, timeoutMs);
        if (r < 7) return null;
        return b;
    }

    public void close() {
        try {
            conn.releaseInterface(iface);
        } catch (Exception ignored) {
        }
        conn.close();
    }
}
