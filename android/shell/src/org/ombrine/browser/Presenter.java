package org.ombrine.browser;

import android.graphics.PixelFormat;
import android.hardware.HardwareBuffer;
import android.media.Image;
import android.media.ImageWriter;
import android.os.Build;
import android.os.SystemClock;
import android.util.Log;
import android.view.Surface;

import java.io.FileDescriptor;
import java.io.FileInputStream;
import java.nio.ByteBuffer;
import java.nio.channels.FileChannel;
import java.util.concurrent.CountDownLatch;

/**
 * Puts the browser's frames on screen. The browser writes RGBA pixels into
 * shared memory (a memfd it sends with BUFFERS); for each FRAME this class
 * copies the named buffer into an ImageWriter image of the SurfaceView's
 * Surface and queues it: one memcpy, then SurfaceFlinger composes it
 * (RGBA_8888 has Go's premultiplied RGBA byte order, so transparent holes
 * show hardware video SurfaceViews behind GoView). Called on the socket
 * thread; the surface comes and goes on the UI thread, hence the lock.
 */
final class Presenter {
    private final Shell shell;

    // the surface (UI thread sets it)
    private Surface surface;
    private int sw, sh;
    private ImageWriter writer;

    // the browser's shared buffers
    private ByteBuffer map;
    private int w, h, stride, gen = -1, nbuf;

    // per-HardwareBuffer row damage [y0, y1) for partial copy on API 34+
    private static final int MAX_TRACKED_BUFS = 8;
    private final long[] hbIds = new long[MAX_TRACKED_BUFS];
    private final int[] hbY0 = new int[MAX_TRACKED_BUFS];
    private final int[] hbY1 = new int[MAX_TRACKED_BUFS];
    private int hbCount;

    // input-to-frame latency: uptime of each input event by seq
    private final long[] seqTime = new long[1 << 12];
    private int lastSeq;
    private int frames;
    private long copyNs, waitNs, latSum, latMax, latN, statStart;

    private long startUptime; // when the browser was started, for the first-frame log

    // Parallel copy of a full frame into the ImageWriter buffer. Graphic
    // memory stores are slow on one core (~1 GB/s); extra display-priority
    // workers raise the write bandwidth without changing the pixels.
    private static final int COPY_SLICES = 4;
    private static final int MIN_PARALLEL_ROWS = 128;
    private final CopyPool copyPool = new CopyPool();

    Presenter(Shell shell) { this.shell = shell; }

    synchronized void started(long uptimeMs) { startUptime = uptimeMs; }

    synchronized void setSurface(Surface s, int width, int height) {
        closeWriter();
        surface = s;
        sw = width;
        sh = height;
    }

    synchronized void clearSurface(Surface s) {
        // Only clear if s is still the active surface: an older Activity
        // finishing late (relaunch, update) must not wipe the live one.
        if (s != null && surface != s) return;
        closeWriter();
        surface = null;
    }

    private ImageWriter newWriter() {
        // draw holds only one dequeued image at a time. ImageWriter also
        // uses maxImages to size the native queue (plus the consumer's
        // minimum), so a larger allowance adds buffering and scroll lag.
        return ImageWriter.newInstance(surface, 1, PixelFormat.RGBA_8888);
    }

    private void closeWriter() {
        hbCount = 0;
        if (writer != null) {
            try { writer.close(); } catch (Exception ignored) { }
            writer = null;
        }
    }

    /** Copies rows [y0, y1) from the shared memfd into the ImageWriter plane. */
    private void copyRows(ByteBuffer src, ByteBuffer dst, int base, int srcStride, int dstStride,
            int rowBytes, int y0, int y1, int imgH) {
        int rows = y1 - y0;
        boolean bulk = srcStride == dstStride && rowBytes == w * 4 && imgH >= y1
                && dst.capacity() >= y1 * srcStride;
        if (rows >= MIN_PARALLEL_ROWS) {
            copyPool.copy(src, dst, base, srcStride, dstStride, rowBytes, y0, y1, bulk);
            return;
        }
        copySlice(src, dst, base, srcStride, dstStride, rowBytes, y0, y1, bulk);
    }

    private static void copySlice(ByteBuffer src, ByteBuffer dst, int base, int srcStride, int dstStride,
            int rowBytes, int y0, int y1, boolean bulk) {
        ByteBuffer s = src.duplicate();
        ByteBuffer d = dst.duplicate();
        if (bulk) {
            s.position(base + y0 * srcStride).limit(base + y1 * srcStride);
            d.position(y0 * dstStride);
            d.put(s);
            return;
        }
        for (int y = y0; y < y1 && (long) y * dstStride + rowBytes <= d.capacity(); y++) {
            s.limit(base + y * srcStride + rowBytes).position(base + y * srcStride);
            d.position(y * dstStride);
            d.put(s);
        }
    }

    /** Fixed pool of display-priority threads that copy disjoint row ranges. */
    private static final class CopyPool {
        private final Object lock = new Object();
        private final Worker[] workers = new Worker[COPY_SLICES - 1];
        private ByteBuffer src, dst;
        private int base, srcStride, dstStride, rowBytes, y0, y1;
        private boolean bulk;
        private CountDownLatch done;
        private int generation;

        CopyPool() {
            for (int i = 0; i < workers.length; i++) {
                workers[i] = new Worker(i);
                Thread t = new Thread(workers[i], "ombrine-copy-" + i);
                t.setDaemon(true);
                t.start();
            }
        }

        void copy(ByteBuffer src, ByteBuffer dst, int base, int srcStride, int dstStride,
                int rowBytes, int y0, int y1, boolean bulk) {
            int rows = y1 - y0;
            int n = workers.length + 1;
            CountDownLatch latch = new CountDownLatch(workers.length);
            synchronized (lock) {
                this.src = src;
                this.dst = dst;
                this.base = base;
                this.srcStride = srcStride;
                this.dstStride = dstStride;
                this.rowBytes = rowBytes;
                this.y0 = y0;
                this.y1 = y1;
                this.bulk = bulk;
                this.done = latch;
                generation++;
                lock.notifyAll();
            }
            int first = y0 + (rows / n);
            try {
                copySlice(src, dst, base, srcStride, dstStride, rowBytes, y0, first, bulk);
            } finally {
                // Even on failure, finish all writes before draw can close the image.
                boolean interrupted = false;
                while (true) {
                    try {
                        latch.await();
                        break;
                    } catch (InterruptedException e) {
                        interrupted = true;
                    }
                }
                synchronized (lock) {
                    // Idle workers must not keep the memfd mapping or image alive.
                    this.src = null;
                    this.dst = null;
                    this.done = null;
                }
                if (interrupted) Thread.currentThread().interrupt();
            }
        }

        private final class Worker implements Runnable {
            final int index;
            int seen;

            Worker(int index) { this.index = index; }

            public void run() {
                android.os.Process.setThreadPriority(android.os.Process.THREAD_PRIORITY_DISPLAY);
                while (true) {
                    ByteBuffer src, dst;
                    int base, srcStride, dstStride, rowBytes, y0, y1, slice0, slice1;
                    boolean bulk;
                    CountDownLatch latch;
                    synchronized (lock) {
                        while (generation == seen) {
                            try {
                                lock.wait();
                            } catch (InterruptedException e) {
                                return;
                            }
                        }
                        seen = generation;
                        src = CopyPool.this.src;
                        dst = CopyPool.this.dst;
                        base = CopyPool.this.base;
                        srcStride = CopyPool.this.srcStride;
                        dstStride = CopyPool.this.dstStride;
                        rowBytes = CopyPool.this.rowBytes;
                        y0 = CopyPool.this.y0;
                        y1 = CopyPool.this.y1;
                        bulk = CopyPool.this.bulk;
                        latch = CopyPool.this.done;
                    }
                    int rows = y1 - y0;
                    int n = workers.length + 1;
                    int slice = index + 1;
                    slice0 = y0 + (rows * slice) / n;
                    slice1 = y0 + (rows * (slice + 1)) / n;
                    try {
                        if (slice1 > slice0) {
                            copySlice(src, dst, base, srcStride, dstStride, rowBytes, slice0, slice1, bulk);
                        }
                    } finally {
                        src = null;
                        dst = null;
                        latch.countDown();
                    }
                }
            }
        }
    }

    private static final long MAX_PIXELS = 64L << 20;
    private static final int MAX_SIZE = 512 << 20;

    /** Maps a new set of shared buffers (BUFFERS); the fd is closed here. */
    synchronized void map(int w, int h, int stride, int gen, int nbuf, int size, FileDescriptor fd) {
        boolean owned = false;
        try {
            if (fd == null) throw new IllegalArgumentException("BUFFERS without fd");
            if (!android.system.OsConstants.S_ISREG(android.system.Os.fstat(fd).st_mode)) {
                throw new IllegalArgumentException("BUFFERS fd is not a regular file");
            }
            if (w <= 0 || h <= 0 || w > 16384 || h > 16384 || (long) w * h > MAX_PIXELS
                    || stride < w * 4 || nbuf < 1 || nbuf > 4
                    || size <= 0 || size > MAX_SIZE || (long) nbuf * h * stride != size) {
                throw new IllegalArgumentException("bad BUFFERS " + w + "x" + h + " stride " + stride + " n " + nbuf + " size " + size);
            }
            owned = true;
            try (FileInputStream in = new FileInputStream(fd)) {
                FileChannel ch = in.getChannel();
                if (ch.size() < size) throw new IllegalArgumentException("memfd smaller than announced");
                map = ch.map(FileChannel.MapMode.READ_ONLY, 0, size);
            }
            this.w = w;
            this.h = h;
            this.stride = stride;
            this.gen = gen;
            this.nbuf = nbuf;
            this.hbCount = 0;
        } catch (Exception e) {
            Log.w(Shell.TAG, "map", e);
            if (!owned) Wire.closeQuietly(fd);
        }
    }

    /** Forgets the buffers (the connection ended). */
    synchronized void reset() {
        map = null;
        gen = -1;
    }

    void recordInput(int seq, long eventUptimeMs) {
        seqTime[seq & (seqTime.length - 1)] = eventUptimeMs;
    }

    /** Shows buffer buf of generation g, if it matches the surface. */
    synchronized void draw(int g, int buf, int x0, int y0, int x1, int y1, int seq) {
        if (g != gen || map == null || buf < 0 || buf >= nbuf || surface == null || !surface.isValid()) {
            hbCount = 0;
            return;
        }
        if (w != sw || h != sh) {
            // Buffer dimensions do not match the live surface (e.g. a
            // size change raced connect): re-send CONFIG so Go resizes
            // instead of dropping frames indefinitely.
            hbCount = 0;
            shell.requestResync();
            return;
        }
        int dy0 = Math.max(0, Math.min(y0, h));
        int dy1 = Math.max(dy0, Math.min(y1, h));
        if (dy1 <= dy0 || x1 <= x0) {
            dy0 = 0;
            dy1 = h;
        }
        for (int i = 0; i < hbCount; i++) {
            if (hbY1[i] <= hbY0[i]) {
                hbY0[i] = dy0;
                hbY1[i] = dy1;
            } else {
                hbY0[i] = Math.min(hbY0[i], dy0);
                hbY1[i] = Math.max(hbY1[i], dy1);
            }
        }
        long t0 = System.nanoTime();
        try {
            if (writer == null) writer = newWriter();
            Image img = writer.dequeueInputImage(); // may wait for a free buffer
            if (img.getWidth() != w || img.getHeight() != h) {
                // the writer still hands out buffers of the surface's old size
                // (keyboard, rotation): start a new one at the current size
                img.close();
                closeWriter();
                writer = newWriter();
                img = writer.dequeueInputImage();
            }
            long t1 = System.nanoTime();
            waitNs += t1 - t0;
            t0 = t1;
            int cy0 = 0, cy1 = Math.min(img.getHeight(), h);
            if (Build.VERSION.SDK_INT >= 34) {
                try (HardwareBuffer hb = img.getHardwareBuffer()) {
                    long id = hb == null ? 0 : hb.getId();
                    if (id != 0) {
                        int slot = -1;
                        for (int i = 0; i < hbCount; i++) {
                            if (hbIds[i] == id) { slot = i; break; }
                        }
                        if (slot >= 0) {
                            cy0 = Math.max(0, Math.min(hbY0[slot], cy1));
                            cy1 = Math.max(cy0, Math.min(hbY1[slot], cy1));
                            hbY0[slot] = 0;
                            hbY1[slot] = 0;
                        } else if (hbCount < MAX_TRACKED_BUFS) {
                            hbIds[hbCount] = id;
                            hbY0[hbCount] = 0;
                            hbY1[hbCount] = 0;
                            hbCount++;
                        }
                    }
                } catch (RuntimeException unavailable) {
                    // Some writers do not expose hardware buffers.
                    hbCount = 0;
                }
            }
            Image.Plane pl = img.getPlanes()[0];
            ByteBuffer dst = pl.getBuffer();
            int rs = pl.getRowStride();
            ByteBuffer src = map.duplicate();
            int base = buf * h * stride;
            // copy what fits: a buffer of another size (should the new writer
            // still lag) gets the frame clipped rather than an overflow
            int row = Math.min(Math.min(rs, img.getWidth() * 4), w * 4);
            if (cy1 > cy0) {
                copyRows(src, dst, base, stride, rs, row, cy0, cy1, img.getHeight());
            }
            writer.queueInputImage(img);
        } catch (Exception e) {
            // the surface went away or wasn't ready yet: drop and ask for a
            // repaint if the surface is still valid so a transient failure
            // cannot leave a static page black
            Log.i(Shell.TAG, "draw: " + e);
            closeWriter();
            if (surface != null && surface.isValid()) shell.requestResync();
            return;
        }
        stats(t0, seq);
    }

    private void stats(long t0, int seq) {
        if (startUptime != 0) {
            Log.i(Shell.TAG, "first frame " + (SystemClock.uptimeMillis() - startUptime) + " ms after starting the browser");
            startUptime = 0;
        }
        long now = System.nanoTime();
        copyNs += now - t0;
        frames++;
        if (seq != 0 && seq != lastSeq) {
            lastSeq = seq;
            long lat = SystemClock.uptimeMillis() - seqTime[seq & (seqTime.length - 1)];
            if (lat >= 0 && lat < 10_000) {
                latSum += lat;
                latN++;
                latMax = Math.max(latMax, lat);
            }
        }
        if (statStart == 0) statStart = now;
        if (now - statStart > 5_000_000_000L) {
            double sec = (now - statStart) / 1e9;
            Log.i(Shell.TAG, String.format(java.util.Locale.ROOT,
                    "frames: %.1f fps, copy %.2f ms, buffer wait %.2f ms, input->frame avg %.1f ms max %d ms (n=%d)",
                    frames / sec, copyNs / 1e6 / frames, waitNs / 1e6 / frames, latN == 0 ? 0.0 : (double) latSum / latN, latMax, latN));
            frames = 0;
            copyNs = waitNs = latSum = latMax = latN = 0;
            statStart = now;
        }
    }
}
