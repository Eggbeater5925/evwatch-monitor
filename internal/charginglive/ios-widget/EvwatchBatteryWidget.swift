import AppIntents
import Foundation
import SwiftUI
import WidgetKit

// MARK: - Shared payload (written by BatteryWidgetPlugin into the App Group)

struct WidgetBattery: Codable, Identifiable {
    let id: String
    let name: String?
    let source: String?
    let sourceName: String?
    let available: Bool?
    let hasSoc: Bool?
    let soc: Double?
    let volt: Double?
    let current: Double?
    let status: String?
    let charging: Bool?

    var displayName: String {
        if let n = name, !n.isEmpty { return n }
        if let s = sourceName, !s.isEmpty { return s }
        return "电池"
    }
    var isAvailable: Bool { available ?? false }
    var hasSOC: Bool { hasSoc ?? false }
    var chargingNow: Bool { charging ?? false }
    var statusText: String { status ?? "" }
    var sourceText: String { sourceName ?? "" }
    var bigText: String {
        if hasSOC { return "\(Int((soc ?? 0).rounded()))%" }
        return String(format: "%.1fV", volt ?? 0)
    }
    var voltText: String { String(format: "%.2f V", volt ?? 0) }
    var detailText: String {
        if hasSOC { return String(format: "%.2f A · %@", abs(current ?? 0), statusText) }
        return statusText
    }
}

struct WidgetPayload: Codable {
    let selected: String?
    let iosSelected: String?
    let batteries: [WidgetBattery]?
    let updatedAt: Double?

    var allBatteries: [WidgetBattery] { batteries ?? [] }
}

enum WidgetPayloadStore {
    static let defaultSuite = "group.com.evwatch.gui"
    static let defaultsKey = "evwatch_widget_payload"
    static let fileName = "evwatch_widget_payload.json"
    static let fallbackURL = URL(fileURLWithPath: "/var/mobile/Library/Application Support/evwatch/\(fileName)")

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

    static func candidateSuites() -> [String] {
        var out: [String] = []
        var seen = Set<String>()
        func add(_ s: String?) {
            guard let s, !s.isEmpty, seen.insert(s).inserted else { return }
            out.append(s)
        }
        // Prefer groups actually present in the extension's provisioning profile
        // first, so self-signed builds with rewritten App Group IDs still match.
        for g in embeddedAppGroups() { add(g) }
        add(defaultSuite)
        if let bid = Bundle.main.bundleIdentifier, !bid.isEmpty {
            let parts = bid.split(separator: ".")
            if parts.count > 1 {
                let hostBid = parts.dropLast().joined(separator: ".")
                add("group." + hostBid)
            }
            add("group." + bid)
        }
        return out
    }

    private static func decode(_ data: Data) -> WidgetPayload? {
        try? JSONDecoder().decode(WidgetPayload.self, from: data)
    }

    static func load() -> WidgetPayload? {
        let suites = candidateSuites()
        for suite in suites {
            if let dir = FileManager.default.containerURL(forSecurityApplicationGroupIdentifier: suite) {
                let url = dir.appendingPathComponent(fileName)
                if let data = try? Data(contentsOf: url), let payload = decode(data) {
                    return payload
                }
            }
        }
        for suite in suites {
            if let text = UserDefaults(suiteName: suite)?.string(forKey: defaultsKey),
               let data = text.data(using: .utf8),
               let payload = decode(data) {
                return payload
            }
        }
        if let data = try? Data(contentsOf: fallbackURL), let payload = decode(data) {
            return payload
        }
        return nil
    }
}

private func selectedBattery(_ payload: WidgetPayload?, filters: [String] = []) -> WidgetBattery? {
    guard let payload else { return nil }
    let batteries = payload.allBatteries
    for f in filters where !f.isEmpty {
        if let found = batteries.first(where: { $0.id == f }) {
            return found
        }
        if let found = batteries.first(where: { $0.source == f }) {
            return found
        }
    }
    if let iosSelected = payload.iosSelected, !iosSelected.isEmpty,
       let found = batteries.first(where: { $0.id == iosSelected }) {
        return found
    }
    if let selected = payload.selected, let found = batteries.first(where: { $0.id == selected }) {
        return found
    }
    return batteries.first
}

private func updatedText(_ payload: WidgetPayload?) -> String {
    guard let ts = payload?.updatedAt, ts > 0 else { return "" }
    let df = DateFormatter()
    df.dateFormat = "HH:mm"
    let text = "更新于 " + df.string(from: Date(timeIntervalSince1970: ts))
    if Date().timeIntervalSince1970 - ts > 30 * 60 { return text + " · 数据较旧" }
    return text
}

private struct WidgetSampleData {
    static let payload = WidgetPayload(
        selected: "demo",
        iosSelected: nil,
        batteries: [
            WidgetBattery(
                id: "demo", name: "闪充5250", source: "sczx", sourceName: "闪充智行",
                available: true, hasSoc: true, soc: 70, volt: 53.2, current: 0,
                status: "待机中", charging: false
            )
        ],
        updatedAt: Date().timeIntervalSince1970
    )
}

// MARK: - Timeline

struct BatteryWidgetEntry: TimelineEntry {
    let date: Date
    let payload: WidgetPayload?
    let filterSources: [String]

    init(date: Date, payload: WidgetPayload?, filterSource: String? = nil) {
        self.date = date
        self.payload = payload
        if let s = filterSource, !s.isEmpty {
            self.filterSources = [s]
        } else {
            self.filterSources = []
        }
    }

    init(date: Date, payload: WidgetPayload?, filterSources: [String]) {
        self.date = date
        self.payload = payload
        self.filterSources = filterSources
    }
}

private struct BatteryTimelineProvider: TimelineProvider {
    func placeholder(in context: Context) -> BatteryWidgetEntry {
        BatteryWidgetEntry(date: Date(), payload: WidgetSampleData.payload)
    }

    func getSnapshot(in context: Context, completion: @escaping (BatteryWidgetEntry) -> Void) {
        let payload = context.isPreview ? (WidgetPayloadStore.load() ?? WidgetSampleData.payload) : WidgetPayloadStore.load()
        completion(BatteryWidgetEntry(date: Date(), payload: payload))
    }

    func getTimeline(in context: Context, completion: @escaping (Timeline<BatteryWidgetEntry>) -> Void) {
        let entry = BatteryWidgetEntry(date: Date(), payload: WidgetPayloadStore.load())
        // Data is pushed by the app with WidgetCenter.reloadAllTimelines(); this
        // periodic policy only refreshes the timestamp / stale marker. 30 min
        // keeps WidgetKit's daily refresh budget comfortable.
        let next = Date().addingTimeInterval(30 * 60)
        completion(Timeline(entries: [entry], policy: .after(next)))
    }
}

// MARK: - Palette and background

private struct WidgetPalette {
    static func background(_ scheme: ColorScheme) -> Color {
        scheme == .dark
            ? Color(red: 0.043, green: 0.071, blue: 0.125)
            : Color.white
    }
    static func text(_ scheme: ColorScheme) -> Color {
        scheme == .dark ? Color(red: 0.973, green: 0.980, blue: 0.988) : Color(red: 0.059, green: 0.090, blue: 0.165)
    }
    static func muted(_ scheme: ColorScheme) -> Color {
        scheme == .dark ? Color(red: 0.580, green: 0.639, blue: 0.722) : Color(red: 0.392, green: 0.455, blue: 0.545)
    }
    static func detail(_ scheme: ColorScheme) -> Color {
        scheme == .dark ? Color(red: 0.796, green: 0.835, blue: 0.882) : Color(red: 0.200, green: 0.255, blue: 0.333)
    }
    static func accent(_ scheme: ColorScheme) -> Color {
        scheme == .dark ? Color(red: 0.376, green: 0.647, blue: 0.980) : Color(red: 0.145, green: 0.388, blue: 0.922)
    }
    static func green(_ scheme: ColorScheme) -> Color {
        scheme == .dark ? Color(red: 0.204, green: 0.827, blue: 0.600) : Color(red: 0.020, green: 0.588, blue: 0.412)
    }
    static func tile(_ scheme: ColorScheme) -> Color {
        scheme == .dark ? Color(red: 0.067, green: 0.110, blue: 0.192) : Color(red: 0.945, green: 0.961, blue: 0.976)
    }
    static func track(_ scheme: ColorScheme) -> Color {
        scheme == .dark ? Color(red: 0.118, green: 0.161, blue: 0.231) : Color(red: 0.886, green: 0.910, blue: 0.941)
    }
    static func pill(_ scheme: ColorScheme) -> Color {
        scheme == .dark ? Color(red: 0.090, green: 0.145, blue: 0.329) : Color(red: 0.937, green: 0.965, blue: 1.000)
    }
}

private func batteryProgressFraction(_ b: WidgetBattery?) -> Double {
    guard let b, b.isAvailable else { return 0 }
    if b.hasSOC { return min(max((b.soc ?? 0) / 100.0, 0), 1) }
    let v = b.volt ?? 0
    if v <= 0 { return 0 }
    if v >= 66 { return 0.75 }
    if v >= 60 { return 0.50 }
    return 0.25
}

private func widgetBatteryURL(_ b: WidgetBattery?) -> URL? {
    guard let b, !b.id.isEmpty,
          let encoded = b.id.addingPercentEncoding(withAllowedCharacters: .urlQueryAllowed) else {
        return nil
    }
    return URL(string: "evwatch://battery?id=\(encoded)")
}

private struct WidgetProgressBar: View {
    let fraction: Double
    let tint: Color
    let track: Color
    let height: CGFloat

    var body: some View {
        GeometryReader { geo in
            ZStack(alignment: .leading) {
                Capsule().fill(track)
                Capsule()
                    .fill(tint)
                    .frame(width: max(0, geo.size.width * min(max(fraction, 0), 1)))
            }
        }
        .frame(height: height)
    }
}

private extension View {
    @ViewBuilder
    func evwatchWidgetBackground(_ color: Color) -> some View {
        if #available(iOSApplicationExtension 17.0, *) {
            containerBackground(for: .widget) { color }
        } else {
            background(color)
        }
    }
}

// MARK: - Manual refresh button (iOS 17+ interactive widget)

@available(iOS 17.0, *)
struct RefreshBatteryWidgetIntent: AppIntent {
    static var title: LocalizedStringResource = "刷新电池小组件"
    static var description = IntentDescription("立即重新读取最新缓存数据并刷新小组件。")
    static var openAppWhenRun: Bool = false

    func perform() async throws -> some IntentResult {
        WidgetCenter.shared.reloadAllTimelines()
        return .result()
    }
}

@available(iOS 17.0, *)
private struct WidgetRefreshButton: View {
    let color: Color
    let background: Color

    var body: some View {
        Button(intent: RefreshBatteryWidgetIntent()) {
            Image(systemName: "arrow.clockwise")
                .font(.system(size: 10, weight: .bold))
                .foregroundStyle(color)
                .frame(width: 22, height: 22)
                .background(Circle().fill(background))
                .contentShape(Circle())
        }
        .buttonStyle(.plain)
    }
}

// MARK: - Home screen views

private struct BatteryHomeSmallView: View {
    let entry: BatteryWidgetEntry
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let payload = entry.payload
        let b = selectedBattery(payload, filters: entry.filterSources)
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 5) {
                Image(systemName: "bolt.fill")
                    .font(.system(size: 9, weight: .bold))
                    .foregroundStyle(.white)
                    .padding(4)
                    .background(Circle().fill(WidgetPalette.accent(scheme)))
                Text(b?.displayName ?? "电池状态")
                    .font(.system(size: 11, weight: .semibold))
                    .foregroundStyle(WidgetPalette.text(scheme))
                    .lineLimit(1)
                Spacer(minLength: 2)
                if #available(iOSApplicationExtension 17.0, *) {
                    WidgetRefreshButton(color: WidgetPalette.accent(scheme), background: WidgetPalette.pill(scheme))
                }
            }
            Spacer(minLength: 4)
            if let b, b.isAvailable {
                Text(b.bigText)
                    .font(.system(size: 32, weight: .bold, design: .rounded))
                    .monospacedDigit()
                    .foregroundStyle(b.chargingNow ? WidgetPalette.green(scheme) : WidgetPalette.text(scheme))
                    .minimumScaleFactor(0.7)
                    .lineLimit(1)
                Text(b.hasSOC ? "电量 · \(b.sourceText)" : "电压 · \(b.sourceText)")
                    .font(.system(size: 10))
                    .foregroundStyle(WidgetPalette.muted(scheme))
                    .lineLimit(1)
                    .padding(.top, 1)
                WidgetProgressBar(
                    fraction: batteryProgressFraction(b),
                    tint: b.chargingNow ? WidgetPalette.green(scheme) : WidgetPalette.accent(scheme),
                    track: WidgetPalette.track(scheme),
                    height: 5
                )
                .padding(.top, 6)
                Spacer(minLength: 6)
                HStack(alignment: .firstTextBaseline, spacing: 4) {
                    Text(b.hasSOC ? b.voltText : b.statusText)
                        .font(.system(size: 12, weight: .semibold))
                        .foregroundStyle(WidgetPalette.text(scheme))
                        .lineLimit(1)
                    Spacer(minLength: 2)
                    Text(updatedText(payload))
                        .font(.system(size: 8.5))
                        .foregroundStyle(WidgetPalette.muted(scheme))
                        .lineLimit(1)
                }
                if b.hasSOC {
                    Text(b.detailText)
                        .font(.system(size: 10))
                        .foregroundStyle(WidgetPalette.detail(scheme))
                        .lineLimit(1)
                        .padding(.top, 1)
                }
            } else {
                Text("暂无数据").font(.headline).foregroundStyle(WidgetPalette.muted(scheme))
                Text("打开 evwatch 刷新").font(.caption2).foregroundStyle(WidgetPalette.muted(scheme))
                Spacer(minLength: 0)
            }
        }
        .padding(1)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .evwatchWidgetBackground(WidgetPalette.background(scheme))
        .widgetURL(widgetBatteryURL(b))
    }
}

private func homeMediumBatteries(_ entry: BatteryWidgetEntry) -> [WidgetBattery] {
    let all = entry.payload?.allBatteries ?? []
    if !entry.filterSources.isEmpty {
        var picked: [WidgetBattery] = []
        var seen = Set<String>()
        for key in entry.filterSources where !key.isEmpty {
            if let match = all.first(where: { $0.id == key }) ?? all.first(where: { $0.source == key }) {
                if seen.insert(match.id).inserted {
                    picked.append(match)
                }
            }
            if picked.count >= 3 { break }
        }
        if !picked.isEmpty { return picked }
    }
    return Array(all.prefix(3))
}

private struct BatteryHomeMediumView: View {
    let entry: BatteryWidgetEntry
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let payload = entry.payload
        let batteries = homeMediumBatteries(entry)
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 6) {
                Image(systemName: "bolt.fill")
                    .font(.system(size: 9, weight: .bold))
                    .foregroundStyle(.white)
                    .padding(4)
                    .background(Circle().fill(WidgetPalette.accent(scheme)))
                Text("evwatch 电池状态")
                    .font(.system(size: 12, weight: .semibold))
                    .foregroundStyle(WidgetPalette.text(scheme))
                Spacer(minLength: 4)
                Text(updatedText(payload))
                    .font(.system(size: 9.5))
                    .foregroundStyle(WidgetPalette.muted(scheme))
                    .lineLimit(1)
                if #available(iOSApplicationExtension 17.0, *) {
                    WidgetRefreshButton(color: WidgetPalette.accent(scheme), background: WidgetPalette.pill(scheme))
                }
            }
            if batteries.isEmpty {
                Spacer(minLength: 0)
                HStack {
                    Text("暂无数据 · 打开 evwatch 刷新").font(.caption).foregroundStyle(WidgetPalette.muted(scheme))
                    Spacer()
                }
                Spacer(minLength: 0)
            } else {
                HStack(spacing: 8) {
                    ForEach(batteries) { b in
                        let tile = VStack(alignment: .leading, spacing: 0) {
                            Text(b.displayName)
                                .font(.system(size: 11, weight: .semibold))
                                .foregroundStyle(WidgetPalette.text(scheme))
                                .lineLimit(1)
                            Text(b.isAvailable ? b.bigText : "—")
                                .font(.system(size: 24, weight: .bold, design: .rounded))
                                .monospacedDigit()
                                .foregroundStyle(b.chargingNow ? WidgetPalette.green(scheme) : WidgetPalette.text(scheme))
                                .lineLimit(1)
                                .minimumScaleFactor(0.65)
                                .padding(.top, 3)
                            WidgetProgressBar(
                                fraction: batteryProgressFraction(b),
                                tint: b.chargingNow ? WidgetPalette.green(scheme) : WidgetPalette.accent(scheme),
                                track: WidgetPalette.track(scheme),
                                height: 5
                            )
                            .padding(.top, 5)
                            Text(b.sourceText)
                                .font(.system(size: 10, weight: .semibold))
                                .foregroundStyle(WidgetPalette.accent(scheme))
                                .lineLimit(1)
                                .padding(.top, 5)
                            if b.isAvailable {
                                Text(b.hasSOC ? b.detailText : b.statusText)
                                    .font(.system(size: 9))
                                    .foregroundStyle(WidgetPalette.muted(scheme))
                                    .lineLimit(1)
                                    .padding(.top, 1)
                            }
                        }
                        .padding(.horizontal, 10)
                        .padding(.vertical, 8)
                        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .leading)
                        .background(RoundedRectangle(cornerRadius: 14, style: .continuous).fill(WidgetPalette.tile(scheme)))
                        if let url = widgetBatteryURL(b) {
                            Link(destination: url) { tile }
                        } else {
                            tile
                        }
                    }
                }
            }
        }
        .padding(1)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .evwatchWidgetBackground(WidgetPalette.background(scheme))
        .widgetURL(widgetBatteryURL(batteries.first))
    }
}

private struct BatteryHomeWidgetView: View {
    let entry: BatteryWidgetEntry
    @Environment(\.widgetFamily) private var family

    var body: some View {
        if family == .systemMedium {
            BatteryHomeMediumView(entry: entry)
        } else {
            BatteryHomeSmallView(entry: entry)
        }
    }
}

// MARK: - Lock screen views

private struct BatteryLockWidgetView: View {
    let entry: BatteryWidgetEntry
    @Environment(\.widgetFamily) private var family

    var body: some View {
        let b = selectedBattery(entry.payload, filters: entry.filterSources)
        switch family {
        case .accessoryCircular:
            if let b, b.isAvailable, b.hasSOC {
                Gauge(value: min(max(b.soc ?? 0, 0), 100), in: 0...100) {
                    Image(systemName: "bolt.fill")
                } currentValueLabel: {
                    Text("\(Int((b.soc ?? 0).rounded()))%")
                        .font(.system(.body, design: .rounded).weight(.bold))
                        .minimumScaleFactor(0.6)
                }
                .gaugeStyle(.accessoryCircularCapacity)
            } else {
                ZStack {
                    AccessoryWidgetBackground()
                    VStack(spacing: 0) {
                        Image(systemName: "bolt.fill").font(.caption2)
                        Text(b?.isAvailable == true ? (b?.bigText ?? "—") : "—")
                            .font(.system(size: 12, weight: .bold, design: .rounded))
                            .minimumScaleFactor(0.6)
                            .lineLimit(1)
                    }
                }
            }
        case .accessoryRectangular:
            VStack(alignment: .leading, spacing: 1) {
                HStack(spacing: 4) {
                    Image(systemName: "bolt.fill").font(.caption2)
                    Text(b?.displayName ?? "电池状态").font(.caption.weight(.semibold)).lineLimit(1)
                }
                if let b, b.isAvailable {
                    HStack(alignment: .firstTextBaseline, spacing: 4) {
                        Text(b.bigText)
                            .font(.system(size: 22, weight: .bold, design: .rounded))
                            .monospacedDigit()
                        Text(b.hasSOC ? b.voltText : b.statusText)
                            .font(.caption)
                            .lineLimit(1)
                    }
                    Text(b.hasSOC ? b.detailText : "台铃电压策略")
                        .font(.caption2)
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                } else {
                    Text("暂无数据").font(.caption)
                    Text("打开 evwatch 刷新").font(.caption2)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        case .accessoryInline:
            if let b, b.isAvailable {
                Text("\(b.displayName) \(b.bigText) · \(b.hasSOC ? b.statusText : b.voltText)")
            } else {
                Text("evwatch · 暂无数据")
            }
        default:
            EmptyView()
        }
    }
}

// MARK: - Widget definitions

struct EvwatchBatteryHomeWidget: Widget {
    var body: some WidgetConfiguration {
        StaticConfiguration(kind: "EvwatchBatteryHome", provider: BatteryTimelineProvider()) { entry in
            BatteryHomeWidgetView(entry: entry)
        }
        .configurationDisplayName("电池状态")
        .description("小哈 / 闪充智行 / 台铃的当前电量、电压与充电状态。")
        .supportedFamilies([.systemSmall, .systemMedium])
    }
}

struct EvwatchBatteryLockWidget: Widget {
    var body: some WidgetConfiguration {
        StaticConfiguration(kind: "EvwatchBatteryLock", provider: BatteryTimelineProvider()) { entry in
            BatteryLockWidgetView(entry: entry)
        }
        .configurationDisplayName("电池状态（锁屏）")
        .description("在锁屏显示当前电池的电量、电压和充电状态。")
        .supportedFamilies([.accessoryCircular, .accessoryRectangular, .accessoryInline])
    }
}


// MARK: - Source-specific widgets (choose 小哈 / 闪充智行 / 台铃 in the gallery)

private struct SourceTimelineProvider: TimelineProvider {
    let source: String

    func placeholder(in context: Context) -> BatteryWidgetEntry {
        BatteryWidgetEntry(date: Date(), payload: WidgetSampleData.payload, filterSource: source)
    }

    func getSnapshot(in context: Context, completion: @escaping (BatteryWidgetEntry) -> Void) {
        let payload = context.isPreview ? (WidgetPayloadStore.load() ?? WidgetSampleData.payload) : WidgetPayloadStore.load()
        completion(BatteryWidgetEntry(date: Date(), payload: payload, filterSource: source))
    }

    func getTimeline(in context: Context, completion: @escaping (Timeline<BatteryWidgetEntry>) -> Void) {
        let entry = BatteryWidgetEntry(date: Date(), payload: WidgetPayloadStore.load(), filterSource: source)
        completion(Timeline(entries: [entry], policy: .after(Date().addingTimeInterval(30 * 60))))
    }
}


struct EvwatchBatteryHomeXiaohaWidget: Widget {
    var body: some WidgetConfiguration {
        StaticConfiguration(kind: "EvwatchBatteryHome.xiaoha", provider: SourceTimelineProvider(source: "xiaoha")) { entry in
            BatteryHomeWidgetView(entry: entry)
        }
        .configurationDisplayName("电池状态 · 小哈")
        .description("固定显示小哈来源的电池；在小组件图库中选择要显示的来源。")
        .supportedFamilies([.systemSmall, .systemMedium])
    }
}

struct EvwatchBatteryLockXiaohaWidget: Widget {
    var body: some WidgetConfiguration {
        StaticConfiguration(kind: "EvwatchBatteryLock.xiaoha", provider: SourceTimelineProvider(source: "xiaoha")) { entry in
            BatteryLockWidgetView(entry: entry)
        }
        .configurationDisplayName("锁屏 · 小哈")
        .description("在锁屏固定显示小哈来源的电池。")
        .supportedFamilies([.accessoryCircular, .accessoryRectangular, .accessoryInline])
    }
}

struct EvwatchBatteryHomeSczxWidget: Widget {
    var body: some WidgetConfiguration {
        StaticConfiguration(kind: "EvwatchBatteryHome.sczx", provider: SourceTimelineProvider(source: "sczx")) { entry in
            BatteryHomeWidgetView(entry: entry)
        }
        .configurationDisplayName("电池状态 · 闪充智行")
        .description("固定显示闪充智行来源的电池；在小组件图库中选择要显示的来源。")
        .supportedFamilies([.systemSmall, .systemMedium])
    }
}

struct EvwatchBatteryLockSczxWidget: Widget {
    var body: some WidgetConfiguration {
        StaticConfiguration(kind: "EvwatchBatteryLock.sczx", provider: SourceTimelineProvider(source: "sczx")) { entry in
            BatteryLockWidgetView(entry: entry)
        }
        .configurationDisplayName("锁屏 · 闪充智行")
        .description("在锁屏固定显示闪充智行来源的电池。")
        .supportedFamilies([.accessoryCircular, .accessoryRectangular, .accessoryInline])
    }
}

struct EvwatchBatteryHomeTailgWidget: Widget {
    var body: some WidgetConfiguration {
        StaticConfiguration(kind: "EvwatchBatteryHome.tailg", provider: SourceTimelineProvider(source: "tailg")) { entry in
            BatteryHomeWidgetView(entry: entry)
        }
        .configurationDisplayName("电池状态 · 台铃")
        .description("固定显示台铃来源的电池；在小组件图库中选择要显示的来源。")
        .supportedFamilies([.systemSmall, .systemMedium])
    }
}

struct EvwatchBatteryLockTailgWidget: Widget {
    var body: some WidgetConfiguration {
        StaticConfiguration(kind: "EvwatchBatteryLock.tailg", provider: SourceTimelineProvider(source: "tailg")) { entry in
            BatteryLockWidgetView(entry: entry)
        }
        .configurationDisplayName("锁屏 · 台铃")
        .description("在锁屏固定显示台铃来源的电池。")
        .supportedFamilies([.accessoryCircular, .accessoryRectangular, .accessoryInline])
    }
}


// MARK: - Per-widget battery configuration (iOS 17+, separate extension)

@available(iOS 17.0, *)
struct BatteryChoiceEntity: AppEntity {
    static var typeDisplayRepresentation: TypeDisplayRepresentation = TypeDisplayRepresentation(name: "电池")
    static var defaultQuery = BatteryChoiceQuery()

    let id: String
    let name: String
    let sourceName: String

    var displayRepresentation: DisplayRepresentation {
        if sourceName.isEmpty || sourceName == name {
            return DisplayRepresentation(title: "\(name)")
        }
        return DisplayRepresentation(title: "\(name)", subtitle: "\(sourceName)")
    }
}

@available(iOS 17.0, *)
struct BatteryChoiceQuery: EntityQuery {
    func entities(for identifiers: [BatteryChoiceEntity.ID]) async throws -> [BatteryChoiceEntity] {
        let all = loadEntities()
        let byID = Dictionary(uniqueKeysWithValues: all.map { ($0.id, $0) })
        return identifiers.compactMap { byID[$0] }
    }

    func suggestedEntities() async throws -> [BatteryChoiceEntity] {
        loadEntities()
    }

    private func loadEntities() -> [BatteryChoiceEntity] {
        guard let payload = WidgetPayloadStore.load() else { return [] }
        return payload.allBatteries.map {
            BatteryChoiceEntity(id: $0.id, name: $0.displayName, sourceName: $0.sourceText)
        }
    }
}

@available(iOS 17.0, *)
struct EvwatchBatteryHomeConfigurationIntent: WidgetConfigurationIntent {
    static var title: LocalizedStringResource = "选择显示电池"
    static var description = IntentDescription("中号小组件可多选 1–3 块电池（不选则自动显示前 3 块）；小号显示第一块。")

    @Parameter(title: "电池（最多 3 块）")
    var batteries: [BatteryChoiceEntity]?

    init() {}

    init(batteries: [BatteryChoiceEntity]?) {
        self.batteries = batteries
    }
}

@available(iOS 17.0, *)
struct EvwatchBatteryLockConfigurationIntent: WidgetConfigurationIntent {
    static var title: LocalizedStringResource = "选择电池"
    static var description = IntentDescription("选择锁屏小组件显示的电池。")

    @Parameter(title: "电池")
    var battery: BatteryChoiceEntity?

    init() {}

    init(battery: BatteryChoiceEntity?) {
        self.battery = battery
    }
}

@available(iOS 17.0, *)
struct BatteryHomeIntentProvider: AppIntentTimelineProvider {
    func placeholder(in context: Context) -> BatteryWidgetEntry {
        BatteryWidgetEntry(date: Date(), payload: WidgetSampleData.payload)
    }

    func snapshot(for configuration: EvwatchBatteryHomeConfigurationIntent, in context: Context) async -> BatteryWidgetEntry {
        let payload = context.isPreview ? (WidgetPayloadStore.load() ?? WidgetSampleData.payload) : WidgetPayloadStore.load()
        let ids = (configuration.batteries ?? []).map { $0.id }
        return BatteryWidgetEntry(date: Date(), payload: payload, filterSources: Array(ids.prefix(3)))
    }

    func timeline(for configuration: EvwatchBatteryHomeConfigurationIntent, in context: Context) async -> Timeline<BatteryWidgetEntry> {
        let payload = WidgetPayloadStore.load()
        let ids = (configuration.batteries ?? []).map { $0.id }
        let entry = BatteryWidgetEntry(date: Date(), payload: payload, filterSources: Array(ids.prefix(3)))
        return Timeline(entries: [entry], policy: .after(Date().addingTimeInterval(30 * 60)))
    }
}

@available(iOS 17.0, *)
struct BatteryLockIntentProvider: AppIntentTimelineProvider {
    func placeholder(in context: Context) -> BatteryWidgetEntry {
        BatteryWidgetEntry(date: Date(), payload: WidgetSampleData.payload)
    }

    func snapshot(for configuration: EvwatchBatteryLockConfigurationIntent, in context: Context) async -> BatteryWidgetEntry {
        let payload = context.isPreview ? (WidgetPayloadStore.load() ?? WidgetSampleData.payload) : WidgetPayloadStore.load()
        return BatteryWidgetEntry(date: Date(), payload: payload, filterSource: configuration.battery?.id)
    }

    func timeline(for configuration: EvwatchBatteryLockConfigurationIntent, in context: Context) async -> Timeline<BatteryWidgetEntry> {
        let payload = WidgetPayloadStore.load()
        let entry = BatteryWidgetEntry(date: Date(), payload: payload, filterSource: configuration.battery?.id)
        return Timeline(entries: [entry], policy: .after(Date().addingTimeInterval(30 * 60)))
    }
}

@available(iOS 17.0, *)
struct EvwatchBatteryHomeConfigurableWidget: Widget {
    var body: some WidgetConfiguration {
        AppIntentConfiguration(
            kind: "EvwatchBatteryHomeConfig",
            intent: EvwatchBatteryHomeConfigurationIntent.self,
            provider: BatteryHomeIntentProvider()
        ) { entry in
            BatteryHomeWidgetView(entry: entry)
        }
        .configurationDisplayName("电池状态 · 自选")
        .description("长按编辑小组件，可多选 1–3 块电池（中号并排显示，小号显示第一块）。")
        .supportedFamilies([.systemSmall, .systemMedium])
    }
}

@available(iOS 17.0, *)
struct EvwatchBatteryLockConfigurableWidget: Widget {
    var body: some WidgetConfiguration {
        AppIntentConfiguration(
            kind: "EvwatchBatteryLockConfig",
            intent: EvwatchBatteryLockConfigurationIntent.self,
            provider: BatteryLockIntentProvider()
        ) { entry in
            BatteryLockWidgetView(entry: entry)
        }
        .configurationDisplayName("锁屏 · 自选")
        .description("长按编辑锁屏小组件，选择要显示的电池。")
        .supportedFamilies([.accessoryCircular, .accessoryRectangular, .accessoryInline])
    }
}
