package io.github.argonhc.helium;

import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.content.Context;

/** Notification channels of the app. */
final class Notifications {

    /** Messages, mentions and calls (push and in-app). */
    static final String CHANNEL_MESSAGES = "messages";
    /** The ongoing notification while the app is in a voice channel or call. */
    static final String CHANNEL_VOICE = "voice";

    private Notifications() {}

    static void createChannels(Context context) {
        NotificationManager nm = context.getSystemService(NotificationManager.class);
        if (nm == null) {
            return;
        }
        NotificationChannel messages = new NotificationChannel(
            CHANNEL_MESSAGES,
            context.getString(R.string.channel_messages),
            NotificationManager.IMPORTANCE_HIGH
        );
        messages.setDescription(context.getString(R.string.channel_messages_description));
        NotificationChannel voice = new NotificationChannel(
            CHANNEL_VOICE,
            context.getString(R.string.channel_voice),
            NotificationManager.IMPORTANCE_LOW
        );
        voice.setDescription(context.getString(R.string.channel_voice_description));
        voice.setShowBadge(false);
        nm.createNotificationChannel(messages);
        nm.createNotificationChannel(voice);
    }
}
