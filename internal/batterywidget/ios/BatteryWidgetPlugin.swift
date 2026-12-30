import Foundation
import WidgetKit

/// Receives the same JSON payload as the Android widget plugin and publishes
/// it to the WidgetKit extension through the shared App Group (with automatic
/// detection of rewritten App Groups for sideloaded builds and a TrollStore
/// directory fallback).
final class BatteryWidgetPlugin: NSObject, MyGoPlugin {
    private static let defaultSuite = "group.com.evwatch.gui"
    private static let defaultsKey = "evwatch_widget_payload"
    private static let payloadFile = "evwatch_widget_payload.json"
    private static let fallbackDir = URL(fileURLWithPath: "/var/mobile/Library/Application Support/evwatch", isDirectory: true)

    private static func embeddedAppGroups() -> [String] {
        guard let url = Bundle.main.url(forResource: "embedded", withExtension: "mobileprovision"),
              let raw = try? Data(contentsOf: url),
              let xmlStart = raw.range(of: Data("<?xml".utf8)),
              let plistEnd = raw.range(of: Data("</plist>".utf8), in: xmlStart.lowerBound..<raw.endIndex)
        else { return [] }
        let plistData = raw.subdata(in: xmlStart.lowerBound..<plistEnd.upperBound)
        guard let plist = try? PropertyListSerialization.propertyList(from: plistData, options: [], format: nil) as? [String: Any],
              let ent = plist["Entitlements"] as? [String: Any],
              let groups = ent["com.apple.security.application-groups"] as? [String]
        else { return [] }
        return groups.filter { !$0.isEmpty }
    }

    private static func candidateSuites() -> [String] {
        var out: [String] = []
        var seen = Set<String>()
        func add(_ s: String?) {
            guard let s, !s.isEmpty, seen.insert(s).inserted else { return }
            out.append(s)
        }
        // Prefer groups actually present in the provisioning profile first,
        // because self-signing tools often rewrite group.com.evwatch.gui.
        for g in embeddedAppGroups() { add(g) }
        add(defaultSuite)
        if let bid = Bundle.main.bundleIdentifier, !bid.isEmpty {
            add("group." + bid)
        }
        return out
    }

    private func writePayload(_ args: [String: Any]) -> (saved: Bool, groupId: String) {
        guard JSONSerialization.isValidJSONObject(args),
              let data = try? JSONSerialization.data(withJSONObject: args, options: [])
        else { return (false, "") }
        let text = String(data: data, encoding: .utf8) ?? ""
        var wroteGroupFile = false
        var wroteAny = false
        var usedGroup = ""

        for suite in Self.candidateSuites() {
            if let defaults = UserDefaults(suiteName: suite) {
                defaults.set(text, forKey: Self.defaultsKey)
                defaults.synchronize()
                wroteAny = true
                if usedGroup.isEmpty { usedGroup = suite }
            }
            if let dir = FileManager.default.containerURL(forSecurityApplicationGroupIdentifier: suite) {
                let url = dir.appendingPathComponent(Self.payloadFile)
                do {
                    try data.write(to: url, options: .atomic)
                    wroteGroupFile = true
                    wroteAny = true
                    usedGroup = suite
                } catch {
                }
            }
        }

        if !wroteGroupFile {
            // TrollStore / sideload environments may not carry a usable App Group
            // container. Try the shared Application Support path as a fallback.
            try? FileManager.default.createDirectory(at: Self.fallbackDir, withIntermediateDirectories: true)
            let url = Self.fallbackDir.appendingPathComponent(Self.payloadFile)
            if (try? data.write(to: url, options: .atomic)) != nil {
                wroteAny = true
            }
        }
        return (wroteAny, usedGroup)
    }

    private func statusPayload() -> [String: Any] {
        var resolved = ""
        for suite in Self.candidateSuites() {
            if FileManager.default.containerURL(forSecurityApplicationGroupIdentifier: suite) != nil {
                resolved = suite
                break
            }
        }
        return [
            "appGroup": !resolved.isEmpty,
            "groupId": resolved,
            "widgets": 0,
        ]
    }

    func call(_ method: String, _ args: [String: Any], _ reply: @escaping PluginReply) {
        switch method {
        case "update":
            let res = writePayload(args)
            WidgetCenter.shared.reloadAllTimelines()
            var payload = statusPayload()
            payload["saved"] = res.saved
            if !res.groupId.isEmpty { payload["groupId"] = res.groupId }
            reply(.success(payload))
        case "status":
            reply(.success(statusPayload()))
        default:
            reply(.failure(PluginFailure("NoMethod", method)))
        }
    }
}
