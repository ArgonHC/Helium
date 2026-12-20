import UIKit
import Capacitor

/// Loads the web app of the chosen server, or the bundled server picker
/// (clients/connect) when none is chosen. The picker is also the error page,
/// so an unreachable server leads back to it.
final class HeliumBridgeViewController: CAPBridgeViewController {
    override func instanceDescriptor() -> InstanceDescriptor {
        let descriptor = super.instanceDescriptor()
        if let server = ServerStore.shared.server {
            descriptor.serverURL = server
            descriptor.errorPath = "unreachable.html"
        }
        let version = Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String ?? "0"
        descriptor.appendedUserAgentString = "HeliumApp/\(version) (iOS)"
        descriptor.backgroundColor = UIColor(red: 11 / 255, green: 13 / 255, blue: 18 / 255, alpha: 1)
        return descriptor
    }

    override func capacitorDidLoad() {
        bridge?.registerPluginInstance(HeliumPlugin())
    }
}
