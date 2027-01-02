package android.media;

import android.view.Surface;

/** Host double for the single decoder in SurfaceHandoffTest. */
public final class MediaCodec {
    public static final class BufferInfo {}
    public static Surface output;

    public static MediaCodec createByCodecName(String name) { return new MediaCodec(); }
    public void configure(MediaFormat format, Surface target, MediaCrypto crypto, int flags) {
        if (format.buffer != (target == null)) throw new AssertionError("mixed codec modes");
        output = target;
    }
    public void setOutputSurface(Surface target) { output = target; }
    public void start() {}
    public void stop() {}
    public void reset() { output = null; }
    public void release() { output = null; }
}
