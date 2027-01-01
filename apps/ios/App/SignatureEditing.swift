import PhotosUI
import PosternKit
import SwiftUI
import UIKit
import UniformTypeIdentifiers
import WebKit

/// Signature pictures: made into something the Hub takes (PNG, JPEG or GIF) and uploaded.
enum SignaturePicture {
    /// The file as the Hub takes it: PNG, JPEG and GIF as they are, anything else (HEIC, WebP,
    /// TIFF…) drawn again as PNG when it has transparency, otherwise as JPEG. nil when it isn't a picture.
    static func prepared(_ data: Data, filename: String) -> (data: Data, filename: String, contentType: String)? {
        let b = [UInt8](data.prefix(4))
        let stem = (filename as NSString).deletingPathExtension.isEmpty ? "Picture" : (filename as NSString).deletingPathExtension
        if b.starts(with: [0x89, 0x50, 0x4E, 0x47]) { return (data, stem + ".png", "image/png") }
        if b.starts(with: [0xFF, 0xD8]) { return (data, stem + ".jpg", "image/jpeg") }
        if b.starts(with: [0x47, 0x49, 0x46]) { return (data, stem + ".gif", "image/gif") }
        guard let image = UIImage(data: data) else { return nil }
        if hasAlpha(image), let png = image.pngData() { return (png, stem + ".png", "image/png") }
        guard let jpeg = image.jpegData(compressionQuality: 0.9) else { return nil }
        return (jpeg, stem + ".jpg", "image/jpeg")
    }

    private static func hasAlpha(_ image: UIImage) -> Bool {
        switch image.cgImage?.alphaInfo {
        case .first?, .last?, .premultipliedFirst?, .premultipliedLast?, .alphaOnly?: true
        default: false
        }
    }

    /// Uploads a picture for a signature and gives back the `<img>` to insert.
    static func upload(_ api: APIClient, data: Data, filename: String, kind: SignaturePictureKind) async throws -> String {
        guard let file = prepared(data, filename: filename) else { throw PictureError.notAPicture }
        let upload = try await api.upload(data: file.data, filename: file.filename, contentType: file.contentType, signature: kind)
        return SignatureHTML.pictureTag(upload, alt: SignatureHTML.altText(kind: kind, filename: filename))
    }

    /// The bytes of a picture chosen in Photos.
    static func load(_ item: PhotosPickerItem) async -> (Data, String)? {
        guard let data = try? await item.loadTransferable(type: Data.self) else { return nil }
        let ext = item.supportedContentTypes.first?.preferredFilenameExtension ?? "jpg"
        return (data, "Picture.\(ext)")
    }

    /// The bytes of a picture chosen in Files.
    static func load(_ url: URL) -> (Data, String)? {
        let access = url.startAccessingSecurityScopedResource()
        defer { if access { url.stopAccessingSecurityScopedResource() } }
        guard let data = try? Data(contentsOf: url) else { return nil }
        return (data, url.lastPathComponent)
    }

    enum PictureError: LocalizedError {
        case notAPicture
        var errorDescription: String? { String(localized: "That file isn’t a picture Postern can use. Choose a PNG, JPEG or HEIC picture.") }
    }
}

/// The web view of a SignatureEditorController.
struct SignatureWebView: UIViewRepresentable {
    let controller: SignatureEditorController

    func makeUIView(context: Context) -> WKWebView { controller.webView }
    func updateUIView(_ view: WKWebView, context: Context) {}
}

/// A signature shown read-only (in the composer), with its pictures; sizes itself to the content.
struct SignaturePreview: View {
    let html: String
    let api: APIClient
    @State private var controller: SignatureEditorController?
    @State private var height: Double = 22

    var body: some View {
        Group {
            if let controller {
                SignatureWebView(controller: controller)
            } else {
                Color.clear
            }
        }
        .frame(height: max(height, 22))
        .accessibilityElement()
        .accessibilityLabel(SignatureHTML.plainText(html))
        .onAppear {
            guard controller == nil else { return }
            let api = api
            let c = SignatureEditorController(html: html, editable: false, fontSize: Double(UIFont.preferredFont(forTextStyle: .body).pointSize),
                                              loadPicture: { id in try await api.uploadData(id) })
            c.webView.isUserInteractionEnabled = false
            c.webView.scrollView.isScrollEnabled = false
            c.onHeight = { h in height = h }
            controller = c
        }
        .onChange(of: html) { _, next in controller?.load(next) }
    }
}

/// Edits one signature: the web-view editor with a format bar (bold, italic, underline, list,
/// link) and pictures (Photos, Files, a drawn signature). Used in Settings and, for one message,
/// in the composer.
struct SignatureEditorScreen: View {
    /// The signature's name; nil hides the field (the composer's "for this message").
    var name: Binding<String>?
    @Binding var html: String
    let api: APIClient
    /// White paper in every appearance (settings): black ink shows in dark mode.
    var paper = false
    /// Open "Draw Signature" at once; the drawing goes above the text.
    var drawFirst = false

    @State private var drawingGoesFirst = false
    @State private var controller: SignatureEditorController?
    @State private var pictureSelected = false
    @State private var uploading = 0
    @State private var error: String?
    @State private var askingLink = false
    @State private var linkText = ""
    @State private var pickingPhoto = false
    @State private var photo: PhotosPickerItem?
    @State private var importing = false
    @State private var drawing = false

    var body: some View {
        VStack(spacing: 0) {
            if let name {
                TextField("Name", text: name, prompt: Text("Signature name"))
                    .font(.headline)
                    .padding(.horizontal, 16)
                    .padding(.vertical, 12)
                Divider()
            }
            if let error {
                HStack(alignment: .firstTextBaseline) {
                    Image(systemName: "exclamationmark.triangle.fill")
                    Text(error).frame(maxWidth: .infinity, alignment: .leading)
                    Button("Dismiss", systemImage: "xmark") { self.error = nil }
                        .labelStyle(.iconOnly)
                }
                .font(.footnote)
                .foregroundStyle(.red)
                .padding(.horizontal, 16)
                .padding(.vertical, 8)
                Divider()
            }
            if let controller {
                if paper {
                    // A sheet of paper with its own edge, not a white band across the screen.
                    SignatureWebView(controller: controller)
                        .background(.white)
                        .clipShape(RoundedRectangle(cornerRadius: 12))
                        .overlay(RoundedRectangle(cornerRadius: 12).strokeBorder(Color(uiColor: .separator)))
                        .padding(.horizontal, 16)
                        .padding(.vertical, 8)
                } else {
                    SignatureWebView(controller: controller)
                        .padding(.horizontal, 6)
                }
            } else {
                Spacer()
            }
        }
        .overlay {
            if uploading > 0 {
                ProgressView("Uploading picture…")
                    .padding(16)
                    .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 14))
            }
        }
        .toolbar { formatBar }
        .onAppear(perform: makeController)
        .alert("Add Link", isPresented: $askingLink) {
            TextField("Web or email address", text: $linkText)
                .keyboardType(.URL)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
            Button("Add") { addLink() }
            Button("Cancel", role: .cancel) {}
        }
        .photosPicker(isPresented: $pickingPhoto, selection: $photo, matching: .images)
        .onChange(of: photo) { _, item in
            guard let item else { return }
            photo = nil
            Task {
                guard let (data, filename) = await SignaturePicture.load(item) else { return }
                await insert(data: data, filename: filename, kind: .picture)
            }
        }
        .fileImporter(isPresented: $importing, allowedContentTypes: [.image]) { result in
            guard let url = try? result.get(), let (data, filename) = SignaturePicture.load(url) else { return }
            Task { await insert(data: data, filename: filename, kind: .picture) }
        }
        .sheet(isPresented: $drawing) {
            DrawSignatureSheet(api: api) { tag in
                if drawingGoesFirst { controller?.insertPictureAtStart(tag) } else { controller?.insertPicture(tag) }
                drawingGoesFirst = false
            }
        }
    }

    @ToolbarContentBuilder
    private var formatBar: some ToolbarContent {
        ToolbarItemGroup(placement: .bottomBar) {
            Button("Bold", systemImage: "bold") { controller?.exec(.bold) }
            Button("Italic", systemImage: "italic") { controller?.exec(.italic) }
            Button("Underline", systemImage: "underline") { controller?.exec(.underline) }
            Button("Bulleted List", systemImage: "list.bullet") { controller?.exec(.insertUnorderedList) }
            Button("Add Link", systemImage: "link") {
                linkText = ""
                askingLink = true
            }
            Spacer()
            if pictureSelected {
                Button("Remove Picture", systemImage: "photo.badge.minus", role: .destructive) { controller?.removeSelectedPicture() }
            }
            Menu("Add Picture", systemImage: "photo.badge.plus") {
                Button("Draw Signature", systemImage: "signature") { drawing = true }
                Button("Photos", systemImage: "photo.on.rectangle") { pickingPhoto = true }
                Button("Files", systemImage: "folder") { importing = true }
            }
            .disabled(uploading > 0)
        }
    }

    private func makeController() {
        guard controller == nil else { return }
        let api = api
        let c = SignatureEditorController(html: html, placeholder: String(localized: "Write your signature"),
                                          fontSize: Double(UIFont.preferredFont(forTextStyle: .body).pointSize), paper: paper,
                                          loadPicture: { id in try await api.uploadData(id) })
        c.onChange = { next in html = next }
        c.onPictureSelection = { pictureSelected = $0 }
        c.onFiles = { files in
            Task {
                for f in files { await insert(data: f.data, filename: f.filename, kind: .picture) }
            }
        }
        controller = c
        if drawFirst {
            drawingGoesFirst = true
            // Once the screen is up.
            Task {
                try? await Task.sleep(for: .milliseconds(600))
                drawing = true
            }
        }
    }

    private func addLink() {
        var s = linkText.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !s.isEmpty else { return }
        if s.contains("@") && !s.contains("://") && !s.lowercased().hasPrefix("mailto:") {
            s = "mailto:" + s
        } else if !s.contains(":") {
            s = "https://" + s
        }
        controller?.link(s)
    }

    private func insert(data: Data, filename: String, kind: SignaturePictureKind) async {
        uploading += 1
        defer { uploading -= 1 }
        do {
            let tag = try await SignaturePicture.upload(api, data: data, filename: filename, kind: kind)
            controller?.insertPicture(tag)
            error = nil
        } catch {
            self.error = String(localized: "The picture couldn’t be added: \(error.localizedDescription)")
        }
    }
}
