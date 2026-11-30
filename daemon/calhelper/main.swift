// calhelper prints calendar events from macOS Calendar (EventKit) as JSON.
// Usage: calhelper FROM TO     dates as YYYY-MM-DD (local time), TO exclusive
// Exit code 2 = no calendar access.
import EventKit
import Foundation

struct Event: Codable {
    let title: String
    let start: Date
    let end: Date
    let allDay: Bool
    let calendar: String
}

let fmt = DateFormatter()
fmt.dateFormat = "yyyy-MM-dd"
fmt.timeZone = TimeZone.current
let args = Array(CommandLine.arguments.dropFirst())
guard args.count == 2, let from = fmt.date(from: args[0]), let to = fmt.date(from: args[1]), from < to else {
    FileHandle.standardError.write("usage: calhelper YYYY-MM-DD YYYY-MM-DD\n".data(using: .utf8)!)
    exit(1)
}

let store = EKEventStore()
let sem = DispatchSemaphore(value: 0)
var granted = false
if #available(macOS 14.0, *) {
    store.requestFullAccessToEvents { ok, _ in granted = ok; sem.signal() }
} else {
    store.requestAccess(to: .event) { ok, _ in granted = ok; sem.signal() }
}
sem.wait()
guard granted else {
    FileHandle.standardError.write("calendar access denied\n".data(using: .utf8)!)
    exit(2)
}

let predicate = store.predicateForEvents(withStart: from, end: to, calendars: nil)
let events = store.events(matching: predicate)
    .filter { $0.status != .canceled }
    .sorted { $0.startDate < $1.startDate }
    .map { Event(title: $0.title ?? "", start: $0.startDate, end: $0.endDate, allDay: $0.isAllDay,
                 calendar: $0.calendar?.title ?? "") }

let enc = JSONEncoder()
enc.dateEncodingStrategy = .iso8601
FileHandle.standardOutput.write(try enc.encode(events))
