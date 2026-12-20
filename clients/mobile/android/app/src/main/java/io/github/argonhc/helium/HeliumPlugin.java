package io.github.argonhc.helium;

import android.Manifest;
import android.content.pm.PackageManager;
import android.net.Uri;
import android.os.Build;
import android.os.SystemClock;
import com.getcapacitor.JSObject;
import com.getcapacitor.Plugin;
import com.getcapacitor.PluginCall;
import com.getcapacitor.PluginMethod;
import com.getcapacitor.annotation.CapacitorPlugin;
import com.getcapacitor.annotation.Permission;
import com.getcapacitor.annotation.PermissionCallback;
import java.lang.ref.WeakReference;

/**
 * Native side of the web app integration (web/src/native/mobile.ts): server
 * choice, the voice foreground service, sign-in flows through other sites
 * and the opening of files.
 */
@CapacitorPlugin(
    name = "Helium",
    permissions = { @Permission(alias = HeliumPlugin.NOTIFICATIONS, strings = { Manifest.permission.POST_NOTIFICATIONS }) }
)
public class HeliumPlugin extends Plugin {

    static final String NOTIFICATIONS = "notifications";

    /** How long a sign-in through another site (SSO, home server) may stay in the app. */
    private static final long EXTERNAL_FLOW_MS = 15 * 60 * 1000;

    private static WeakReference<HeliumPlugin> current = new WeakReference<>(null);

    private long externalFlowUntil;

    @Override
    public void load() {
        current = new WeakReference<>(this);
    }

    /** Forwards a button of the voice notification to the web app. */
    static void dispatchVoiceAction(String action) {
        HeliumPlugin plugin = current.get();
        if (plugin != null) {
            JSObject data = new JSObject();
            data.put("action", action);
            plugin.notifyListeners("voiceAction", data);
        }
    }

    @PluginMethod
    public void getInfo(PluginCall call) {
        JSObject info = new JSObject();
        info.put("platform", "android");
        info.put("version", BuildConfig.VERSION_NAME);
        info.put("server", Servers.current(getContext()));
        info.put("push", hasFirebase());
        info.put("sandbox", false);
        call.resolve(info);
    }

    /** Whether the build contains a Firebase configuration (google-services.json). */
    private boolean hasFirebase() {
        return getContext().getResources().getIdentifier("google_app_id", "string", getContext().getPackageName()) != 0;
    }

    @PluginMethod
    public void connect(PluginCall call) {
        String origin = Servers.normalize(call.getString("url"));
        if (origin == null) {
            call.reject("The server address must be an https URL.", "invalid_url");
            return;
        }
        Servers.set(getContext(), origin);
        call.resolve();
        getActivity().runOnUiThread(() -> getActivity().recreate());
    }

    @PluginMethod
    public void disconnect(PluginCall call) {
        VoiceService.stop(getContext());
        Servers.clear(getContext());
        call.resolve();
        getActivity().runOnUiThread(() -> getActivity().recreate());
    }

    @PluginMethod
    public void startVoice(PluginCall call) {
        String title = call.getString("title", getContext().getString(R.string.voice_title));
        String text = call.getString("text", "");
        boolean muted = Boolean.TRUE.equals(call.getBoolean("muted", false));
        VoiceService.startOrUpdate(getContext(), title, text, muted);
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU && !notificationsGranted()) {
            // The ongoing notification needs the permission to be visible.
            requestPermissionForAlias(NOTIFICATIONS, call, "voicePermission");
            return;
        }
        call.resolve();
    }

    @PermissionCallback
    private void voicePermission(PluginCall call) {
        if (notificationsGranted()) {
            // Post the notification again now that it can be shown.
            String title = call.getString("title", getContext().getString(R.string.voice_title));
            VoiceService.startOrUpdate(getContext(), title, call.getString("text", ""), Boolean.TRUE.equals(call.getBoolean("muted", false)));
        }
        call.resolve();
    }

    private boolean notificationsGranted() {
        return (
            Build.VERSION.SDK_INT < Build.VERSION_CODES.TIRAMISU ||
            getContext().checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) == PackageManager.PERMISSION_GRANTED
        );
    }

    @PluginMethod
    public void stopVoice(PluginCall call) {
        VoiceService.stop(getContext());
        call.resolve();
    }

    /**
     * The next navigations may leave the server (single sign-on, sign-in at
     * the home server) and stay in the app until they return to it.
     */
    @PluginMethod
    public void allowExternalNavigation(PluginCall call) {
        externalFlowUntil = SystemClock.elapsedRealtime() + EXTERNAL_FLOW_MS;
        call.resolve();
    }

    @Override
    public Boolean shouldOverrideLoad(Uri url) {
        String scheme = url.getScheme();
        if (!"https".equalsIgnoreCase(scheme) && !"http".equalsIgnoreCase(scheme)) {
            return null;
        }
        if (Servers.isServer(getContext(), url)) {
            externalFlowUntil = 0;
            String path = url.getPath() != null ? url.getPath() : "";
            if (path.startsWith("/api/files/") || (path.startsWith("/api/backups/") && path.endsWith("/dump"))) {
                // Signed file links: the browser downloads or shows them.
                ((MainActivity) getActivity()).openExternally(url.toString());
                return true;
            }
            return null;
        }
        if (SystemClock.elapsedRealtime() < externalFlowUntil && "https".equalsIgnoreCase(scheme)) {
            return false;
        }
        return null;
    }
}
