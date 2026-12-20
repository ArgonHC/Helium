package io.github.argonhc.helium;

import android.Manifest;
import android.app.Notification;
import android.app.PendingIntent;
import android.app.Service;
import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.content.pm.ServiceInfo;
import android.net.wifi.WifiManager;
import android.os.Build;
import android.os.IBinder;
import android.os.PowerManager;
import androidx.core.app.NotificationCompat;
import androidx.core.app.ServiceCompat;
import androidx.core.content.ContextCompat;

/**
 * Foreground service that keeps the app alive while it is in a voice
 * channel or call. The WebView runs the WebRTC session; this service only
 * keeps the process at foreground priority (microphone type, so Android
 * keeps the microphone open with the screen off) and holds a partial wake
 * lock and a low-latency Wi-Fi lock. Its notification offers mute and leave.
 */
public class VoiceService extends Service {

    static final String ACTION_START = "io.github.argonhc.helium.voice.START";
    static final String ACTION_STOP = "io.github.argonhc.helium.voice.STOP";
    static final String ACTION_MUTE = "io.github.argonhc.helium.voice.MUTE";
    static final String ACTION_LEAVE = "io.github.argonhc.helium.voice.LEAVE";

    static final String EXTRA_TITLE = "title";
    static final String EXTRA_TEXT = "text";
    static final String EXTRA_MUTED = "muted";

    private static final int NOTIFICATION_ID = 4210;

    private PowerManager.WakeLock wakeLock;
    private WifiManager.WifiLock wifiLock;
    private boolean started;

    /** Starts or updates the service (the app must be in the foreground to start it). */
    static void startOrUpdate(Context context, String title, String text, boolean muted) {
        Intent intent = new Intent(context, VoiceService.class).setAction(ACTION_START);
        intent.putExtra(EXTRA_TITLE, title).putExtra(EXTRA_TEXT, text).putExtra(EXTRA_MUTED, muted);
        ContextCompat.startForegroundService(context, intent);
    }

    static void stop(Context context) {
        context.stopService(new Intent(context, VoiceService.class));
    }

    @Override
    public IBinder onBind(Intent intent) {
        return null;
    }

    @Override
    public int onStartCommand(Intent intent, int flags, int startId) {
        String action = intent != null ? intent.getAction() : null;
        if (ACTION_MUTE.equals(action) || ACTION_LEAVE.equals(action)) {
            HeliumPlugin.dispatchVoiceAction(ACTION_MUTE.equals(action) ? "mute" : "leave");
            if (!started) {
                stopSelf();
            }
            return START_NOT_STICKY;
        }
        if (ACTION_STOP.equals(action) || intent == null) {
            stopSelf();
            return START_NOT_STICKY;
        }
        String title = intent.getStringExtra(EXTRA_TITLE);
        String text = intent.getStringExtra(EXTRA_TEXT);
        boolean muted = intent.getBooleanExtra(EXTRA_MUTED, false);
        Notification notification = build(title != null ? title : getString(R.string.voice_title), text, muted);
        try {
            ServiceCompat.startForeground(this, NOTIFICATION_ID, notification, serviceType());
        } catch (RuntimeException e) {
            // Android refuses a foreground service started from the background
            // (ForegroundServiceStartNotAllowedException); voice then only lasts
            // as long as the system keeps the app.
            stopSelf();
            return START_NOT_STICKY;
        }
        started = true;
        acquireLocks();
        return START_NOT_STICKY;
    }

    private int serviceType() {
        int type = 0;
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
            type |= ServiceInfo.FOREGROUND_SERVICE_TYPE_MEDIA_PLAYBACK;
            if (ContextCompat.checkSelfPermission(this, Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED) {
                type |= ServiceInfo.FOREGROUND_SERVICE_TYPE_MICROPHONE;
            }
        } else if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            type |= ServiceInfo.FOREGROUND_SERVICE_TYPE_MEDIA_PLAYBACK;
        }
        return type;
    }

    private Notification build(String title, String text, boolean muted) {
        int immutable = PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT;
        Intent open = new Intent(this, MainActivity.class).setFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP | Intent.FLAG_ACTIVITY_REORDER_TO_FRONT);
        PendingIntent content = PendingIntent.getActivity(this, 0, open, immutable);
        PendingIntent mute = PendingIntent.getService(this, 1, new Intent(this, VoiceService.class).setAction(ACTION_MUTE), immutable);
        PendingIntent leave = PendingIntent.getService(this, 2, new Intent(this, VoiceService.class).setAction(ACTION_LEAVE), immutable);
        NotificationCompat.Builder b = new NotificationCompat.Builder(this, Notifications.CHANNEL_VOICE)
            .setSmallIcon(R.drawable.ic_stat_helium)
            .setColor(0xFF5B8CFF)
            .setContentTitle(title)
            .setContentIntent(content)
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .setSilent(true)
            .setCategory(NotificationCompat.CATEGORY_CALL)
            .setForegroundServiceBehavior(NotificationCompat.FOREGROUND_SERVICE_IMMEDIATE)
            .addAction(0, getString(muted ? R.string.voice_unmute : R.string.voice_mute), mute)
            .addAction(0, getString(R.string.voice_leave), leave);
        if (text != null && !text.isEmpty()) {
            b.setContentText(text);
        }
        return b.build();
    }

    private void acquireLocks() {
        if (wakeLock == null) {
            PowerManager pm = (PowerManager) getSystemService(Context.POWER_SERVICE);
            if (pm != null) {
                wakeLock = pm.newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "helium:voice");
                wakeLock.setReferenceCounted(false);
                wakeLock.acquire();
            }
        }
        if (wifiLock == null) {
            WifiManager wm = (WifiManager) getApplicationContext().getSystemService(Context.WIFI_SERVICE);
            if (wm != null) {
                int mode = Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q
                    ? WifiManager.WIFI_MODE_FULL_LOW_LATENCY
                    : WifiManager.WIFI_MODE_FULL_HIGH_PERF;
                wifiLock = wm.createWifiLock(mode, "helium:voice");
                wifiLock.setReferenceCounted(false);
                wifiLock.acquire();
            }
        }
    }

    private void releaseLocks() {
        if (wakeLock != null && wakeLock.isHeld()) {
            wakeLock.release();
        }
        wakeLock = null;
        if (wifiLock != null && wifiLock.isHeld()) {
            wifiLock.release();
        }
        wifiLock = null;
    }

    @Override
    public void onTaskRemoved(Intent rootIntent) {
        // The app was swiped away: its WebView and with it the call are gone.
        stopSelf();
        super.onTaskRemoved(rootIntent);
    }

    @Override
    public void onDestroy() {
        releaseLocks();
        started = false;
        ServiceCompat.stopForeground(this, ServiceCompat.STOP_FOREGROUND_REMOVE);
        super.onDestroy();
    }
}
