import AVFoundation
import CoreLocation
import Foundation
import UIKit
import UserNotifications

/// KeepAlivePlugin keeps self-signed iOS builds alive in the background using
/// either:
///   - "location": 3km low-power CoreLocation (showsBackgroundLocationIndicator = false;
///                 when granted "Always", no blue pill occupies Dynamic Island)
///   - "audio":    silent mixed-mode AVAudioPlayer (.mixWithOthers, auto-resumes
///                 after phone/voice interruptions; zero status-bar indicator)
final class KeepAlivePlugin: NSObject, MyGoPlugin, CLLocationManagerDelegate {
    private var manager: CLLocationManager?
    private var audioPlayer: AVAudioPlayer?
    private var interruptionObserver: NSObjectProtocol?
    private var terminateObserver: NSObjectProtocol?
    private var watchdogTimer: Timer?
    private let watchdogID = "evwatch_keepalive_watchdog"
    private var active = false
    private var mode = "location"
    private var waitingAuth: [PluginReply] = []

    private func ensureManager() -> CLLocationManager {
        if let m = manager {
            return m
        }
        let m = CLLocationManager()
        m.delegate = self
        m.desiredAccuracy = kCLLocationAccuracyThreeKilometers
        m.distanceFilter = 99999
        m.pausesLocationUpdatesAutomatically = false
        manager = m
        return m
    }

    private func statusString(_ st: CLAuthorizationStatus) -> String {
        switch st {
        case .notDetermined: return "notDetermined"
        case .restricted: return "restricted"
        case .denied: return "denied"
        case .authorizedWhenInUse: return "whenInUse"
        case .authorizedAlways: return "always"
        @unknown default: return "unknown"
        }
    }

    private func payload(_ m: CLLocationManager) -> [String: Any] {
        let st = m.authorizationStatus
        return [
            "active": active,
            "mode": mode,
            "status": mode == "audio" ? "audio" : statusString(st),
            "always": st == .authorizedAlways,
        ]
    }

    private func startLocation(_ m: CLLocationManager) {
        stopAudio()
        m.desiredAccuracy = kCLLocationAccuracyThreeKilometers
        m.distanceFilter = 99999
        m.pausesLocationUpdatesAutomatically = false
        m.allowsBackgroundLocationUpdates = true
        m.showsBackgroundLocationIndicator = false
        m.startUpdatingLocation()
        mode = "location"
        active = true
        startWatchdog()
    }

    private func stopLocation() {
        manager?.stopUpdatingLocation()
    }

    private static func makeSilentWavData() -> Data {
        // 1 second of 8000 Hz 16-bit mono PCM silence (16000 bytes + 44-byte WAV header).
        let sampleRate: UInt32 = 8000
        let dataSize: UInt32 = 16000
        var d = Data(capacity: Int(44 + dataSize))
        func appendLE32(_ v: UInt32) {
            var le = v.littleEndian
            d.append(Data(bytes: &le, count: 4))
        }
        func appendLE16(_ v: UInt16) {
            var le = v.littleEndian
            d.append(Data(bytes: &le, count: 2))
        }
        d.append(contentsOf: "RIFF".utf8)
        appendLE32(36 + dataSize)
        d.append(contentsOf: "WAVE".utf8)
        d.append(contentsOf: "fmt ".utf8)
        appendLE32(16)
        appendLE16(1) // PCM
        appendLE16(1) // mono
        appendLE32(sampleRate)
        appendLE32(sampleRate * 2)
        appendLE16(2)
        appendLE16(16)
        d.append(contentsOf: "data".utf8)
        appendLE32(dataSize)
        d.append(Data(count: Int(dataSize)))
        return d
    }

    private func startAudio() throws {
        stopLocation()
        let session = AVAudioSession.sharedInstance()
        try session.setCategory(.playback, options: [.mixWithOthers])
        try session.setActive(true)
        if audioPlayer == nil {
            let p = try AVAudioPlayer(data: Self.makeSilentWavData())
            p.numberOfLoops = -1
            p.volume = 0.0
            p.prepareToPlay()
            audioPlayer = p
        }
        audioPlayer?.play()
        if interruptionObserver == nil {
            interruptionObserver = NotificationCenter.default.addObserver(
                forName: AVAudioSession.interruptionNotification,
                object: session,
                queue: .main
            ) { [weak self] note in
                guard let self = self, self.active, self.mode == "audio" else { return }
                let typeVal = note.userInfo?[AVAudioSessionInterruptionTypeKey] as? UInt
                if typeVal == AVAudioSession.InterruptionType.ended.rawValue {
                    try? AVAudioSession.sharedInstance().setActive(true)
                    self.audioPlayer?.play()
                }
            }
        }
        mode = "audio"
        active = true
        startWatchdog()
    }

    private func startWatchdog() {
        let center = UNUserNotificationCenter.current()
        center.requestAuthorization(options: [.alert, .sound]) { _, _ in }
        if terminateObserver == nil {
            terminateObserver = NotificationCenter.default.addObserver(
                forName: UIApplication.willTerminateNotification,
                object: nil,
                queue: .main
            ) { [weak self] _ in
                guard let self = self, self.active else { return }
                self.postTerminateNoticeNow()
            }
        }
        watchdogTimer?.invalidate()
        feedWatchdog()
        watchdogTimer = Timer.scheduledTimer(withTimeInterval: 55, repeats: true) { [weak self] _ in
            guard let self = self, self.active else { return }
            self.feedWatchdog()
        }
    }

    private func stopWatchdog() {
        watchdogTimer?.invalidate()
        watchdogTimer = nil
        if let obs = terminateObserver {
            NotificationCenter.default.removeObserver(obs)
            terminateObserver = nil
        }
        let center = UNUserNotificationCenter.current()
        center.removePendingNotificationRequests(withIdentifiers: [watchdogID])
        center.removeDeliveredNotifications(withIdentifiers: [watchdogID])
    }

    private func feedWatchdog() {
        let content = UNMutableNotificationContent()
        content.title = "evwatch 后台监控已中断"
        content.body = "检测到后台保活已停止（可能被系统回收），点击恢复充电监测。"
        content.sound = .default
        let trigger = UNTimeIntervalNotificationTrigger(timeInterval: 120, repeats: false)
        let req = UNNotificationRequest(identifier: watchdogID, content: content, trigger: trigger)
        UNUserNotificationCenter.current().add(req, withCompletionHandler: nil)
    }

    private func postTerminateNoticeNow() {
        let content = UNMutableNotificationContent()
        content.title = "evwatch 后台已退出"
        content.body = "点击重新打开以恢复充电监测"
        content.sound = .default
        content.interruptionLevel = .timeSensitive
        // Delay 12s so users who clear all apps in the switcher finish before the banner appears.
        let trigger = UNTimeIntervalNotificationTrigger(timeInterval: 12, repeats: false)
        let req = UNNotificationRequest(identifier: watchdogID, content: content, trigger: trigger)
        UNUserNotificationCenter.current().add(req, withCompletionHandler: nil)
    }

    private func stopAudio() {
        audioPlayer?.stop()
        audioPlayer = nil
        if let obs = interruptionObserver {
            NotificationCenter.default.removeObserver(obs)
            interruptionObserver = nil
        }
        try? AVAudioSession.sharedInstance().setActive(false, options: [.notifyOthersOnDeactivation])
    }

    func call(_ method: String, _ args: [String: Any], _ reply: @escaping PluginReply) {
        DispatchQueue.main.async {
            let m = self.ensureManager()
            switch method {
            case "start":
                let reqMode = (args["mode"] as? String) ?? "location"
                if reqMode == "audio" {
                    do {
                        try self.startAudio()
                        reply(.success(self.payload(m)))
                    } catch {
                        self.active = false
                        reply(.failure(PluginFailure("AudioFailed", error.localizedDescription)))
                    }
                    return
                }
                let st = m.authorizationStatus
                switch st {
                case .notDetermined:
                    self.mode = "location"
                    self.waitingAuth.append(reply)
                    m.requestAlwaysAuthorization()
                case .authorizedWhenInUse, .authorizedAlways:
                    self.startLocation(m)
                    if st == .authorizedWhenInUse {
                        m.requestAlwaysAuthorization()
                    }
                    reply(.success(self.payload(m)))
                default:
                    self.active = false
                    reply(.success(self.payload(m)))
                }
            case "stop":
                self.stopLocation()
                self.stopAudio()
                self.stopWatchdog()
                self.active = false
                reply(.success(self.payload(m)))
            case "status":
                reply(.success(self.payload(m)))
            case "openSettings":
                if let url = URL(string: UIApplication.openSettingsURLString) {
                    UIApplication.shared.open(url)
                }
                reply(.success(nil))
            default:
                reply(.failure(PluginFailure("NoMethod", method)))
            }
        }
    }

    func locationManagerDidChangeAuthorization(_ m: CLLocationManager) {
        let st = m.authorizationStatus
        guard st != .notDetermined else { return }
        if mode == "location" {
            if st == .authorizedWhenInUse || st == .authorizedAlways {
                if !waitingAuth.isEmpty || active {
                    startLocation(m)
                }
            } else {
                stopLocation()
                active = false
            }
        }
        let replies = waitingAuth
        waitingAuth = []
        let res = payload(m)
        for r in replies {
            r(.success(res))
        }
    }

    func locationManager(_ m: CLLocationManager, didUpdateLocations locations: [CLLocation]) {
        // Intentionally no-op: updates only keep the iOS background runloop alive.
    }

    func locationManager(_ m: CLLocationManager, didFailWithError error: Error) {
        // Keepalive tolerates transient location errors without stopping.
    }
}
