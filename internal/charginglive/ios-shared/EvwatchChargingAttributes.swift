import ActivityKit
import Foundation

/// Shared ActivityAttributes between the main app (ChargingLivePlugin) and
/// the WidgetKit extension (EvwatchLiveActivity.appex).
public struct EvwatchChargingAttributes: ActivityAttributes {
    public struct ContentState: Codable, Hashable {
        public var title: String
        public var body: String
        public var shortText: String
        public var percent: Int

        public init(title: String, body: String, shortText: String, percent: Int) {
            self.title = title
            self.body = body
            self.shortText = shortText
            self.percent = percent
        }
    }

    public var batteryName: String

    public init(batteryName: String) {
        self.batteryName = batteryName
    }
}
