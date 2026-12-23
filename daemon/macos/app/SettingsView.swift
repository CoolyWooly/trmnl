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
