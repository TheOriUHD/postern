import PencilKit
import PhotosUI
import PosternKit
import SwiftUI
import UIKit

/// "Draw Signature": write your signature on white paper with a finger or Apple Pencil. It is
/// uploaded as a handwritten signature (the Hub trims it and adds a light edge) and handed back
/// as an `<img>` to insert at the caret.
struct DrawSignatureSheet: View {
    let api: APIClient
    let insert: (String) -> Void

    @Environment(\.dismiss) private var dismiss
    @State private var canvas = SignatureCanvas()
    @State private var ink: Ink = .black
    @State private var fingerToo = false
    @State private var empty = true
    @State private var uploading = false
    @State private var error: String?
    @State private var pickingPhoto = false
    @State private var photo: PhotosPickerItem?
    @State private var importing = false

    enum Ink: String, CaseIterable, Identifiable {
        case black, blue
        var id: String { rawValue }
        var color: UIColor {
            switch self {
            case .black: UIColor(red: 0.08, green: 0.08, blue: 0.1, alpha: 1)
            case .blue: UIColor(red: 0.07, green: 0.2, blue: 0.62, alpha: 1)
            }
        }
        var name: LocalizedStringKey {
            switch self {
            case .black: "Black"
            case .blue: "Blue"
            }
        }
    }

    private var isPad: Bool { UIDevice.current.userInterfaceIdiom == .pad }

    var body: some View {
        NavigationStack {
            VStack(spacing: 16) {
                paper
                Picker("Ink", selection: $ink) {
                    ForEach(Ink.allCases) { i in Text(i.name).tag(i) }
                }
                .pickerStyle(.segmented)
                .frame(maxWidth: 320)
                if isPad {
                    Toggle("Draw with finger too", isOn: $fingerToo)
                        .frame(maxWidth: 320)
                }
                if let error {
                    Text(error)
                        .font(.footnote)
                        .foregroundStyle(.red)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
                Menu("Upload an Image Instead") {
                    Button("Photos", systemImage: "photo.on.rectangle") { pickingPhoto = true }
                    Button("Files", systemImage: "folder") { importing = true }
                }
                Text("A photo of your signature on paper works too: the paper is removed.")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
                    .multilineTextAlignment(.center)
                Spacer(minLength: 0)
            }
            .padding(16)
            .frame(maxWidth: 720)
            .frame(maxWidth: .infinity)
            .disabled(uploading)
            .overlay {
                if uploading {
                    ProgressView("Uploading…")
                        .padding(16)
                        .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 14))
                }
            }
            .navigationTitle("Draw Signature")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel", systemImage: "xmark") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("Insert", systemImage: "checkmark") { Task { await insertDrawing() } }
                        .disabled(empty || uploading)
                }
                ToolbarItemGroup(placement: .bottomBar) {
                    Button("Undo", systemImage: "arrow.uturn.backward") { canvas.undo() }
                        .disabled(empty)
                    Spacer()
                    Button("Clear", systemImage: "trash") { canvas.clear() }
                        .disabled(empty)
                }
            }
        }
        .interactiveDismissDisabled(!empty)
        .onChange(of: ink, initial: true) { _, i in canvas.setInk(i.color) }
        .onChange(of: fingerToo, initial: true) { _, on in canvas.setPolicy(isPad && !on ? .pencilOnly : .anyInput) }
        .photosPicker(isPresented: $pickingPhoto, selection: $photo, matching: .images)
        .onChange(of: photo) { _, item in
            guard let item else { return }
            photo = nil
            Task {
                guard let (data, filename) = await SignaturePicture.load(item) else { return }
                await upload(data: data, filename: filename)
            }
        }
        .fileImporter(isPresented: $importing, allowedContentTypes: [.image]) { result in
            guard let url = try? result.get(), let (data, filename) = SignaturePicture.load(url) else { return }
            Task { await upload(data: data, filename: filename) }
        }
    }

    /// White paper in light and dark mode, with a line to sign on.
    private var paper: some View {
        ZStack(alignment: .bottomLeading) {
            Color.white
            VStack(alignment: .leading, spacing: 4) {
                Rectangle().fill(Color(white: 0.82)).frame(height: 1)
                Text(isPad && !fingerToo ? "Sign here with Apple Pencil" : "Sign here")
                    .font(.caption)
                    .foregroundStyle(Color(white: 0.55))
            }
            .padding(.horizontal, 24)
            .padding(.bottom, 18)
            .accessibilityHidden(true)
            SignatureCanvasView(canvas: canvas) {
                empty = $0
                error = nil
            }
        }
        .frame(height: isPad ? 320 : 240)
        .clipShape(RoundedRectangle(cornerRadius: 12))
        .overlay(RoundedRectangle(cornerRadius: 12).strokeBorder(Color(uiColor: .separator)))
        .environment(\.colorScheme, .light)
        .accessibilityElement(children: .contain)
        .accessibilityLabel("Signature drawing area")
    }

    private func insertDrawing() async {
        guard let png = canvas.png() else { return }
        await upload(data: png, filename: "Signature.png")
    }

    private func upload(data: Data, filename: String) async {
        uploading = true
        defer { uploading = false }
        do {
            let tag = try await SignaturePicture.upload(api, data: data, filename: filename, kind: .handwriting)
            insert(tag)
            dismiss()
        } catch {
            self.error = String(localized: "The signature couldn’t be uploaded: \(error.localizedDescription)")
        }
    }
}

/// Holds the PencilKit canvas for the sheet's buttons.
@MainActor
final class SignatureCanvas {
    let view: PKCanvasView = {
        let v = PKCanvasView()
        v.backgroundColor = .clear
        v.isOpaque = false
        // Ink stays dark: PencilKit would invert it on a dark canvas.
        v.overrideUserInterfaceStyle = .light
        v.isScrollEnabled = false
        v.drawingPolicy = .anyInput
        v.tool = PKInkingTool(.pen, color: .black, width: 3)
        return v
    }()

    func setInk(_ color: UIColor) { view.tool = PKInkingTool(.pen, color: color, width: 3) }
    func setPolicy(_ policy: PKCanvasViewDrawingPolicy) { view.drawingPolicy = policy }

    func undo() { view.undoManager?.undo() }

    func clear() {
        view.drawing = PKDrawing()
        view.undoManager?.removeAllActions()
    }

    /// The drawing's bounds as a transparent PNG at 3×, drawn in light mode so the ink is as you saw it.
    func png() -> Data? {
        let drawing = view.drawing
        guard !drawing.strokes.isEmpty else { return nil }
        let bounds = drawing.bounds.insetBy(dx: -6, dy: -6)
        var image: UIImage?
        UITraitCollection(userInterfaceStyle: .light).performAsCurrent {
            image = drawing.image(from: bounds, scale: 3)
        }
        return image?.pngData()
    }
}

private struct SignatureCanvasView: UIViewRepresentable {
    let canvas: SignatureCanvas
    let changed: (_ empty: Bool) -> Void

    final class Coordinator: NSObject, PKCanvasViewDelegate {
        var changed: (Bool) -> Void
        init(changed: @escaping (Bool) -> Void) { self.changed = changed }
        func canvasViewDrawingDidChange(_ view: PKCanvasView) { changed(view.drawing.strokes.isEmpty) }
    }

    func makeCoordinator() -> Coordinator { Coordinator(changed: changed) }

    func makeUIView(context: Context) -> PKCanvasView {
        canvas.view.delegate = context.coordinator
        canvas.view.accessibilityLabel = String(localized: "Signature drawing area")
        return canvas.view
    }

    func updateUIView(_ view: PKCanvasView, context: Context) {
        context.coordinator.changed = changed
    }
}
