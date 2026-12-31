package android.view;

public final class Surface {
    private boolean valid = true;
    public boolean isValid() { return valid; }
    public void release() {
        if (android.media.MediaCodec.output == this) {
            throw new AssertionError("released a surface still in use");
        }
        valid = false;
    }
}
