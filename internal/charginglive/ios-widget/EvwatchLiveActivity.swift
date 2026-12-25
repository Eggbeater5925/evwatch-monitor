import ActivityKit
import SwiftUI
import WidgetKit

@main
struct EvwatchLiveActivityBundle: WidgetBundle {
    var body: some Widget {
        EvwatchChargingLiveActivity()
    }
}

struct EvwatchChargingLiveActivity: Widget {
    var body: some WidgetConfiguration {
        ActivityConfiguration(for: EvwatchChargingAttributes.self) { context in
            // Lock screen / Notification Center banner
            VStack(alignment: .leading, spacing: 6) {
                HStack {
                    Image(systemName: "bolt.batteryblock.fill")
                        .foregroundStyle(.blue)
                    Text(context.state.title)
                        .font(.headline)
                        .lineLimit(1)
                    Spacer()
                    if context.state.percent >= 0 {
                        Text("\(context.state.percent)%")
                            .font(.headline.monospacedDigit())
                            .foregroundStyle(.blue)
                    }
                }
                if !context.state.body.isEmpty {
                    Text(context.state.body)
                        .font(.caption)
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                }
                if context.state.percent >= 0 {
                    ProgressView(value: Double(min(max(context.state.percent, 0), 100)), total: 100.0)
                        .tint(.blue)
                }
            }
            .padding(14)
            .activityBackgroundTint(Color.black.opacity(0.82))
            .activitySystemActionForegroundColor(.white)
        } dynamicIsland: { context in
            DynamicIsland {
                DynamicIslandExpandedRegion(.leading) {
                    HStack(spacing: 6) {
                        Image(systemName: "bolt.fill")
                            .foregroundStyle(.green)
                        Text(context.attributes.batteryName)
                            .font(.caption.bold())
                    }
                }
                DynamicIslandExpandedRegion(.trailing) {
                    if context.state.percent >= 0 {
                        Text("\(context.state.percent)%")
                            .font(.title3.bold().monospacedDigit())
                            .foregroundStyle(.green)
                    } else {
                        Text(context.state.shortText)
                            .font(.caption.bold())
                            .foregroundStyle(.green)
                    }
                }
                DynamicIslandExpandedRegion(.bottom) {
                    VStack(alignment: .leading, spacing: 6) {
                        if !context.state.body.isEmpty {
                            Text(context.state.body)
                                .font(.caption2)
                                .foregroundStyle(.secondary)
                                .lineLimit(1)
                        }
                        if context.state.percent >= 0 {
                            ProgressView(value: Double(min(max(context.state.percent, 0), 100)), total: 100.0)
                                .tint(.green)
                        }
                    }
                    .padding(.horizontal, 10)
                    .padding(.bottom, 4)
                }
            } compactLeading: {
                Image(systemName: "bolt.fill")
                    .foregroundStyle(.green)
            } compactTrailing: {
                Text(context.state.shortText.isEmpty ? "充电" : context.state.shortText)
                    .font(.caption2.bold().monospacedDigit())
                    .foregroundStyle(.green)
            } minimal: {
                Image(systemName: "bolt.fill")
                    .foregroundStyle(.green)
            }
        }
    }
}
