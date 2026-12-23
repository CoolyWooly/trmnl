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

    private var valid: Bool {
        guard let d = draft else { return false }
        return 1...180 ~= d.intervalMinutes && 1...1000 ~= d.fullRefreshFrames
            && (!d.quiet.enabled || d.quiet.from != d.quiet.to)
    }

    /// Text, not `value:format:`: that one updates only on Enter, leaving "Сохранить" disabled while typing.
    private func number(_ value: Binding<Int>) -> Binding<String> {
        Binding(get: { value.wrappedValue == 0 ? "" : String(value.wrappedValue) },
                set: { value.wrappedValue = Int($0.filter(\.isNumber)) ?? 0 })
    }

    private func clock(_ value: Binding<String>) -> Binding<Date> {
        Binding(get: { clockFormat.date(from: value.wrappedValue) ?? Date() },
                set: { value.wrappedValue = clockFormat.string(from: $0) })
    }

    @ViewBuilder
    private func form(_ cfg: BridgeConfig) -> some View {
        let binding = Binding(get: { draft ?? cfg }, set: { draft = $0 })
        VStack(spacing: 0) {
            Form {
                Section("Обновление") {
                    TextField("Интервал, мин", text: number(binding.intervalMinutes), prompt: Text("1–180"))
                    Text("От 1 до 180. Чаще — свежее данные, но быстрее садится батарея. По кнопке на TRMNL экран обновляется сразу.")
                        .font(.caption).foregroundStyle(.secondary)
                    TextField("Полная перерисовка, раз в N кадров", text: number(binding.fullRefreshFrames), prompt: Text("1–1000"))
                    Text("От 1 (каждый кадр) до 1000. Кадр — это каждая новая картинка на экране. При полной перерисовке экран мигает и убирает остаточные следы; между перерисовками меняются только отдельные пиксели.")
                        .font(.caption).foregroundStyle(.secondary)
                }
                Section("Тишина") {
                    Toggle("Не обновлять экран в заданное время", isOn: binding.quiet.enabled)
                    Group {
                        DatePicker("С", selection: clock(binding.quiet.from), displayedComponents: .hourAndMinute)
                        DatePicker("До", selection: clock(binding.quiet.to), displayedComponents: .hourAndMinute)
                    }
                    .disabled(!binding.wrappedValue.quiet.enabled)
                    Text("Можно через полночь, например с 23:00 до 06:00. Кнопка на TRMNL и «Обновить сейчас» обновляют экран и в это время.")
                        .font(.caption).foregroundStyle(.secondary)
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
                .disabled(!valid || edited == bridge.config)
            }
            .padding([.horizontal, .bottom], 20)
            .padding(.top, 6)
        }
    }
}
