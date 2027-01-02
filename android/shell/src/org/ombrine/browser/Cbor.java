package org.ombrine.browser;

import java.io.ByteArrayOutputStream;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;

/**
 * Minimal CBOR encoder/decoder for CTAP2. Maps keep insertion order, so callers insert keys in
 * CTAP2 canonical order (ints ascending, then negative ints, then shorter strings first).
 * Integers decode to Long, byte strings to byte[], text to String, arrays to List, maps to
 * LinkedHashMap, simple values to Boolean / null.
 */
public final class Cbor {
    private Cbor() {}

    public static byte[] encode(Object o) {
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        write(out, o);
        return out.toByteArray();
    }

    private static void head(ByteArrayOutputStream out, int major, long v) {
        int m = major << 5;
        if (v < 24) {
            out.write(m | (int) v);
        } else if (v < 0x100) {
            out.write(m | 24);
            out.write((int) v);
        } else if (v < 0x10000) {
            out.write(m | 25);
            out.write((int) (v >> 8));
            out.write((int) v);
        } else if (v < 0x100000000L) {
            out.write(m | 26);
            for (int i = 3; i >= 0; i--) out.write((int) (v >> (8 * i)));
        } else {
            out.write(m | 27);
            for (int i = 7; i >= 0; i--) out.write((int) (v >> (8 * i)));
        }
    }

    @SuppressWarnings("unchecked")
    private static void write(ByteArrayOutputStream out, Object o) {
        if (o == null) {
            out.write(0xf6);
        } else if (o instanceof Boolean) {
            out.write(((Boolean) o) ? 0xf5 : 0xf4);
        } else if (o instanceof Integer || o instanceof Long) {
            long v = ((Number) o).longValue();
            if (v >= 0) head(out, 0, v);
            else head(out, 1, -1 - v);
        } else if (o instanceof byte[]) {
            byte[] b = (byte[]) o;
            head(out, 2, b.length);
            out.write(b, 0, b.length);
        } else if (o instanceof String) {
            byte[] b = ((String) o).getBytes(StandardCharsets.UTF_8);
            head(out, 3, b.length);
            out.write(b, 0, b.length);
        } else if (o instanceof List) {
            List<Object> l = (List<Object>) o;
            head(out, 4, l.size());
            for (Object x : l) write(out, x);
        } else if (o instanceof Map) {
            Map<Object, Object> m = (Map<Object, Object>) o;
            head(out, 5, m.size());
            for (Map.Entry<Object, Object> e : m.entrySet()) {
                write(out, e.getKey());
                write(out, e.getValue());
            }
        } else {
            throw new IllegalArgumentException("cannot CBOR-encode " + o.getClass());
        }
    }

    public static Object decode(byte[] data) {
        return decode(data, 0, data.length);
    }

    public static Object decode(byte[] data, int off, int len) {
        Reader r = new Reader(data, off, off + len);
        return r.read();
    }

    private static final class Reader {
        final byte[] d;
        int p;
        final int end;

        Reader(byte[] d, int p, int end) {
            this.d = d;
            this.p = p;
            this.end = end;
        }

        int u8() {
            if (p >= end) throw new IllegalArgumentException("truncated CBOR");
            return d[p++] & 0xff;
        }

        long arg(int info) {
            if (info < 24) return info;
            int n;
            switch (info) {
                case 24: n = 1; break;
                case 25: n = 2; break;
                case 26: n = 4; break;
                case 27: n = 8; break;
                default: throw new IllegalArgumentException("unsupported CBOR length " + info);
            }
            long v = 0;
            for (int i = 0; i < n; i++) v = (v << 8) | u8();
            return v;
        }

        byte[] bytes(int n) {
            if (n < 0 || p + n > end) throw new IllegalArgumentException("truncated CBOR");
            byte[] b = new byte[n];
            System.arraycopy(d, p, b, 0, n);
            p += n;
            return b;
        }

        Object read() {
            int ib = u8();
            int major = ib >> 5;
            int info = ib & 0x1f;
            switch (major) {
                case 0: return arg(info);
                case 1: return -1 - arg(info);
                case 2: return bytes((int) arg(info));
                case 3: return new String(bytes((int) arg(info)), StandardCharsets.UTF_8);
                case 4: {
                    int n = (int) arg(info);
                    List<Object> l = new ArrayList<Object>(n);
                    for (int i = 0; i < n; i++) l.add(read());
                    return l;
                }
                case 5: {
                    int n = (int) arg(info);
                    Map<Object, Object> m = new LinkedHashMap<Object, Object>();
                    for (int i = 0; i < n; i++) {
                        Object k = read();
                        m.put(k, read());
                    }
                    return m;
                }
                case 6: arg(info); return read(); // tag: ignore
                case 7:
                    if (info == 20) return Boolean.FALSE;
                    if (info == 21) return Boolean.TRUE;
                    if (info == 22 || info == 23) return null;
                    if (info == 25) { p += 2; return null; }
                    if (info == 26) { p += 4; return null; }
                    if (info == 27) { p += 8; return null; }
                    throw new IllegalArgumentException("unsupported CBOR simple " + info);
                default:
                    throw new IllegalArgumentException("bad CBOR");
            }
        }
    }

    /** Map lookup tolerant of Integer/Long keys. */
    public static Object get(Map<?, ?> m, long key) {
        if (m == null) return null;
        for (Map.Entry<?, ?> e : m.entrySet()) {
            Object k = e.getKey();
            if (k instanceof Number && ((Number) k).longValue() == key) return e.getValue();
        }
        return null;
    }
}
