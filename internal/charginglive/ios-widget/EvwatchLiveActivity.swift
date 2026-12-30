import ActivityKit
import SwiftUI
import WidgetKit

@main
struct EvwatchLiveActivityEntry {
    static func main() {
        if #available(iOS 17.0, *) {
            EvwatchLiveActivityOnlyBundle.main()
        } else {
            EvwatchLegacyWidgetBundle.main()
        }
    }
}

struct EvwatchLiveActivityOnlyBundle: WidgetBundle {
    var body: some Widget {
        EvwatchChargingLiveActivity()
    }
}

struct EvwatchLegacyWidgetBundle: WidgetBundle {
    var body: some Widget {
        EvwatchChargingLiveActivity()
        EvwatchBatteryHomeWidget()
        EvwatchBatteryLockWidget()
    }
}

private enum ChargingPalette {
    static let emerald = Color(red: 0.22, green: 0.85, blue: 0.50)
}

private struct ParsedChargingInfo {
    let statusText: String
    let metrics: [String]
    let detailText: String

    var metricsText: String {
        metrics.joined(separator: " · ")
    }

    static func parse(title: String, body: String, percent: Int) -> ParsedChargingInfo {
        let titleParts = title.components(separatedBy: " · ")
        let rawStatus = titleParts.count > 1 ? titleParts.dropFirst().joined(separator: " · ") : "充电中"
        let cleanedStatus: String
        if percent >= 0 {
            let suffix = " \(percent)%"
            cleanedStatus = rawStatus.hasSuffix(suffix)
                ? String(rawStatus.dropLast(suffix.count))
                : rawStatus
        } else {
            cleanedStatus = rawStatus
        }

        let bodyParts = body
            .components(separatedBy: " · ")
            .map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }
            .filter { !$0.isEmpty }

        var metrics: [String] = []
        var details: [String] = []
        for part in bodyParts {
            let upper = part.uppercased()
            let isMetric = (upper.hasSuffix("V") || upper.hasSuffix("A") || upper.hasSuffix("W"))
                && part.first?.isNumber == true
            if isMetric {
                metrics.append(part)
            } else {
                details.append(part)
            }
        }

        return ParsedChargingInfo(
            statusText: cleanedStatus.isEmpty ? "充电中" : cleanedStatus,
            metrics: metrics,
            detailText: details.joined(separator: " · ")
        )
    }
}

private struct ChargingRingIcon: View {
    let percent: Int
    let size: CGFloat
    let lineWidth: CGFloat
    let iconSize: CGFloat

    var body: some View {
        if percent >= 0 {
            let progress = Double(min(max(percent, 0), 100)) / 100.0
            ZStack {
                Circle()
                    .inset(by: lineWidth / 2)
                    .stroke(ChargingPalette.emerald.opacity(0.24), lineWidth: lineWidth)
                Circle()
                    .inset(by: lineWidth / 2)
                    .trim(from: 0, to: progress)
                    .stroke(
                        ChargingPalette.emerald,
                        style: StrokeStyle(lineWidth: lineWidth, lineCap: .round)
                    )
                    .rotationEffect(.degrees(-90))
                Image(systemName: "bolt.fill")
                    .font(.system(size: iconSize, weight: .bold))
                    .foregroundStyle(ChargingPalette.emerald)
            }
            .frame(width: size, height: size)
        } else {
            Image(systemName: "bolt.circle.fill")
                .font(.system(size: size, weight: .semibold))
                .symbolRenderingMode(.hierarchical)
                .foregroundStyle(ChargingPalette.emerald)
        }
    }
}

private struct ChargingBadgeIcon: View {
    let size: CGFloat
    let cornerRadius: CGFloat
    let iconSize: CGFloat

    var body: some View {
        ZStack {
            RoundedRectangle(cornerRadius: cornerRadius, style: .continuous)
                .fill(ChargingPalette.emerald.opacity(0.18))
            Image(systemName: "bolt.fill")
                .font(.system(size: iconSize, weight: .semibold))
                .foregroundStyle(ChargingPalette.emerald)
        }
        .frame(width: size, height: size)
    }
}

struct EvwatchChargingLiveActivity: Widget {
    var body: some WidgetConfiguration {
        ActivityConfiguration(for: EvwatchChargingAttributes.self) { context in
            let parsed = ParsedChargingInfo.parse(
                title: context.state.title,
                body: context.state.body,
                percent: context.state.percent
            )
            let clamped = min(max(context.state.percent, 0), 100)
            let subtitle = parsed.detailText.isEmpty ? parsed.statusText : parsed.detailText

            // Lock screen / Notification Center banner
            VStack(alignment: .leading, spacing: 10) {
                HStack(spacing: 10) {
                    ChargingBadgeIcon(size: 32, cornerRadius: 9, iconSize: 15)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(context.attributes.batteryName)
                            .font(.subheadline.weight(.semibold))
                            .foregroundStyle(.white)
                            .lineLimit(1)
                        Text(subtitle)
                            .font(.caption)
                            .foregroundStyle(.white.opacity(0.72))
                            .lineLimit(1)
                    }
                    Spacer(minLength: 8)
                    if context.state.percent >= 0 {
                        HStack(alignment: .firstTextBaseline, spacing: 1) {
                            Text("\(clamped)")
                                .font(.system(size: 26, weight: .bold, design: .rounded))
                                .monospacedDigit()
                                .foregroundStyle(ChargingPalette.emerald)
                            Text("%")
                                .font(.caption.weight(.bold))
                                .foregroundStyle(ChargingPalette.emerald.opacity(0.85))
                        }
                    } else {
                        Text(context.state.shortText.isEmpty ? "充电中" : context.state.shortText)
                            .font(.subheadline.weight(.semibold))
                            .foregroundStyle(ChargingPalette.emerald)
                    }
                }

                if context.state.percent >= 0 {
                    ProgressView(value: Double(clamped), total: 100.0)
                        .tint(ChargingPalette.emerald)
                }

                if !parsed.metricsText.isEmpty {
                    HStack(spacing: 6) {
                        Image(systemName: "bolt.horizontal.fill")
                            .font(.system(size: 10, weight: .medium))
                            .foregroundStyle(ChargingPalette.emerald.opacity(0.9))
                        Text(parsed.metricsText)
                            .font(.caption.weight(.medium).monospacedDigit())
                            .foregroundStyle(.white.opacity(0.85))
                            .lineLimit(1)
                    }
                }
            }
            .padding(16)
            .activityBackgroundTint(Color.black.opacity(0.80))
            .activitySystemActionForegroundColor(.white)
        } dynamicIsland: { context in
            let parsed = ParsedChargingInfo.parse(
                title: context.state.title,
                body: context.state.body,
                percent: context.state.percent
            )
            let clamped = min(max(context.state.percent, 0), 100)

            return DynamicIsland {
                DynamicIslandExpandedRegion(.leading) {
                    HStack(spacing: 8) {
                        ChargingBadgeIcon(size: 28, cornerRadius: 8, iconSize: 13)
                        VStack(alignment: .leading, spacing: 1) {
                            Text(context.attributes.batteryName)
                                .font(.subheadline.weight(.semibold))
                                .foregroundStyle(.white)
                                .lineLimit(1)
                            Text(parsed.statusText)
                                .font(.caption2)
                                .foregroundStyle(.secondary)
                                .lineLimit(1)
                        }
                    }
                }
                DynamicIslandExpandedRegion(.trailing) {
                    if context.state.percent >= 0 {
                        HStack(alignment: .firstTextBaseline, spacing: 1) {
                            Text("\(clamped)")
                                .font(.system(size: 24, weight: .bold, design: .rounded))
                                .monospacedDigit()
                                .foregroundStyle(ChargingPalette.emerald)
                            Text("%")
                                .font(.caption.weight(.semibold))
                                .foregroundStyle(ChargingPalette.emerald.opacity(0.85))
                        }
                    } else {
                        Text(context.state.shortText.isEmpty ? "充电中" : context.state.shortText)
                            .font(.subheadline.weight(.semibold))
                            .foregroundStyle(ChargingPalette.emerald)
                    }
                }
                DynamicIslandExpandedRegion(.bottom) {
                    VStack(alignment: .leading, spacing: 8) {
                        if context.state.percent >= 0 {
                            ProgressView(value: Double(clamped), total: 100.0)
                                .tint(ChargingPalette.emerald)
                        }
                        if !parsed.metricsText.isEmpty || !parsed.detailText.isEmpty {
                            HStack(spacing: 6) {
                                if !parsed.metricsText.isEmpty {
                                    Text(parsed.metricsText)
                                        .font(.caption2.weight(.medium).monospacedDigit())
                                        .foregroundStyle(.white.opacity(0.88))
                                        .lineLimit(1)
                                }
                                Spacer(minLength: 4)
                                if !parsed.detailText.isEmpty {
                                    HStack(spacing: 3) {
                                        Image(systemName: "clock")
                                            .font(.system(size: 10, weight: .medium))
                                            .foregroundStyle(.secondary)
                                        Text(parsed.detailText)
                                            .font(.caption2)
                                            .foregroundStyle(.secondary)
                                            .lineLimit(1)
                                    }
                                }
                            }
                        }
                    }
                    .padding(.horizontal, 6)
                    .padding(.bottom, 4)
                }
            } compactLeading: {
                ChargingRingIcon(
                    percent: context.state.percent,
                    size: 17,
                    lineWidth: 2.0,
                    iconSize: 8.5
                )
            } compactTrailing: {
                if context.state.percent >= 0 {
                    Text("\(clamped)%")
                        .font(.system(size: 13, weight: .semibold, design: .rounded))
                        .monospacedDigit()
                        .foregroundStyle(ChargingPalette.emerald)
                } else {
                    Text(context.state.shortText.isEmpty ? "充电" : context.state.shortText)
                        .font(.system(size: 12, weight: .semibold, design: .rounded))
                        .foregroundStyle(ChargingPalette.emerald)
                }
            } minimal: {
                ChargingRingIcon(
                    percent: context.state.percent,
                    size: 17,
                    lineWidth: 2.0,
                    iconSize: 8.5
                )
            }
            .keylineTint(ChargingPalette.emerald)
        }
    }
}
