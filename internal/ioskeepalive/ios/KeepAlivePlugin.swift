import CoreLocation
import Foundation
import UIKit

/// KeepAlivePlugin uses minimal-power CoreLocation background updates
/// (3km accuracy + 99km distance filter) so self-signed iOS builds stay alive
/// in the background for charging/battery polling without hammering GPS.
final class KeepAlivePlugin: NSObject, MyGoPlugin, CLLocationManagerDelegate {
    private var manager: CLLocationManager?
    private var active = false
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
            "status": statusString(st),
            "always": st == .authorizedAlways,
        ]
    }

    private func startUpdates(_ m: CLLocationManager) {
        m.desiredAccuracy = kCLLocationAccuracyThreeKilometers
        m.distanceFilter = 99999
        m.pausesLocationUpdatesAutomatically = false
        m.allowsBackgroundLocationUpdates = true
        m.showsBackgroundLocationIndicator = true
        m.startUpdatingLocation()
        active = true
    }

    func call(_ method: String, _ args: [String: Any], _ reply: @escaping PluginReply) {
        DispatchQueue.main.async {
            let m = self.ensureManager()
            switch method {
            case "start":
                let st = m.authorizationStatus
                switch st {
                case .notDetermined:
                    self.waitingAuth.append(reply)
                    m.requestAlwaysAuthorization()
                case .authorizedWhenInUse, .authorizedAlways:
                    self.startUpdates(m)
                    if st == .authorizedWhenInUse {
                        m.requestAlwaysAuthorization()
                    }
                    reply(.success(self.payload(m)))
                default:
                    self.active = false
                    reply(.success(self.payload(m)))
                }
            case "stop":
                m.stopUpdatingLocation()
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
        if st == .authorizedWhenInUse || st == .authorizedAlways {
            if !waitingAuth.isEmpty || active {
                startUpdates(m)
            }
        } else {
            m.stopUpdatingLocation()
            active = false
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
