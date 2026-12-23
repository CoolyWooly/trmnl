import QuickLook
import SwiftUI

struct MainView: View {
    @ObservedObject var bridge = Bridge.shared
    @Environment(\.openWindow) private var openWindow

    var body: some View {
        VStack(alignment: .leading, spacing: 18) {
            ScreensView(bridge: bridge)
            DeviceCard(bridge: bridge)
            if let sources = bridge.status?.sources, !sources.isEmpty {
                SourcesView(sources: sources)
            }
            if let err = bridge.coreError {
                Label(err, systemImage: "exclamationmark.triangle.fill")
                    .foregroundStyle(.orange)
                    .font(.callout)
            }
            HStack {
                Button {
                    bridge.refreshNow()
                } label: {
                    Label("Обновить сейчас", systemImage: "arrow.clockwise")
                }
                .help("Обновить данные и полностью перерисовать экран при следующем пробуждении TRMNL")
                Spacer()
                Button("Журнал") { NSWorkspace.shared.open(Bridge.logURL) }
                Button("Настройки…") {
                    openWindow(id: "settings")
                    NSApp.activate()
                }
            }
        }
        .padding(20)
        .frame(width: 640)
    }
}

// MARK: - Screen

/// The frame on the TRMNL now and the one the next update sends; a click opens it in Quick Look.
struct ScreensView: View {
    @ObservedObject var bridge: Bridge
    @State private var opened: URL?

    var body: some View {
        let now = bridge.screen == nil ? nil : bridge.status.map { URL(fileURLWithPath: $0.screenPng) }
        let next = bridge.preview == nil ? nil : bridge.status.map { URL(fileURLWithPath: $0.previewPng) }
        HStack(alignment: .top, spacing: 12) {
            if let now {
                ScreenPreview(image: bridge.screen, caption: nowCaption) { opened = now }
            }
            ScreenPreview(image: bridge.preview, caption: nextCaption) { opened = next }
        }
        // Height from the width only: otherwise a taller card shrinks the previews for good.
        .fixedSize(horizontal: false, vertical: true)
        .quickLookPreview($opened, in: [now, next].compactMap { $0 })
    }

    private var nowCaption: String {
        guard let at = bridge.status?.screenAt, at.isSet else { return "Сейчас на экране" }
        return "Сейчас на экране, с \(at.formatted(date: .omitted, time: .shortened))"
    }

    private var nextCaption: String {
        if bridge.screen == nil { return "Превью: TRMNL ещё не получал картинку от этого Мака" }
        guard let at = bridge.status?.nextWake, at > Date() else { return "После следующего обновления" }
        return "После обновления ≈ \(at.formatted(date: .omitted, time: .shortened))"
    }
}

struct ScreenPreview: View {
    let image: NSImage?
    let caption: String
    let open: () -> Void

    var body: some View {
        Button(action: open) { frame }
            .buttonStyle(.plain)
            .disabled(image == nil)
            .help("Открыть крупно")
    }

    private var frame: some View {
        VStack(alignment: .leading, spacing: 6) {
            ZStack {
                RoundedRectangle(cornerRadius: 14)
                    .fill(Color(white: 0.16))
                Group {
                    if let image {
                        Image(nsImage: image)
                            .resizable()
                            .interpolation(.high)
                            .aspectRatio(800.0 / 480.0, contentMode: .fit)
                    } else {
                        Rectangle().fill(Color(white: 0.93))
                            .aspectRatio(800.0 / 480.0, contentMode: .fit)
                            .overlay(ProgressView())
                    }
                }
                .clipShape(RoundedRectangle(cornerRadius: 3))
                .padding(14)
            }
            .aspectRatio(828.0 / 508.0, contentMode: .fit)

            Text(caption)
                .font(.caption)
                .foregroundStyle(.secondary)
        }
    }
}

// MARK: - Device

struct DeviceCard: View {
    @ObservedObject var bridge: Bridge
    @State private var confirmForget = false

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
                switch bridge.status?.phase {
                case nil, "starting":
                    HStack(spacing: 8) {
                        ProgressView().controlSize(.small)
                        Text("Запускаю…")
                    }
                case "bluetooth_unavailable":
                    bluetoothProblem
                case "pairing":
                    pairing
                default:
                    connected
                }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(14)
        .background(RoundedRectangle(cornerRadius: 10).fill(Color.primary.opacity(0.05)))
        .overlay(RoundedRectangle(cornerRadius: 10).strokeBorder(Color.primary.opacity(0.08)))
    }

    private var bluetoothProblem: some View {
        VStack(alignment: .leading, spacing: 8) {
            Label("Bluetooth недоступен", systemImage: "bolt.horizontal.circle")
                .font(.headline)
                .foregroundStyle(.orange)
            Text("Включите Bluetooth и разрешите его для TRMNL в Системных настройках → Конфиденциальность и безопасность → Bluetooth.")
                .font(.callout)
                .fixedSize(horizontal: false, vertical: true)
            Button("Открыть настройки Bluetooth") {
                NSWorkspace.shared.open(URL(string: "x-apple.systempreferences:com.apple.preference.security?Privacy_Bluetooth")!)
            }
        }
    }

    private var pairing: some View {
        VStack(alignment: .leading, spacing: 10) {
            Label("Подключение TRMNL", systemImage: "dot.radiowaves.left.and.right")
                .font(.headline)
            Text("Нажмите кнопку на задней стороне TRMNL. Он проснётся на 30 секунд, приложение найдёт его, подключит и сразу отправит картинку.")
                .font(.callout)
                .fixedSize(horizontal: false, vertical: true)
            HStack(spacing: 8) {
                ProgressView().controlSize(.small)
                Text("Ищу TRMNL поблизости…").foregroundStyle(.secondary)
            }
        }
    }

    @ViewBuilder
    private var connected: some View {
        let s = bridge.status!
        let interval = bridge.config?.intervalMinutes ?? 5
        HStack(alignment: .firstTextBaseline) {
            Label(s.deviceName.isEmpty ? "TRMNL" : s.deviceName, systemImage: "rectangle.inset.filled")
                .font(.headline)
            Spacer()
            StateBadge(status: s, intervalMinutes: interval)
        }

        if s.phase == "connected" {
            HStack(spacing: 8) {
                ProgressView().controlSize(.small)
                Text("TRMNL на связи, обмениваюсь данными…")
            }
        }

        Grid(alignment: .leading, horizontalSpacing: 14, verticalSpacing: 6) {
            if let ok = s.lastOk {
                GridRow {
                    Text("Последняя связь").foregroundStyle(.secondary)
                    Text("\(ok.at.formatted(date: .omitted, time: .shortened)) · \(ok.at, style: .relative) назад")
                }
                GridRow {
                    Text("Батарея").foregroundStyle(.secondary)
                    Text("\(ok.batteryPct)% · \(String(format: "%.2f", Double(ok.batteryMv) / 1000)) В")
                }
                GridRow {
                    Text("Сигнал").foregroundStyle(.secondary)
                    Text("\(ok.rssi) dBm · \(signalWord(ok.rssi))")
                }
            }
            if s.nextWake.isSet && s.nextWake > Date().addingTimeInterval(-60) {
                GridRow {
                    Text("Следующее обновление").foregroundStyle(.secondary)
                    Text("≈ \(s.nextWake.formatted(date: .omitted, time: .shortened))")
                }
            }
            if s.pushPending {
                GridRow {
                    Text("").gridCellUnsizedAxes(.horizontal)
                    Text("Новая картинка уйдёт при следующем пробуждении. Чтобы сразу — нажмите кнопку на TRMNL.")
                        .font(.caption).foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
        }
        .font(.callout)

        if let last = s.last, !last.ok, let err = last.error {
            Label("Последний сеанс не удался: \(err)", systemImage: "exclamationmark.triangle")
                .font(.caption).foregroundStyle(.orange)
        }

        HStack {
            Spacer()
            Button("Отключить TRMNL…") { confirmForget = true }
                .controlSize(.small)
        }
        .confirmationDialog("Отключить этот TRMNL?", isPresented: $confirmForget) {
            Button("Отключить", role: .destructive) { bridge.forgetDevice() }
        } message: {
            Text("Приложение перестанет его обслуживать и подключит первый TRMNL, который проснётся рядом.")
        }
    }

    private func signalWord(_ rssi: Int) -> String {
        switch rssi {
        case (-60)...: return "отличный"
        case (-75)...: return "хороший"
        case (-85)...: return "слабый"
        default: return "очень слабый"
        }
    }
}

struct StateBadge: View {
    let status: CoreStatus
    let intervalMinutes: Int

    var body: some View {
        let (text, color) = describe()
        HStack(spacing: 5) {
            Circle().fill(color).frame(width: 8, height: 8)
            Text(text).font(.callout)
        }
    }

    private func describe() -> (String, Color) {
        if status.phase == "connected" { return ("на связи", .green) }
        guard let ok = status.lastOk else { return ("ждёт первой связи", .secondary) }
        // The device backs off to 30 min when it misses the Mac.
        let stale = TimeInterval(max(intervalMinutes * 3, 35) * 60)
        if Date().timeIntervalSince(ok.at) > stale { return ("давно не выходил на связь", .orange) }
        return ("работает", .green)
    }
}

// MARK: - Sources

struct SourcesView: View {
    let sources: [DataSource]

    var body: some View {
        VStack(alignment: .leading, spacing: 5) {
            ForEach(sources.filter(\.enabled)) { s in
                HStack(spacing: 6) {
                    Image(systemName: s.ok ? "checkmark.circle.fill" : (s.error == nil ? "clock" : "exclamationmark.circle.fill"))
                        .foregroundStyle(s.ok ? .green : (s.error == nil ? .secondary : .orange))
                    Text(s.name)
                    Spacer()
                    if let e = s.error {
                        Text(e).foregroundStyle(.orange).lineLimit(1).truncationMode(.tail)
                    } else if s.at.isSet {
                        Text("обновлено \(s.at.formatted(date: .omitted, time: .shortened))").foregroundStyle(.secondary)
                    }
                }
                .font(.callout)
            }
        }
    }
}
