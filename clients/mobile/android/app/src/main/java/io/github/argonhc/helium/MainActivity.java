package io.github.argonhc.helium;

import android.content.ActivityNotFoundException;
import android.content.Intent;
import android.net.Uri;
import android.os.Bundle;
import android.webkit.WebView;
import com.getcapacitor.BridgeActivity;

/**
 * Hosts the web app of the chosen Helium server. Without a server the
 * bundled server picker (clients/connect) is shown; with one the bridge
 * loads the server itself, so the app always runs the web app version that
 * matches the server.
 */
public class MainActivity extends BridgeActivity {

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        registerPlugin(HeliumPlugin.class);
        String server = Servers.current(this);
        if (server != null) {
            config = Servers.configFor(this, server);
        }
        super.onCreate(savedInstanceState);
        Notifications.createChannels(this);
        if (bridge != null) {
            WebView webView = bridge.getWebView();
            // Files are served from signed links: hand them to the browser,
            // which saves or opens them.
            webView.setDownloadListener((url, userAgent, contentDisposition, mimetype, contentLength) -> openExternally(url));
            // Keep the renderer important while the app is in the background,
            // so voice keeps running next to the foreground service.
            webView.setRendererPriorityPolicy(WebView.RENDERER_PRIORITY_IMPORTANT, false);
        }
    }

    void openExternally(String url) {
        try {
            startActivity(new Intent(Intent.ACTION_VIEW, Uri.parse(url)));
        } catch (ActivityNotFoundException ignored) {
            // No browser installed: nothing can open the file.
        }
    }

    @Override
    public void onDestroy() {
        if (isFinishing()) {
            VoiceService.stop(this);
        }
        super.onDestroy();
    }
}
