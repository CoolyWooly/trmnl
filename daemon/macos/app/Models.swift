import Foundation

// Mirrors internal/core (status, sessions) and internal/app.Config in the Go core.
// JSON keys are snake_case; the decoder converts them.

struct Session: Codable, Equatable {
    var at: Date
    var ok: Bool
    var error: String?
    var batteryMv: Int
    var batteryPct: Int
    var rssi: Int
    var wake: String
    var sent: Bool
    var bytes: Int
    var millis: Int
}

struct DataSource: Codable, Equatable, Identifiable {
    var name: String
    var enabled: Bool
    var ok: Bool
    var error: String?
    var at: Date
    var id: String { name }
}

struct CoreStatus: Codable, Equatable {
    var phase: String
    var bluetoothError: String?
    var deviceId: String
    var deviceName: String
    var last: Session?
    var lastOk: Session?
    var nextWake: Date
    var screenPng: String
    var screenAt: Date
    var previewPng: String
    var previewAt: Date
    var pushPending: Bool
    var sources: [DataSource]?
}

struct BridgeConfig: Codable, Equatable {
    struct Weather: Codable, Equatable {
        var city: String
        var latitude: Double
        var longitude: Double
    }
    struct Calendar: Codable, Equatable {
        var enabled: Bool
        var exclude: [String]?
    }
    struct Claude: Codable, Equatable {
        var enabled: Bool
        var limits: Bool
    }
    struct Device: Codable, Equatable {
        var id: String
        var name: String
    }
    var intervalMinutes: Int
    var weather: Weather
    var calendar: Calendar
    var claude: Claude
    var device: Device
}

struct CoreMessage: Decodable {
    var type: String
    var status: CoreStatus?
    var config: BridgeConfig?
    var error: String?
}

extension Date {
    /// Go's zero time.Time ("0001-01-01T00:00:00Z") means "never".
    var isSet: Bool { timeIntervalSince1970 > 0 }
}

enum JSONCoding {
    static let decoder: JSONDecoder = {
        let d = JSONDecoder()
        d.keyDecodingStrategy = .convertFromSnakeCase
        let frac = ISO8601DateFormatter()
        frac.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        let plain = ISO8601DateFormatter()
        d.dateDecodingStrategy = .custom { dec in
            let s = try dec.singleValueContainer().decode(String.self)
            if let t = frac.date(from: s) ?? plain.date(from: s) { return t }
            return Date(timeIntervalSince1970: -1) // zero time or unparsable: "never"
        }
        return d
    }()

    static let encoder: JSONEncoder = {
        let e = JSONEncoder()
        e.keyEncodingStrategy = .convertToSnakeCase
        return e
    }()
}
