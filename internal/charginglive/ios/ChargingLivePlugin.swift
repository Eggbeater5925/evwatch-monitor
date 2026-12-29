import ActivityKit
import Foundation
import UIKit
import UserNotifications

/// ChargingLivePlugin provides iOS Live Activities (Dynamic Island + Lock Screen)
/// via ActivityKit, with automatic fallback to a silent single-slot
/// UNNotificationRequest when Live Activities are disabled.
final class ChargingLivePlugin: NSObject, MyGoPlugin {
    private let notifID = "evwatch_charging_live"
    private var activeObserver: NSObjectProtocol?
    private var pendingLive: (title: String, body: String, shortText: String, percent: Int)?
    private var lastLiveError = ""

    override init() {
        super.init()
        activeObserver = NotificationCenter.default.addObserver(
            forName: UIApplication.didBecomeActiveNotification,
            object: nil,
            queue: .main
        ) { [weak self] _ in
            guard let self = self, let pending = self.pendingLive else { return }
            Task {
                if await self.upsertLiveActivity(
                    title: pending.title,
                    body: pending.body,
                    shortText: pending.shortText,
                    percent: pending.percent
                ) {
                    self.pendingLive = nil
                    let center = UNUserNotificationCenter.current()
                    center.removeDeliveredNotifications(withIdentifiers: [self.notifID])
                    center.removePendingNotificationRequests(withIdentifiers: [self.notifID])
                }
            }
        }
    }

    deinit {
        if let obs = activeObserver {
            NotificationCenter.default.removeObserver(obs)
        }
    }

    private func statusPayload(_ settings: UNNotificationSettings) -> [String: Any] {
        let st = settings.authorizationStatus
        let granted = (st == .authorized || st == .provisional || st == .ephemeral)
        let liveEnabled = ActivityAuthorizationInfo().areActivitiesEnabled
        return [
            "sdk": Int(ProcessInfo.processInfo.operatingSystemVersion.majorVersion),
            "canPromote": liveEnabled,
            "granted": granted,
            "lastError": lastLiveError,
            "liveCount": Activity<EvwatchChargingAttributes>.activities.count,
        ]
    }

    func call(_ method: String, _ args: [String: Any], _ reply: @escaping PluginReply) {
        let center = UNUserNotificationCenter.current()
        switch method {
        case "status":
            center.getNotificationSettings { settings in
                reply(.success(self.statusPayload(settings)))
            }
        case "requestPermission":
            center.requestAuthorization(options: [.alert, .sound, .badge]) { _, error in
                if let error = error {
                    reply(.failure(PluginFailure("Failed", error.localizedDescription)))
                    return
                }
                center.getNotificationSettings { settings in
                    reply(.success(self.statusPayload(settings)))
                }
            }
        case "openSettings":
            DispatchQueue.main.async {
                let target = UIApplication.openNotificationSettingsURLString
                if let url = URL(string: target) ?? URL(string: UIApplication.openSettingsURLString) {
                    UIApplication.shared.open(url)
                }
                reply(.success(nil))
            }
        case "update":
            let title = args["title"] as? String ?? "evwatch 充电中"
            let body = args["body"] as? String ?? ""
            let shortText = args["shortText"] as? String ?? ""
            let percent = args["percent"] as? Int ?? -1

            Task {
                self.lastLiveError = ""
                let liveOK = await self.upsertLiveActivity(
                    title: title,
                    body: body,
                    shortText: shortText,
                    percent: percent
                )
                if liveOK {
                    self.pendingLive = nil
                    // Remove fallback banner if Live Activity is active.
                    center.removeDeliveredNotifications(withIdentifiers: [self.notifID])
                    center.removePendingNotificationRequests(withIdentifiers: [self.notifID])
                    center.getNotificationSettings { settings in
                        reply(.success(self.statusPayload(settings)))
                    }
                    return
                }
                // iOS forbids Activity.request() from background; cache so it starts
                // immediately the next time the user brings the app to foreground.
                self.pendingLive = (title, body, shortText, percent)
                // Fallback to silent Notification Center card when Live Activities are unavailable.
                center.getNotificationSettings { settings in
                    let st = settings.authorizationStatus
                    if st == .notDetermined {
                        center.requestAuthorization(options: [.alert, .sound, .badge]) { granted, _ in
                            guard granted else {
                                reply(.failure(PluginFailure("Denied", "notification permission denied")))
                                return
                            }
                            self.postFallbackNotification(center: center, title: title, body: body, reply: reply)
                        }
                        return
                    }
                    let granted = (st == .authorized || st == .provisional || st == .ephemeral)
                    guard granted else {
                        reply(.failure(PluginFailure("Denied", "notification permission denied")))
                        return
                    }
                    self.postFallbackNotification(center: center, title: title, body: body, reply: reply)
                }
            }
        case "clear":
            self.pendingLive = nil
            Task {
                for act in Activity<EvwatchChargingAttributes>.activities {
                    await act.end(nil, dismissalPolicy: .immediate)
                }
                center.removeDeliveredNotifications(withIdentifiers: [self.notifID])
                center.removePendingNotificationRequests(withIdentifiers: [self.notifID])
                reply(.success(nil))
            }
        default:
            reply(.failure(PluginFailure("NoMethod", method)))
        }
    }

    private func upsertLiveActivity(
        title: String,
        body: String,
        shortText: String,
        percent: Int
    ) async -> Bool {
        guard ActivityAuthorizationInfo().areActivitiesEnabled else {
            return false
        }
        let state = EvwatchChargingAttributes.ContentState(
            title: title,
            body: body,
            shortText: shortText,
            percent: percent
        )
        let content = ActivityContent(state: state, staleDate: nil)
        let batteryName = title.components(separatedBy: " · ").first ?? "evwatch"
        let isFull = title.contains("已充满") || shortText == "已充满"
        let activeActivities = Activity<EvwatchChargingAttributes>.activities.filter {
            $0.activityState == .active || $0.activityState == .stale
        }
        if let existing = activeActivities.first {
            if existing.attributes.batteryName == batteryName {
                if isFull {
                    // Show "已充满" briefly, then let iOS auto-dismiss even if app is suspended.
                    await existing.end(content, dismissalPolicy: .after(Date().addingTimeInterval(120)))
                } else {
                    await existing.update(content)
                }
                return true
            }
            // Battery source switched (e.g. 小哈智电 -> 台铃): end old Activity before starting new one.
            for act in activeActivities {
                await act.end(nil, dismissalPolicy: .immediate)
            }
        }
        if isFull {
            return true
        }
        do {
            let attrs = EvwatchChargingAttributes(batteryName: batteryName)
            _ = try Activity<EvwatchChargingAttributes>.request(
                attributes: attrs,
                content: content,
                pushType: nil
            )
            return true
        } catch {
            lastLiveError = String(describing: error)
            return false
        }
    }

    private func postFallbackNotification(
        center: UNUserNotificationCenter,
        title: String,
        body: String,
        reply: @escaping PluginReply
    ) {
        let content = UNMutableNotificationContent()
        content.title = title
        content.body = body
        content.sound = nil
        content.interruptionLevel = .passive
        let req = UNNotificationRequest(identifier: notifID, content: content, trigger: nil)
        center.add(req) { error in
            if let error = error {
                reply(.failure(PluginFailure("Failed", error.localizedDescription)))
                return
            }
            center.getNotificationSettings { settings in
                reply(.success(self.statusPayload(settings)))
            }
        }
    }
}
