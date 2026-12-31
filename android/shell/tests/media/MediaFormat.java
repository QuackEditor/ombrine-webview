package android.media;

public final class MediaFormat {
    boolean buffer;
    public static MediaFormat createVideoFormat(String mime, int width, int height) {
        return new MediaFormat();
    }
    public void setInteger(String key, int value) {
        if ("color-format".equals(key)) buffer = true;
    }
}
