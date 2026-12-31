package org.ombrine.browser;

import android.media.MediaCodec;
import android.view.Surface;
import java.lang.reflect.Constructor;
import java.lang.reflect.Field;
import java.util.concurrent.FutureTask;
import java.util.concurrent.TimeUnit;

/** Exercise the production registry and decoder with host doubles for Android. */
public final class SurfaceHandoffTest {
    public static void main(String[] args) throws Exception {
        MediaCodecs.SurfaceRegistry registry = new MediaCodecs.SurfaceRegistry();
        Surface first = new Surface(), second = new Surface(), replacement = new Surface();
        registry.set(1, first);
        registry.set(2, second);
        Class<?> type = Class.forName("org.ombrine.browser.MediaCodecs$Dec");
        Constructor<?> ctor = type.getDeclaredConstructor(MediaCodecs.SurfaceRegistry.class,
                String.class, String.class, int.class, int.class, boolean.class, int.class);
        ctor.setAccessible(true);
        MediaServer.Decoder decoder = (MediaServer.Decoder) ctor.newInstance(
                registry, "test", "video/avc", 640, 360, false, 1);
        assert MediaCodec.output == first;

        // Pause the switch at the codec lock. A resize of the old layer
        // must still reach the decoder before its surface is released.
        Field field = type.getDeclaredField("codecOpLock");
        field.setAccessible(true);
        FutureTask<Void> change = new FutureTask<>(() -> {
            decoder.setSurfaceLayer(2);
            return null;
        });
        Thread worker = new Thread(change);
        worker.setDaemon(true);
        synchronized (field.get(decoder)) {
            worker.start();
            long deadline = System.nanoTime() + TimeUnit.SECONDS.toNanos(5);
            while (worker.getState() != Thread.State.BLOCKED) {
                if (change.isDone() || System.nanoTime() >= deadline) {
                    throw new AssertionError("switch did not reach codec lock");
                }
                Thread.sleep(1);
            }
            registry.set(1, replacement);
            assert MediaCodec.output == replacement;
        }
        change.get(5, TimeUnit.SECONDS);
        assert MediaCodec.output == second;
        registry.set(1, null);
        assert MediaCodec.output == second;
        decoder.setSurfaceLayer(0);
        assert MediaCodec.output == null;
        decoder.setSurfaceLayer(2);
        assert MediaCodec.output == second;
        decoder.close();
        registry.set(2, null);
        assert !first.isValid() && !replacement.isValid() && !second.isValid();
    }
}
