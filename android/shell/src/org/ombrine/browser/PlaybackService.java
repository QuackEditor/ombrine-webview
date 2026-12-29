package org.ombrine.browser;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.app.Service;
import android.content.Context;
import android.content.Intent;
import android.content.pm.ServiceInfo;
import android.os.IBinder;

/**
 * A mediaPlayback foreground service that runs while a page plays sound
 * with the app in the background (Audio.java starts and stops it), so that
 * the system keeps the app (and the browser process it started) running.
 * Its notification is the media controls' (MediaControls) when a page has
 * a media session, else a plain one that opens the browser.
 */
public final class PlaybackService extends Service {
    static final String CHANNEL = "playback";
    static final int ID = 0x6f6d; // apart from site notification ids (Shell.notifyShow uses a tag)
    static volatile boolean running;

    static void channel(Context c) {
        NotificationManager nm = (NotificationManager) c.getSystemService(NOTIFICATION_SERVICE);
        if (nm.getNotificationChannel(CHANNEL) == null) {
            NotificationChannel ch = new NotificationChannel(CHANNEL, Str.get(c, "channel_playback", "Media playback"),
                    NotificationManager.IMPORTANCE_LOW);
            ch.setShowBadge(false);
            nm.createNotificationChannel(ch);
        }
    }

    /** The plain notification, without a media session. */
    static Notification generic(Context c) {
        channel(c);
        Intent open = new Intent(c, MainActivity.class).setAction(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_LAUNCHER);
        return new Notification.Builder(c, CHANNEL)
                .setSmallIcon(android.R.drawable.ic_media_play)
                .setContentTitle(Str.get(c, "playback_title", "Ombrine is playing audio"))
                .setContentIntent(PendingIntent.getActivity(c, 0, open, PendingIntent.FLAG_IMMUTABLE))
                .setOngoing(true)
                .setCategory(Notification.CATEGORY_TRANSPORT)
                .build();
    }

    @Override
    public int onStartCommand(Intent intent, int flags, int startId) {
        running = true;
        Notification n = Shell.get(this).media.current();
        startForeground(ID, n != null ? n : generic(this), ServiceInfo.FOREGROUND_SERVICE_TYPE_MEDIA_PLAYBACK);
        return START_NOT_STICKY;
    }

    @Override
    public void onDestroy() {
        running = false;
        // The media controls stay (paused); the plain notification goes.
        stopForeground(STOP_FOREGROUND_DETACH);
        Notification n = Shell.get(this).media.current();
        NotificationManager nm = (NotificationManager) getSystemService(NOTIFICATION_SERVICE);
        try {
            if (n != null) nm.notify(ID, n);
            else nm.cancel(ID);
        } catch (RuntimeException e) {
            // A notification the system refuses must not crash the app.
        }
        super.onDestroy();
    }

    @Override
    public IBinder onBind(Intent intent) { return null; }
}
