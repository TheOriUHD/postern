import AppKit
import Observation
import PosternKit
import SwiftUI

/// The one notice at the bottom of the mail windows ("Archived · Undo"), like the web app's
/// snackbar. Notices with Undo stay 6 s, others 3 s.
@MainActor
@Observable
final class ToastCenter {
    static let shared = ToastCenter()

    struct Toast: Identifiable, Equatable {
        let id = UUID()
        var text: String
        var hasUndo: Bool
        var actionTitle: String?
        static func == (a: Toast, b: Toast) -> Bool { a.id == b.id && a.text == b.text }
    }

    private(set) var toast: Toast?
    @ObservationIgnored private var undo: (@MainActor () async -> Void)?
    @ObservationIgnored private var hideTask: Task<Void, Never>?

    static let undoDuration: Duration = .seconds(6)

    func show(_ text: String, actionTitle: String? = nil, stays: Duration? = nil, undo: (@MainActor () async -> Void)? = nil) {
        self.undo = undo
        toast = Toast(text: text, hasUndo: undo != nil, actionTitle: actionTitle)
        hideTask?.cancel()
        let duration: Duration = stays ?? (undo != nil ? Self.undoDuration : .seconds(3))
        hideTask = Task { [weak self] in
            try? await Task.sleep(for: duration)
            guard !Task.isCancelled else { return }
            withAnimation(.easeOut(duration: 0.2)) { self?.toast = nil }
            self?.undo = nil
        }
    }

    func performUndo() {
        guard let undo else { return }
        self.undo = nil
        hideTask?.cancel()
        withAnimation(.easeOut(duration: 0.2)) { toast = nil }
        Task { await undo() }
    }

    func dismiss() {
        hideTask?.cancel()
        undo = nil
        withAnimation(.easeOut(duration: 0.2)) { toast = nil }
    }
}

/// Opens compose windows from anywhere (menus, toasts, the conversation, the Dock).
@MainActor
final class ComposeRouter {
    static let shared = ComposeRouter()
    var openWindow: OpenWindowAction?

    func open(_ request: ComposeRequest) {
        openWindow?(id: WindowID.compose, value: request)
    }
}

enum WindowID {
    static let main = "main"
    static let welcome = "welcome"
    static let compose = "compose"
    static let source = "source"
}

/// The notice view, at the bottom centre of a mail window.
struct ToastOverlay: View {
    @State private var center = ToastCenter.shared

    var body: some View {
        VStack {
            Spacer()
            if let t = center.toast {
                HStack(spacing: 14) {
                    Text(t.text)
                        .lineLimit(2)
                    if t.hasUndo {
                        Button(t.actionTitle ?? String(localized: "Undo")) { center.performUndo() }
                            .buttonStyle(.borderless)
                            .fontWeight(.semibold)
                            .foregroundStyle(Color.accentColor)
                    }
                    Button {
                        center.dismiss()
                    } label: {
                        Image(systemName: "xmark")
                            .font(.system(size: 9, weight: .bold))
                            .foregroundStyle(.secondary)
                    }
                    .buttonStyle(.borderless)
                    .accessibilityLabel("Dismiss")
                }
                .font(.callout)
                .padding(.leading, 16)
                .padding(.trailing, 12)
                .padding(.vertical, 9)
                .background(.regularMaterial, in: Capsule())
                .overlay(Capsule().strokeBorder(.separator, lineWidth: 0.5))
                .shadow(color: .black.opacity(0.18), radius: 14, y: 6)
                .padding(.bottom, 18)
                .transition(.slide(from: .bottom))
                .id(t.id)
                .accessibilityElement(children: .contain)
                .accessibilityAddTraits(.isStaticText)
                .accessibilityIdentifier("toast")
            }
        }
        .animation(Motion.animation(.spring(duration: 0.3, bounce: 0.15)), value: center.toast)
        .allowsHitTesting(center.toast != nil)
    }
}
