import PosternKit
import SwiftUI

/// The AI service (your own key, kept on your Hub) and the optional scam check of new mail.
struct AISettings: View {
    let model: SettingsModel
    @State private var loaded = false
    @State private var ready = false
    @State private var hasKey = false
    @State private var choice = AIProviderChoice.anthropic
    @State private var modelName = ""
    @State private var baseUrl = ""
    @State private var apiKey = ""
    @State private var error: String?
    @State private var saving = false
    @State private var saved = false

    var body: some View {
        Form {
            Section {
                Toggle("Use AI features", isOn: model.binding(\.aiEnabled, .aiEnabled) { .bool($0) })
            } footer: {
                Text("Lets you check a message with your own AI service.")
            }
            Section("AI service") {
                if loaded {
                    Picker("Provider", selection: $choice) {
                        Text("Anthropic").tag(AIProviderChoice.anthropic)
                        Text("OpenAI").tag(AIProviderChoice.openai)
                        Text("Other (OpenAI-compatible)").tag(AIProviderChoice.compatible)
                    }
                    .onChange(of: choice) { baseUrl = choice.field(from: baseUrl) }
                    LabeledContent("Model") {
                        TextField(text: $modelName, prompt: Text(verbatim: choice == .anthropic ? String(localized: "Automatic") : choice == .openai ? "gpt-5-mini" : "llama3.1")) {
                            Text("Model")
                        }
                        .multilineTextAlignment(.trailing)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                    }
                    if choice == .compatible {
                        TextField(text: $baseUrl, prompt: Text(verbatim: "http://ollama.local:11434/v1")) { Text("Web address") }
                            .keyboardType(.URL)
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled()
                    }
                    LabeledContent("API key") {
                        SecureField(text: $apiKey, prompt: Text(verbatim: hasKey ? "••••••••" : "")) { Text("API key") }
                            .multilineTextAlignment(.trailing)
                    }
                    Button("Save") { save() }.disabled(saving)
                    if let error { Text(error).foregroundStyle(.red).font(.footnote) }
                    if saved { Label("AI settings saved", systemImage: "checkmark.circle.fill").foregroundStyle(.green).font(.footnote) }
                } else if let error {
                    Text(error).foregroundStyle(.secondary)
                    Button("Try Again") { Task { await load() } }
                } else {
                    ProgressView()
                }
            }
            if model.store.has("aiScreening") {
                Section {
                    Picker("Check new mail for scams", selection: model.binding(\.aiScreening, .aiScreening) { .string($0.rawValue) }) {
                        Text("Off").tag(AiScreening.off)
                        Text("Show a rating").tag(AiScreening.rate)
                        Text("Show a rating and move scams to Spam").tag(AiScreening.spam)
                    }
                    .pickerStyle(.inline)
                    .labelsHidden()
                    .disabled(!ready)
                } header: {
                    Text("Check new mail for scams")
                } footer: {
                    Text("Only mail from people you don't know is checked. Its sender, subject, links and text are sent to your AI provider. Postern's own checks always run, also without AI.")
                }
            }
        }
        .navigationTitle("AI")
        .navigationBarTitleDisplayMode(.inline)
        .task { await load() }
    }

    private func apply(_ c: SettingsAIConfig) {
        ready = c.ready
        hasKey = c.hasKey
        model.store.noteAIConfig(c)
    }

    private func load() async {
        error = nil
        do {
            let c = try await model.store.api.aiConfig()
            choice = AIProviderChoice(provider: c.provider, baseUrl: c.baseUrl)
            modelName = c.model
            baseUrl = c.baseUrl ?? ""
            apply(c)
            loaded = true
        } catch {
            self.error = error.localizedDescription
        }
    }

    private func save() {
        saving = true
        saved = false
        error = nil
        Task {
            defer { saving = false }
            do {
                let c = try await model.store.api.setAIConfig(provider: choice.provider, model: modelName, baseUrl: choice.baseUrl(typed: baseUrl), apiKey: apiKey)
                apply(c)
                apiKey = ""
                saved = true
            } catch {
                self.error = String(localized: "The AI settings weren't saved. Try again.")
            }
        }
    }
}
