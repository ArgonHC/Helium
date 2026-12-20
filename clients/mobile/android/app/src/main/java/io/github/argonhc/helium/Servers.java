package io.github.argonhc.helium;

import android.content.Context;
import android.content.SharedPreferences;
import android.net.Uri;
import com.getcapacitor.CapConfig;
import com.getcapacitor.Logger;
import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.nio.charset.StandardCharsets;
import org.json.JSONException;
import org.json.JSONObject;

/** The Helium server the app opens, kept in the shared preferences. */
final class Servers {

    private static final String PREFS = "helium";
    private static final String KEY_SERVER = "server_url";

    private Servers() {}

    /** Returns the origin of the chosen server, or null. */
    static String current(Context context) {
        return normalize(prefs(context).getString(KEY_SERVER, null));
    }

    static void set(Context context, String origin) {
        prefs(context).edit().putString(KEY_SERVER, origin).apply();
    }

    static void clear(Context context) {
        prefs(context).edit().remove(KEY_SERVER).apply();
    }

    /** Reduces a URL to its https origin; null if it is not one. */
    static String normalize(String url) {
        if (url == null) {
            return null;
        }
        Uri u = Uri.parse(url.trim());
        if (!"https".equalsIgnoreCase(u.getScheme()) || u.getHost() == null || u.getHost().isEmpty() || u.getUserInfo() != null) {
            return null;
        }
        String origin = "https://" + u.getHost().toLowerCase(java.util.Locale.ROOT);
        if (u.getPort() != -1 && u.getPort() != 443) {
            origin += ":" + u.getPort();
        }
        return origin;
    }

    static boolean isServer(Context context, Uri url) {
        String server = current(context);
        return server != null && url != null && server.equals(normalize(url.toString()));
    }

    /**
     * The bridge configuration for a server: the bundled configuration with
     * the server as app URL. The picker stays the error page, so an
     * unreachable server leads back to it.
     */
    static CapConfig configFor(Context context, String server) {
        JSONObject plugins = new JSONObject();
        try {
            JSONObject bundled = new JSONObject(readAsset(context, "capacitor.config.json"));
            JSONObject p = bundled.optJSONObject("plugins");
            if (p != null) {
                plugins = p;
            }
        } catch (IOException | JSONException e) {
            Logger.error("Helium", "Cannot read capacitor.config.json", e);
        }
        return new CapConfig.Builder(context)
            .setServerUrl(server)
            .setErrorPath("unreachable.html")
            .setBackgroundColor("#0b0d12")
            .setAppendedUserAgentString("HeliumApp/" + BuildConfig.VERSION_NAME + " (Android)")
            .setLoggingEnabled(BuildConfig.DEBUG)
            .setPluginsConfiguration(plugins)
            .create();
    }

    private static String readAsset(Context context, String name) throws IOException {
        try (InputStream in = context.getAssets().open(name)) {
            ByteArrayOutputStream out = new ByteArrayOutputStream();
            byte[] buf = new byte[8192];
            int n;
            while ((n = in.read(buf)) != -1) {
                out.write(buf, 0, n);
            }
            return out.toString(StandardCharsets.UTF_8.name());
        }
    }

    private static SharedPreferences prefs(Context context) {
        return context.getSharedPreferences(PREFS, Context.MODE_PRIVATE);
    }
}
