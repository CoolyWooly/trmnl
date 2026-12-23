import AppKit
import Foundation

/// Runs the Go core (Contents/MacOS/trmnld -ipc) and mirrors its state.
@MainActor
final class Bridge: ObservableObject {
    static let shared = Bridge()

    @Published private(set) var status: CoreStatus?
    @Published private(set) var config: BridgeConfig?
    @Published private(set) var screen: NSImage?  // on the TRMNL now; nil: it got nothing from this Mac yet
    @Published private(set) var preview: NSImage? // what the next update sends
    @Published private(set) var coreError: String?
    @Published private(set) var coreRunning = false

    static let logURL = FileManager.default.homeDirectoryForCurrentUser
        .appendingPathComponent("Library/Logs/trmnl.log")

    private var process: Process?
    private var stdin: FileHandle?
    private var pending = Data()
    private var quitting = false
    private var restartDelay: TimeInterval = 2

    func start() {
        guard process == nil, !quitting else { return }
        let exe = Bundle.main.bundleURL.appendingPathComponent("Contents/MacOS/trmnld")
        let p = Process()
        p.executableURL = exe
        p.arguments = ["-ipc"]

        let out = Pipe(), inp = Pipe()
        p.standardOutput = out
        p.standardInput = inp
        p.standardError = Self.logHandle()

        out.fileHandleForReading.readabilityHandler = { [weak self] h in
            let data = h.availableData
            DispatchQueue.main.async { self?.consume(data) }
        }
        p.terminationHandler = { [weak self] proc in
            DispatchQueue.main.async { self?.coreExited(code: proc.terminationStatus) }
        }
        do {
            try p.run()
            process = p
            stdin = inp.fileHandleForWriting
            coreRunning = true
            coreError = nil
        } catch {
            coreError = "Не удалось запустить ядро: \(error.localizedDescription)"
            scheduleRestart()
        }
    }

    func stop() {
        quitting = true
        try? stdin?.close() // the core exits when stdin closes
        process?.terminate()
    }

    private static func logHandle() -> FileHandle {
        let fm = FileManager.default
        if !fm.fileExists(atPath: logURL.path) {
            try? fm.createDirectory(at: logURL.deletingLastPathComponent(), withIntermediateDirectories: true)
            fm.createFile(atPath: logURL.path, contents: nil)
        }
        let h = (try? FileHandle(forWritingTo: logURL)) ?? FileHandle.nullDevice
        _ = try? h.seekToEnd()
        return h
    }

    private func coreExited(code: Int32) {
        process = nil
        stdin = nil
        coreRunning = false
        guard !quitting else { return }
        coreError = "Ядро остановилось (код \(code)), перезапускаю…"
        scheduleRestart()
    }

    private func scheduleRestart() {
        let delay = restartDelay
        restartDelay = min(restartDelay * 2, 60)
        DispatchQueue.main.asyncAfter(deadline: .now() + delay) { [weak self] in self?.start() }
    }

    private func consume(_ data: Data) {
        guard !data.isEmpty else { return }
        pending.append(data)
        while let nl = pending.firstIndex(of: 0x0A) {
            let line = pending[pending.startIndex..<nl]
            pending.removeSubrange(pending.startIndex...nl)
            guard !line.isEmpty else { continue }
            do {
                handle(try JSONCoding.decoder.decode(CoreMessage.self, from: Data(line)))
            } catch {
                NSLog("TRMNL: bad message from core: \(error)")
            }
        }
    }

    private func handle(_ m: CoreMessage) {
        switch m.type {
        case "status":
            guard let s = m.status else { return }
            let old = status
            status = s
            restartDelay = 2
            if old?.screenAt != s.screenAt || old?.previewAt != s.previewAt || screen == nil {
                loadScreen(s)
            }
        case "config":
            config = m.config
        case "error":
            coreError = m.error
        default:
            break
        }
    }

    private func loadScreen(_ s: CoreStatus) {
        if s.screenAt.isSet, let img = NSImage(contentsOfFile: s.screenPng) {
            screen = img
        }
        if let img = NSImage(contentsOfFile: s.previewPng) {
            preview = img
        }
    }

    /// When the screen is due to change: in the quiet hours only a pending push redraws it.
    func nextDraw(_ s: CoreStatus) -> String {
        let wake = clockFormat.string(from: s.nextWake)
        guard let q = config?.quiet, q.contains(wake), !s.pushPending else { return wake }
        return q.to
    }

    // MARK: commands

    private func send(_ obj: [String: Any]) {
        guard let stdin, var data = try? JSONSerialization.data(withJSONObject: obj) else { return }
        data.append(0x0A)
        try? stdin.write(contentsOf: data)
    }

    func refreshNow() { send(["cmd": "refresh"]) }
    func forgetDevice() { send(["cmd": "forget"]) }

    func save(_ cfg: BridgeConfig) {
        guard let data = try? JSONCoding.encoder.encode(cfg),
              let obj = try? JSONSerialization.jsonObject(with: data) else { return }
        send(["cmd": "set_config", "config": obj])
    }
}
