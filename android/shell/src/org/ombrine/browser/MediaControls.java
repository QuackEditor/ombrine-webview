package org.ombrine.browser;

import android.app.Notification;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.content.Context;
import android.content.Intent;
import android.graphics.Bitmap;
import android.graphics.BitmapFactory;
import android.media.MediaMetadata;
import android.media.session.MediaSession;
import android.media.session.PlaybackState;
import android.os.SystemClock;
import android.util.Log;

/**
 * The OS media controls for the page that played last (MEDIA_SESSION from
 * the browser): a MediaSession (lock screen, headset and Bluetooth buttons,
 * the system media player) and its media notification in the shade. The
 * controls' actions go back as MEDIA_ACTION. The notification shares
 * PlaybackService's id, so while that service runs it is its foreground
 * notification. Main thread only.
 */
final class MediaControls {
    // MEDIA_SESSION action bits and MEDIA_ACTION codes (android/PROTOCOL.md)
    static final int PLAY = 0, PAUSE = 1, PREV = 2, NEXT = 3, SEEK_BACK = 4, SEEK_FWD = 5, SEEK_TO = 6, SKIP_AD = 7, STOP = 8,
            FOCUS = 100;
    static final String ACTION_FOCUS = "org.ombrine.browser.MEDIA";

    private final Shell shell;
    private MediaSession session;
    private Notification current; // the media notification, null without a session
    private Bitmap art;           // the session's artwork, null without one
    private boolean dismissed;    // swiped away while paused: shown again when it plays

    MediaControls(Shell shell) { this.shell = shell; }

    /** Decodes the artwork PNG, null if it is not one of at most 512 px a side. */
    static Bitmap decodeArt(byte[] png) {
        if (png == null || png.length == 0) return null;
        BitmapFactory.Options o = new BitmapFactory.Options();
        o.inJustDecodeBounds = true;
        BitmapFactory.decodeByteArray(png, 0, png.length, o);
        if (o.outWidth < 1 || o.outHeight < 1 || o.outWidth > 512 || o.outHeight > 512) return null;
        return BitmapFactory.decodeByteArray(png, 0, png.length);
    }

    /** The media notification, if any (PlaybackService shows it instead of its own). */
    Notification current() { return current; }

    /** Applies a MEDIA_SESSION. */
    void update(int state, int actions, boolean hasPos, long durMs, long posMs, float rate,
                String title, String artist, String album, int artMode, byte[] artPNG) {
        // artMode: 0 the artwork is unchanged, 1 none, 2 artPNG (the
        // browser's own PNG, at most 512 px a side)
        if (artMode == 1 || state == 0) art = null;
        if (artMode == 2) art = decodeArt(artPNG);
        Context c = shell.app;
        NotificationManager nm = (NotificationManager) c.getSystemService(Context.NOTIFICATION_SERVICE);
        if (state == 0) {
            if (session != null) session.setActive(false);
            current = null;
            dismissed = false;
            if (PlaybackService.running) nm.notify(PlaybackService.ID, PlaybackService.generic(c));
            else nm.cancel(PlaybackService.ID);
            return;
        }
        boolean playing = state == 2;
        if (playing) dismissed = false;
        if (session == null) {
            session = new MediaSession(c, "Ombrine");
            session.setCallback(new MediaSession.Callback() {
                @Override public void onPlay() { send(PLAY, -1); }
                @Override public void onPause() { send(PAUSE, -1); }
                @Override public void onSkipToPrevious() { send(PREV, -1); }
                @Override public void onSkipToNext() { send(NEXT, -1); }
                @Override public void onRewind() { send(SEEK_BACK, -1); }
                @Override public void onFastForward() { send(SEEK_FWD, -1); }
                @Override public void onSeekTo(long pos) { send(SEEK_TO, pos); }
                @Override public void onStop() { send(STOP, -1); }
            });
            session.setSessionActivity(focusIntent(c));
        }
        long pa = 0;
        if (has(actions, PLAY)) pa |= PlaybackState.ACTION_PLAY;
        if (has(actions, PAUSE)) pa |= PlaybackState.ACTION_PAUSE;
        if (has(actions, PLAY) || has(actions, PAUSE)) pa |= PlaybackState.ACTION_PLAY_PAUSE;
        if (has(actions, PREV)) pa |= PlaybackState.ACTION_SKIP_TO_PREVIOUS;
        if (has(actions, NEXT)) pa |= PlaybackState.ACTION_SKIP_TO_NEXT;
        if (has(actions, SEEK_BACK)) pa |= PlaybackState.ACTION_REWIND;
        if (has(actions, SEEK_FWD)) pa |= PlaybackState.ACTION_FAST_FORWARD;
        if (has(actions, SEEK_TO) && hasPos) pa |= PlaybackState.ACTION_SEEK_TO;
        if (has(actions, STOP)) pa |= PlaybackState.ACTION_STOP;
        session.setPlaybackState(new PlaybackState.Builder()
                .setActions(pa)
                .setState(playing ? PlaybackState.STATE_PLAYING : PlaybackState.STATE_PAUSED,
                        hasPos ? posMs : PlaybackState.PLAYBACK_POSITION_UNKNOWN, playing ? rate : 0f,
                        SystemClock.elapsedRealtime())
                .build());
        MediaMetadata.Builder md = new MediaMetadata.Builder()
                .putString(MediaMetadata.METADATA_KEY_TITLE, title)
                .putString(MediaMetadata.METADATA_KEY_ARTIST, artist)
                .putString(MediaMetadata.METADATA_KEY_ALBUM, album);
        if (hasPos) md.putLong(MediaMetadata.METADATA_KEY_DURATION, durMs);
        if (art != null) md.putBitmap(MediaMetadata.METADATA_KEY_ART, art);
        session.setMetadata(md.build());
        session.setActive(true);

        PlaybackService.channel(c);
        Notification.Builder b = new Notification.Builder(c, PlaybackService.CHANNEL)
                .setSmallIcon(playing ? android.R.drawable.ic_media_play : android.R.drawable.ic_media_pause)
                .setContentTitle(title)
                .setContentText(artist)
                .setContentIntent(focusIntent(c))
                .setDeleteIntent(receiver(c, "media_dismiss", 0))
                .setOngoing(playing)
                .setShowWhen(false)
                .setVisibility(Notification.VISIBILITY_PUBLIC)
                .setCategory(Notification.CATEGORY_TRANSPORT);
        if (!album.isEmpty()) b.setSubText(album);
        if (art != null) b.setLargeIcon(art);
        int[] compact = new int[3];
        int n = 0;
        if (has(actions, PREV)) {
            b.addAction(action(c, android.R.drawable.ic_media_previous, Str.get(c, "media_previous", "Previous"), PREV));
            compact[n] = n++;
        }
        if (playing && has(actions, PAUSE)) {
            b.addAction(action(c, android.R.drawable.ic_media_pause, Str.get(c, "media_pause", "Pause"), PAUSE));
            compact[n] = n++;
        } else if (!playing && has(actions, PLAY)) {
            b.addAction(action(c, android.R.drawable.ic_media_play, Str.get(c, "media_play", "Play"), PLAY));
            compact[n] = n++;
        }
        if (has(actions, NEXT)) {
            b.addAction(action(c, android.R.drawable.ic_media_next, Str.get(c, "media_next", "Next"), NEXT));
            compact[n] = n++;
        }
        int[] shown = new int[n];
        System.arraycopy(compact, 0, shown, 0, n);
        b.setStyle(new Notification.MediaStyle().setMediaSession(session.getSessionToken()).setShowActionsInCompactView(shown));
        current = b.build();
        if (dismissed && !PlaybackService.running) return;
        try {
            nm.notify(PlaybackService.ID, current);
        } catch (RuntimeException e) {
            Log.w(Shell.TAG, "media notification", e);
        }
    }

    /** The user swiped the notification away (it comes back when the page plays). */
    void dismiss() {
        if (current != null && !PlaybackService.running) dismissed = true;
    }

    /** A notification button. */
    void button(int code) {
        if (code >= PLAY && code <= STOP) send(code, -1);
    }

    private void send(int code, long seekMs) {
        shell.send(Wire.S_MEDIA_ACTION, new Wire.Enc().u32(code).u32(seekMs < 0 ? -1 : (int) Math.min(seekMs, Integer.MAX_VALUE)).done());
    }

    static void focus(Shell shell) {
        shell.send(Wire.S_MEDIA_ACTION, new Wire.Enc().u32(FOCUS).u32(-1).done());
    }

    private static boolean has(int bits, int a) { return (bits & (1 << a)) != 0; }

    private Notification.Action action(Context c, int icon, String label, int code) {
        return new Notification.Action.Builder(android.graphics.drawable.Icon.createWithResource(c, icon), label,
                receiver(c, "media", code)).build();
    }

    private static PendingIntent receiver(Context c, String key, int code) {
        Intent it = new Intent(c, NotifyReceiver.class).putExtra(key, code).setAction("media." + key + "." + code);
        return PendingIntent.getBroadcast(c, 0x6d00 + code, it, PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
    }

    /** Opens the browser on the page that plays. */
    private PendingIntent focusIntent(Context c) {
        Intent it = new Intent(c, MainActivity.class).setAction(ACTION_FOCUS)
                .addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP)
                .putExtra("token", shell.notifyTokenValue());
        return PendingIntent.getActivity(c, 0x6d64, it, PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
    }
}
