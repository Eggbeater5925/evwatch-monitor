import SwiftUI
import WidgetKit

@main
struct EvwatchConfigurableWidgetBundle: WidgetBundle {
    var body: some Widget {
        EvwatchBatteryHomeConfigurableWidget()
        EvwatchBatteryLockConfigurableWidget()
    }
}
