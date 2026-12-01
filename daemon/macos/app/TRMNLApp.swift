import AppKit
import SwiftUI

/// Started by the login LaunchAgent: no window, just the menu bar icon.
let launchedInBackground = CommandLine.arguments.contains("--background")
let showWindowNotification = Notification.Name("local.trmnl.app.show")

@main
struct TRMNLApp: App {
    @NSApplicationDelegateAdaptor(AppDelegate.self) private var delegate

    var body: some Scene {
        Window("TRMNL", id: "main") {
            MainView()
        }
        .windowResizability(.contentSize)
        .defaultLaunchBehavior(launchedInBackground ? .suppressed : .presented)

        Window("Настройки TRMNL", id: "settings") {
            SettingsView()
        }
        .windowResizability(.contentSize)
        .defaultLaunchBehavior(.suppressed)

        MenuBarExtra {
            MenuContent()
        } label: {
            MenuBarLabel()
        }
    }
}

final class AppDelegate: NSObject, NSApplicationDelegate {
    func applicationWillFinishLaunching(_ notification: Notification) {
        // One copy only: two cores would fight over the TRMNL.
        let me = NSRunningApplication.current
        let others = NSRunningApplication.runningApplications(withBundleIdentifier: Bundle.main.bundleIdentifier ?? "")
            .filter { $0.processIdentifier != me.processIdentifier }
        if !others.isEmpty {
            if !launchedInBackground {
                DistributedNotificationCenter.default().postNotificationName(showWindowNotification, object: nil, deliverImmediately: true)
            }
            exit(0)
        }
        DistributedNotificationCenter.default().addObserver(forName: showWindowNotification, object: nil, queue: .main) { _ in
            WindowOpener.shared.open("main")
        }
    }

    func applicationDidFinishLaunching(_ notification: Notification) {
        Bridge.shared.start()
        if !launchedInBackground { NSApp.activate() }
    }

    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows: Bool) -> Bool {
        WindowOpener.shared.open("main")
        return true
    }

    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { false }

    func applicationWillTerminate(_ notification: Notification) {
        Bridge.shared.stop()
    }
}

/// Lets non-view code open SwiftUI windows (the action is captured from the menu bar label).
final class WindowOpener {
    static let shared = WindowOpener()
    var action: OpenWindowAction?

    func open(_ id: String) {
        action?(id: id)
        NSApp.activate()
    }
}

struct MenuBarLabel: View {
    @Environment(\.openWindow) private var openWindow
    @ObservedObject var bridge = Bridge.shared

    var body: some View {
        Image(systemName: symbol)
            .onAppear { WindowOpener.shared.action = openWindow }
    }

    private var symbol: String {
        switch bridge.status?.phase {
        case "bluetooth_unavailable": return "exclamationmark.triangle"
        case "pairing": return "rectangle.dashed"
        default: return "rectangle.inset.filled"
        }
    }
}

struct MenuContent: View {
    @ObservedObject var bridge = Bridge.shared
    @Environment(\.openWindow) private var openWindow

    var body: some View {
        Text(statusLine)
        if let ok = bridge.status?.lastOk {
            Text("Батарея \(ok.batteryPct)% · связь в \(ok.at.formatted(date: .omitted, time: .shortened))")
        }
        Divider()
        Button("Открыть TRMNL") {
            openWindow(id: "main")
            NSApp.activate()
        }
        Button("Обновить сейчас") { bridge.refreshNow() }
        Button("Настройки…") {
            openWindow(id: "settings")
            NSApp.activate()
        }
        .keyboardShortcut(",")
        Divider()
        Button("Выйти из TRMNL") { NSApp.terminate(nil) }
            .keyboardShortcut("q")
    }

    private var statusLine: String {
        guard let s = bridge.status else { return "TRMNL: запуск…" }
        switch s.phase {
        case "bluetooth_unavailable": return "Bluetooth недоступен"
        case "pairing": return "Жду TRMNL: нажмите на нём кнопку"
        case "connected": return "\(s.deviceName): на связи"
        default:
            if s.nextWake.isSet && s.nextWake > Date() {
                return "\(s.deviceName): обновление в \(s.nextWake.formatted(date: .omitted, time: .shortened))"
            }
            return "\(s.deviceName): жду пробуждения"
        }
    }
}
