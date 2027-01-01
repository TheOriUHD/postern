import AppKit
import CoreImage
import CoreImage.CIFilterBuiltins
import PosternKit
import SwiftUI
import UniformTypeIdentifiers

// MARK: - Store lookup

/// One SettingsStore per signed-in engine client, shared by the Settings window, the rule
/// editor windows and Hub administration.
@MainActor
enum SettingsStores {
    private static var current: SettingsStore?

    static func store(for api: APIClient) -> SettingsStore {
        if let s = current, s.api === api { return s }
        let s = SettingsStore(api: api)
        current = s
        return s
    }
}

/// Resolves the store for the signed-in session, or explains why there is none.
struct WithSettingsStore<Content: View>: View {
    @Environment(AppSession.self) private var session
    @ViewBuilder var content: (SettingsStore) -> Content

    var body: some View {
        if let api = session.store?.api {
            let store = SettingsStores.store(for: api)
            content(store)
                .environment(store)
                .task(id: ObjectIdentifier(store)) { if !store.loaded { await store.load() } }
        } else {
            ContentUnavailableView {
                Label(session.saved == nil ? "Not signed in" : "Connecting to your Hub…", systemImage: session.saved == nil ? "person.crop.circle.badge.questionmark" : "arrow.triangle.2.circlepath")
            } description: {
                Text(session.saved == nil ? "Sign in to your Hub to change your settings." : "Settings appear once Postern is connected.")
            }
            .frame(minWidth: 480, minHeight: 320)
        }
    }
}

// MARK: - Loading

/// The state of something loaded from the Hub.
enum SettingsLoad<Value> {
    case loading
    case failed(String)
    case loaded(Value)

    var value: Value? {
        if case .loaded(let v) = self { return v }
        return nil
    }
}

/// A full-pane message for a list that couldn't be loaded, with Try Again.
struct SettingsLoadFailed: View {
    var message: String
    var retry: () async -> Void

    var body: some View {
        ContentUnavailableView {
            Label("Couldn't load this", systemImage: "exclamationmark.triangle")
        } description: {
            Text(message)
        } actions: {
            Button("Try Again") { Task { await retry() } }
        }
        // In a form's row it would sit left of the middle otherwise.
        .frame(maxWidth: .infinity)
    }
}

/// Loading indicator for a pane.
struct SettingsPaneLoading: View {
    var body: some View {
        ProgressView().controlSize(.small).frame(maxWidth: .infinity, minHeight: 120)
    }
}

// MARK: - Errors

/// A red, dismissible line for a failed action.
struct SettingsErrorBanner: View {
    var message: String
    var dismiss: (() -> Void)?

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(.red)
            Text(message).fixedSize(horizontal: false, vertical: true)
            Spacer(minLength: 0)
            if let dismiss {
                Button { dismiss() } label: { Image(systemName: "xmark").font(.caption.weight(.semibold)) }
                    .buttonStyle(.borderless)
                    .help("Dismiss")
            }
        }
        .font(.callout)
        .padding(10)
        .background(.red.opacity(0.08), in: RoundedRectangle(cornerRadius: 8))
    }
}

/// An inline error under a field.
struct SettingsFieldError: View {
    var message: String?
    var body: some View {
        if let message {
            Text(message).font(.caption).foregroundStyle(.red).fixedSize(horizontal: false, vertical: true)
        }
    }
}

/// Runs async work for a button: tracks busy state and keeps the error in words.
@MainActor
@Observable
final class SettingsAction {
    var busy = false
    var error: String?

    func run(fallback: String = String(localized: "That didn't work. Try again."), _ work: @escaping @MainActor () async throws -> Void) {
        guard !busy else { return }
        busy = true
        error = nil
        Task {
            defer { busy = false }
            do { try await work() } catch { self.error = SettingsErrorText.describe(error, fallback: fallback) }
        }
    }

    func perform(fallback: String = String(localized: "That didn't work. Try again."), _ work: @MainActor () async throws -> Void) async -> Bool {
        busy = true
        error = nil
        defer { busy = false }
        do {
            try await work()
            return true
        } catch {
            self.error = SettingsErrorText.describe(error, fallback: fallback)
            return false
        }
    }
}

// MARK: - Colours

/// A row of colour dots, the selected one ringed (mailboxes, spaces, tags, accent).
struct SettingsSwatches: View {
    @Binding var selection: String
    var colors: [String] = SettingsPalette.swatches
    var size: CGFloat = 18

    var body: some View {
        HStack(spacing: 6) {
            ForEach(colors, id: \.self) { hex in
                let on = hex.lowercased() == selection.lowercased()
                Button { selection = hex } label: {
                    Circle()
                        .fill(Color(hex: hex) ?? .gray)
                        .frame(width: size, height: size)
                        .overlay {
                            if on { Image(systemName: "checkmark").font(.system(size: size * 0.5, weight: .bold)).foregroundStyle(.white) }
                        }
                        .overlay(Circle().strokeBorder(.primary.opacity(on ? 0.35 : 0.08), lineWidth: on ? 2 : 1).padding(-3).opacity(on ? 1 : 0))
                }
                .buttonStyle(.plain)
                .help(on ? "Selected color" : "Use this color")
                .accessibilityLabel(Text(hex))
                .accessibilityAddTraits(on ? .isSelected : [])
            }
        }
        .padding(.vertical, 3)
    }
}

/// A small coloured dot (mailbox, space, tag).
struct SettingsColorDot: View {
    var hex: String
    var size: CGFloat = 10
    var body: some View {
        Circle().fill(Color(hex: hex) ?? .gray).frame(width: size, height: size)
    }
}

// MARK: - QR codes

enum SettingsQR {
    /// A crisp QR code for `text` (pairing links, authenticator setup), or nil.
    static func image(_ text: String, scale: CGFloat = 10) -> NSImage? {
        let f = CIFilter.qrCodeGenerator()
        f.message = Data(text.utf8)
        f.correctionLevel = "M"
        guard let out = f.outputImage?.transformed(by: CGAffineTransform(scaleX: scale, y: scale)) else { return nil }
        let rep = NSCIImageRep(ciImage: out)
        let img = NSImage(size: rep.size)
        img.addRepresentation(rep)
        return img
    }
}

struct SettingsQRView: View {
    var text: String
    var size: CGFloat = 180

    var body: some View {
        Group {
            if let img = SettingsQR.image(text) {
                Image(nsImage: img).interpolation(.none).resizable().scaledToFit()
            } else {
                Image(systemName: "qrcode").resizable().scaledToFit().foregroundStyle(.secondary)
            }
        }
        .frame(width: size, height: size)
        .padding(10)
        .background(.white, in: RoundedRectangle(cornerRadius: 10))
        .overlay(RoundedRectangle(cornerRadius: 10).strokeBorder(.black.opacity(0.08)))
    }
}

// MARK: - Files and clipboard

@MainActor
enum SettingsFiles {
    /// Asks where to save and writes `data`. Returns false when canceled.
    @discardableResult
    static func save(_ data: Data, suggestedName: String, type: UTType) throws -> Bool {
        let panel = NSSavePanel()
        panel.nameFieldStringValue = suggestedName
        panel.allowedContentTypes = [type]
        panel.canCreateDirectories = true
        guard panel.runModal() == .OK, let url = panel.url else { return false }
        try data.write(to: url, options: .atomic)
        return true
    }

    static func copy(_ text: String) {
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(text, forType: .string)
    }
}

/// A "Copy" button that says "Copied" for a moment.
struct SettingsCopyButton: View {
    var text: String
    var label: String = String(localized: "Copy")
    @State private var copied = false

    var body: some View {
        Button {
            SettingsFiles.copy(text)
            copied = true
            Task { try? await Task.sleep(for: .seconds(1.6)); copied = false }
        } label: {
            Label(copied ? String(localized: "Copied") : label, systemImage: copied ? "checkmark" : "doc.on.doc")
        }
    }
}

// MARK: - Text

enum SettingsDate {
    static func relative(_ d: Date?) -> String {
        guard let d else { return "never" }
        if abs(d.timeIntervalSinceNow) < 60 { return String(localized: "just now") }
        return d.formatted(.relative(presentation: .named))
    }

    static func short(_ d: Date?) -> String {
        guard let d else { return "—" }
        return d.formatted(date: .abbreviated, time: .shortened)
    }
}

/// Secondary explanatory text under a section.
struct SettingsExplainer: View {
    var text: LocalizedStringKey
    init(_ text: LocalizedStringKey) { self.text = text }
    var body: some View {
        Text(text).font(.callout).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
    }
}

/// A capsule badge ("This Mac", "Default", "Test").
struct SettingsChip: View {
    var text: String
    var tint: Color = .secondary
    var body: some View {
        Text(text)
            .font(.caption2.weight(.semibold))
            .padding(.horizontal, 6)
            .padding(.vertical, 2)
            .foregroundStyle(tint)
            .background(tint.opacity(0.12), in: Capsule())
    }
}

/// Bytes in words ("1.2 GB").
enum SettingsBytes {
    static func of(_ n: Int64) -> String { n <= 0 ? String(localized: "None") : ByteCountFormatter.string(fromByteCount: n, countStyle: .file) }
}

/// A password prompt sheet (turning off two-step sign-in, deleting the account, approving a
/// device after a while).
struct SettingsPasswordPrompt: View {
    var title: String
    var message: String
    var confirm: String
    var destructive = false
    var submit: (String) async -> String?
    @Environment(\.dismiss) private var dismiss
    @State private var password = ""
    @State private var error: String?
    @State private var busy = false

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text(title).font(.headline)
            Text(message).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
            SecureField("Password", text: $password)
                .textContentType(.password)
                .onSubmit(go)
            SettingsFieldError(message: error)
            HStack {
                Spacer()
                Button("Cancel", role: .cancel) { dismiss() }.keyboardShortcut(.cancelAction)
                Button(confirm, role: destructive ? .destructive : nil, action: go)
                    .keyboardShortcut(.defaultAction)
                    .disabled(password.isEmpty || busy)
            }
        }
        .padding(20)
        .frame(width: 380)
    }

    private func go() {
        guard !password.isEmpty, !busy else { return }
        busy = true
        Task {
            error = await submit(password)
            busy = false
            if error == nil { dismiss() }
        }
    }
}

// MARK: - Saved fields

/// A text field that saves when Return is pressed or focus leaves it (the web's SavedInput).
/// An empty value is refused when `required`; `validate` returns a problem in words.
struct SettingsSavedField: View {
    var title: LocalizedStringKey
    var value: String
    var prompt: String = ""
    var required = false
    var monospaced = false
    var validate: (String) -> String? = { _ in nil }
    var save: (String) async throws -> Void

    @State private var text = ""
    @State private var error: String?
    @State private var saved = false
    @FocusState private var focused: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            TextField(title, text: $text, prompt: Text(prompt))
                .font(monospaced ? .system(.body, design: .monospaced) : .body)
                .focused($focused)
                .onSubmit(commit)
                .onChange(of: focused) { if !focused { commit() } }
            SettingsFieldError(message: error)
        }
        .onAppear { text = value }
        .onChange(of: value) { if !focused { text = value } }
    }

    private func commit() {
        let v = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard v != value else { error = nil; return }
        if required && v.isEmpty { error = String(localized: "This can't be empty."); text = value; return }
        if let p = validate(v) { error = p; return }
        error = nil
        Task {
            do { try await save(v) } catch {
                self.error = SettingsErrorText.describe(error, fallback: String(localized: "That wasn't saved. Try again."))
                text = value
            }
        }
    }
}

/// A pane's own action (Add Mailbox, New Rule…) and, optionally, its search field, in a slim bar
/// above the pane. The Settings window draws pane toolbar items as a second, centred toolbar row
/// that makes the window jump in height, so panes don't use the toolbar.
struct SettingsPaneBar<Trailing: View>: ViewModifier {
    var search: Binding<String>?
    var prompt: LocalizedStringKey = "Search"
    @ViewBuilder var trailing: () -> Trailing

    func body(content: Content) -> some View {
        content.safeAreaInset(edge: .top, spacing: 0) {
            HStack(spacing: 10) {
                if let search {
                    TextField(prompt, text: search)
                        .textFieldStyle(.roundedBorder)
                        .frame(maxWidth: 260)
                }
                Spacer()
                trailing()
            }
            .padding(.horizontal, 20)
            .padding(.top, 12)
            .padding(.bottom, 2)
        }
    }
}

extension View {
    /// See SettingsPaneBar.
    func settingsPaneBar<T: View>(search: Binding<String>? = nil, prompt: LocalizedStringKey = "Search", @ViewBuilder trailing: @escaping () -> T) -> some View {
        modifier(SettingsPaneBar(search: search, prompt: prompt, trailing: trailing))
    }
}
