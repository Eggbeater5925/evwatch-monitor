import Foundation
import WidgetKit

/// Receives the same JSON payload as the Android widget plugin and publishes
/// it to the WidgetKit extension through the shared App Group.
final class BatteryWidgetPlugin: NSObject, MyGoPlugin {
    private static let suite = "group.com.evwatch.gui"
    private static let defaultsKey = "evwatch_widget_payload"
    private static let payloadFile = "evwatch_widget_payload.json"

    private func writePayload(_ args: [String: Any]) -> Bool {
        guard JSONSerialization.isValidJSONObject(args),
              let data = try? JSONSerialization.data(withJSONObject: args, options: [])
        else { return false }
        let text = String(data: data, encoding: .utf8) ?? ""
        var wrote = false
        if let defaults = UserDefaults(suiteName: Self.suite) {
            defaults.set(text, forKey: Self.defaultsKey)
            defaults.synchronize()
            wrote = true
        }
        if let dir = FileManager.default.containerURL(forSecurityApplicationGroupIdentifier: Self.suite) {
            let url = dir.appendingPathComponent(Self.payloadFile)
            do {
                try data.write(to: url, options: .atomic)
                wrote = true
            } catch {
            }
        } else {
            // TrollStore / sideload environments may not carry the App Group
            // entitlement. If the sandbox is relaxed, both processes can still
            // meet in the user's Application Support directory.
            let dir = URL(fileURLWithPath: "/var/mobile/Library/Application Support/evwatch", isDirectory: true)
            try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
            let url = dir.appendingPathComponent(Self.payloadFile)
            if (try? data.write(to: url, options: .atomic)) != nil { wrote = true }
        }
        return wrote
    }

    private func statusPayload() -> [String: Any] {
        let groupReady = FileManager.default.containerURL(forSecurityApplicationGroupIdentifier: Self.suite) != nil
        return [
            "appGroup": groupReady,
            "widgets": 0,
        ]
    }

    func call(_ method: String, _ args: [String: Any], _ reply: @escaping PluginReply) {
        switch method {
        case "update":
            let ok = writePayload(args)
            WidgetCenter.shared.reloadAllTimelines()
            var payload = statusPayload()
            payload["saved"] = ok
            reply(.success(payload))
        case "status":
            reply(.success(statusPayload()))
        default:
            reply(.failure(PluginFailure("NoMethod", method)))
        }
    }
}
