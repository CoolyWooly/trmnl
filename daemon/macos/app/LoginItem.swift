import Foundation

/// "Open at login" through a per-user LaunchAgent that starts the app with
/// --background (no window). launchd also restarts it if it crashes.
enum LoginItem {
    static let label = "local.trmnl.app"

    static var plistURL: URL {
        FileManager.default.homeDirectoryForCurrentUser
            .appendingPathComponent("Library/LaunchAgents/\(label).plist")
    }

    static var isEnabled: Bool { FileManager.default.fileExists(atPath: plistURL.path) }

    static func set(_ on: Bool) throws {
        if !on {
            if isEnabled { try FileManager.default.removeItem(at: plistURL) }
            return
        }
        let exe = Bundle.main.executableURL!.path
        let plist: [String: Any] = [
            "Label": label,
            "ProgramArguments": [exe, "--background"],
            "RunAtLoad": true,
            "KeepAlive": ["SuccessfulExit": false], // restart after a crash, not after "Quit"
            "ProcessType": "Interactive",
        ]
        let data = try PropertyListSerialization.data(fromPropertyList: plist, format: .xml, options: 0)
        try FileManager.default.createDirectory(at: plistURL.deletingLastPathComponent(), withIntermediateDirectories: true)
        try data.write(to: plistURL, options: .atomic)
    }
}
