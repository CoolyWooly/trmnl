import SwiftUI

struct SettingsView: View {
    @ObservedObject var bridge = Bridge.shared
    @State private var draft: BridgeConfig?
    @State private var excludeText = ""
    @State private var loginItem = LoginItem.isEnabled
    @State private var loginError: String?

    var body: some View {
        Group {
            if let cfg = bridge.config {
                form(cfg)
            } else {
                ProgressView().padding(40)
            }
        }
        .frame(width: 460)
        .onAppear { reset() }
        .onChange(of: bridge.config) { _, _ in if draft == nil { reset() } }
    }

    private func reset() {
        draft = bridge.config
        excludeText = (bridge.config?.calendar.exclude ?? []).joined(separator: ", ")
    }

    private var edited: BridgeConfig? {
        guard var d = draft else { return nil }
        d.calendar.exclude = excludeText.split(separator: ",")
            .map { $0.trimmingCharacters(in: .whitespaces) }
            .filter { !$0.isEmpty }
        return d
    }

    @ViewBuilder
    private func form(_ cfg: BridgeConfig) -> some View {
        let binding = Binding(get: { draft ?? cfg }, set: { draft = $0 })
        VStack(spacing: 0) {
            Form {
                Section("Обновление") {
                    Picker("Интервал", selection: binding.intervalMinutes) {
                        ForEach([5, 10, 15, 30, 60], id: \.self) { Text("\($0) мин").tag($0) }
                    }
                    Text("Чаще — свежее данные, но быстрее садится батарея. По кнопке на TRMNL экран обновляется сразу.")
                        .font(.caption).foregroundStyle(.secondary)
                }
                Section("Погода") {
                    CitySearch(weather: binding.weather)
                }
                Section("Календарь macOS") {
                    Toggle("Отмечать дни с событиями и показывать ближайшее", isOn: binding.calendar.enabled)
                    TextField("Скрыть календари", text: $excludeText, prompt: Text("через запятую, например: Дни рождения"))
                        .disabled(!(draft?.calendar.enabled ?? false))
                }
                Section {
                    Toggle("Расходы Claude Code (по ценам API)", isOn: binding.claude.enabled)
                    Toggle("Лимиты Claude: 5 часов и неделя", isOn: binding.claude.limits)
                } header: {
                    Text("Claude")
                } footer: {
                    Text("Для лимитов приложение читает токен Claude Code из Связки ключей и отправляет его только на api.anthropic.com. Токен обновляется, когда вы запускаете claude в терминале.")
                        .font(.caption).foregroundStyle(.secondary)
                }
                Section("Система") {
                    Toggle("Запускать при входе в систему", isOn: $loginItem)
                        .onChange(of: loginItem) { _, on in
                            do { try LoginItem.set(on); loginError = nil } catch {
                                loginError = error.localizedDescription
                                loginItem = LoginItem.isEnabled
                            }
                        }
                    if let loginError {
                        Text(loginError).font(.caption).foregroundStyle(.red)
                    }
                }
            }
            .formStyle(.grouped)

            HStack {
                Button("Отменить") { reset() }
                    .disabled(edited == bridge.config)
                Spacer()
                Button("Сохранить") {
                    if let e = edited { bridge.save(e); draft = e }
                }
                .keyboardShortcut(.defaultAction)
                .disabled(edited == bridge.config)
            }
            .padding([.horizontal, .bottom], 20)
            .padding(.top, 6)
        }
    }
}

/// City search through the Open-Meteo geocoding API.
struct CitySearch: View {
    @Binding var weather: BridgeConfig.Weather
    @State private var query = ""
    @State private var results: [Place] = []
    @State private var searching = false
    @State private var error: String?

    struct Place: Decodable, Identifiable, Hashable {
        var id: Int
        var name: String
        var latitude: Double
        var longitude: Double
        var country: String?
        var admin1: String?
        var label: String { [name, admin1, country].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: ", ") }
    }

    var body: some View {
        LabeledContent("Город") {
            Text("\(weather.city) · \(String(format: "%.2f, %.2f", weather.latitude, weather.longitude))")
                .foregroundStyle(.secondary)
        }
        HStack {
            TextField("Найти город", text: $query)
                .onSubmit(search)
            Button(action: search) {
                if searching { ProgressView().controlSize(.small) } else { Text("Найти") }
            }
            .disabled(query.trimmingCharacters(in: .whitespaces).isEmpty || searching)
        }
        if let error {
            Text(error).font(.caption).foregroundStyle(.red)
        }
        ForEach(results) { p in
            Button {
                weather = .init(city: p.name, latitude: p.latitude, longitude: p.longitude)
                results = []
                query = ""
            } label: {
                HStack {
                    Text(p.label)
                    Spacer()
                    Image(systemName: "checkmark").opacity(p.name == weather.city ? 1 : 0)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
        }
    }

    private func search() {
        let q = query.trimmingCharacters(in: .whitespaces)
        guard !q.isEmpty else { return }
        var c = URLComponents(string: "https://geocoding-api.open-meteo.com/v1/search")!
        c.queryItems = [.init(name: "name", value: q), .init(name: "count", value: "6"),
                        .init(name: "language", value: "ru"), .init(name: "format", value: "json")]
        searching = true
        error = nil
        Task {
            defer { searching = false }
            do {
                let (data, _) = try await URLSession.shared.data(from: c.url!)
                struct Resp: Decodable { var results: [Place]? }
                results = try JSONDecoder().decode(Resp.self, from: data).results ?? []
                if results.isEmpty { error = "Ничего не нашлось" }
            } catch {
                self.error = "Поиск недоступен: \(error.localizedDescription)"
            }
        }
    }
}
