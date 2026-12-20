import Capacitor
import UIKit
import WebKit

/// Native side of the web app integration (web/src/native/mobile.ts):
/// server choice, sign-in flows through other sites and the opening of
/// files. Voice keeps running in the background through the "audio"
/// background mode (Info.plist), which stops WebKit from muting the
/// microphone of a hidden page; startVoice and stopVoice need no native work.
@objc(HeliumPlugin)
public class HeliumPlugin: CAPPlugin, CAPBridgedPlugin {
    public let identifier = "HeliumPlugin"
    public let jsName = "Helium"
    public let pluginMethods: [CAPPluginMethod] = [
        CAPPluginMethod(name: "getInfo", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "connect", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "disconnect", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "startVoice", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "stopVoice", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "allowExternalNavigation", returnType: CAPPluginReturnPromise)
    ]

    /// How long a sign-in through another site (SSO, home server) may stay in the app.
    private static let externalFlowDuration: TimeInterval = 15 * 60

    private var externalFlowUntil: Date?

    @objc func getInfo(_ call: CAPPluginCall) {
        call.resolve([
            "platform": "ios",
            "version": Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String ?? "",
            "server": ServerStore.shared.server ?? NSNull(),
            "push": true,
            "sandbox": Self.apnsSandbox
        ])
    }

    @objc func connect(_ call: CAPPluginCall) {
        guard let origin = ServerStore.normalize(call.getString("url") ?? "") else {
            call.reject("The server address must be an https URL.", "invalid_url")
            return
        }
        call.resolve()
        ServerStore.shared.set(origin)
    }

    @objc func disconnect(_ call: CAPPluginCall) {
        call.resolve()
        ServerStore.shared.set(nil)
    }

    @objc func startVoice(_ call: CAPPluginCall) {
        call.resolve()
    }

    @objc func stopVoice(_ call: CAPPluginCall) {
        call.resolve()
    }

    @objc func allowExternalNavigation(_ call: CAPPluginCall) {
        externalFlowUntil = Date().addingTimeInterval(Self.externalFlowDuration)
        call.resolve()
    }

    override public func shouldOverrideLoad(_ navigationAction: WKNavigationAction) -> NSNumber? {
        guard let url = navigationAction.request.url, let scheme = url.scheme?.lowercased(),
              scheme == "https" || scheme == "http" else {
            return nil
        }
        if ServerStore.shared.isServer(url) {
            externalFlowUntil = nil
            let path = url.path
            if path.hasPrefix("/api/files/") || (path.hasPrefix("/api/backups/") && path.hasSuffix("/dump")) {
                // Signed file links: Safari downloads or shows them.
                DispatchQueue.main.async {
                    UIApplication.shared.open(url)
                }
                return true
            }
            return nil
        }
        if let until = externalFlowUntil, until > Date(), scheme == "https" {
            return false
        }
        return nil
    }

    /// Whether the app is signed for the APNs development environment
    /// (builds installed from Xcode). App Store builds have no provisioning
    /// profile; TestFlight and ad hoc profiles use production.
    static let apnsSandbox: Bool = {
        guard let url = Bundle.main.url(forResource: "embedded", withExtension: "mobileprovision"),
              let data = try? Data(contentsOf: url),
              let text = String(data: data, encoding: .isoLatin1),
              let key = text.range(of: "<key>aps-environment</key>") else {
            return false
        }
        return text[key.upperBound...].prefix(200).contains("<string>development</string>")
    }()
}
