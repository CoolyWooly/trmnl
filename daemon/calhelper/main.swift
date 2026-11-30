// calhelper prints calendar events from macOS Calendar (EventKit) as JSON.
// Usage: calhelper [days]   (default 2: today and tomorrow)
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

let days = Int(CommandLine.arguments.dropFirst().first ?? "2") ?? 2
let cal = Calendar.current
let start = cal.startOfDay(for: Date())
let end = cal.date(byAdding: .day, value: max(days, 1), to: start)!
let predicate = store.predicateForEvents(withStart: start, end: end, calendars: nil)
let events = store.events(matching: predicate)
    .filter { $0.status != .canceled }
    .sorted { ($0.isAllDay ? 0 : 1, $0.startDate) < ($1.isAllDay ? 0 : 1, $1.startDate) }
    .map { Event(title: $0.title ?? "", start: $0.startDate, end: $0.endDate, allDay: $0.isAllDay,
                 calendar: $0.calendar?.title ?? "") }

let enc = JSONEncoder()
enc.dateEncodingStrategy = .iso8601
FileHandle.standardOutput.write(try enc.encode(events))
