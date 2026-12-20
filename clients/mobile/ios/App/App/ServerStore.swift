import Foundation

/// The Helium server the app opens. Changing it rebuilds the bridge view
/// controller (App.swift keys the view on `generation`).
final class ServerStore: ObservableObject {
    static let shared = ServerStore()

    private static let key = "serverURL"

    @Published private(set) var generation = 0

    /// The origin of the chosen server, or nil for the server picker.
    var server: String? {
        guard let value = UserDefaults.standard.string(forKey: Self.key) else {
            return nil
        }
        return Self.normalize(value)
    }

    func set(_ origin: String?) {
        if let origin = origin {
            UserDefaults.standard.set(origin, forKey: Self.key)
        } else {
            UserDefaults.standard.removeObject(forKey: Self.key)
        }
        DispatchQueue.main.async {
            self.generation += 1
        }
    }

    /// Reduces a URL to its https origin; nil if it is not one.
    static func normalize(_ value: String) -> String? {
        guard let url = URL(string: value.trimmingCharacters(in: .whitespacesAndNewlines)),
              url.scheme?.lowercased() == "https",
              let host = url.host?.lowercased(), !host.isEmpty,
              url.user == nil, url.password == nil else {
            return nil
        }
        if let port = url.port, port != 443 {
            return "https://\(host):\(port)"
        }
        return "https://\(host)"
    }

    func isServer(_ url: URL?) -> Bool {
        guard let url = url, let server = server else {
            return false
        }
        return Self.normalize(url.absoluteString) == server
    }
}
