import AppKit
import PosternKit
import SwiftUI
import UniformTypeIdentifiers

/// A rich-text editor for signatures (with pictures and a drawn signature) and templates
/// (without pictures), on PosternKit's SignatureEditorController: the HTML is edited as it is
/// sent, so pictures, links and lists survive (bug 20: the old editor turned pictures into "IMG0").
@MainActor
@Observable
final class SignatureEditorModel {
    @ObservationIgnored let controller: SignatureEditorController
    @ObservationIgnored let api: APIClient
    let pictures: Bool
    private(set) var html: String
    /// Changed since the last load.
    private(set) var edited = false
    private(set) var pictureSelected = false
    private(set) var uploading = false
    var error: String?
    var drawing = false
    /// The first drawing goes above the text ("Handwritten": name below).
    @ObservationIgnored var drawingGoesFirst = false
    /// White paper in every appearance (signatures; templates follow the window).
    let paper: Bool

    init(html: String, api: APIClient, placeholder: String, pictures: Bool = true, paper: Bool = false) {
        self.paper = paper
        self.html = html
        self.api = api
        self.pictures = pictures
        controller = SignatureEditorController(html: html, placeholder: placeholder, pictures: pictures,
                                               fontSize: NSFont.systemFontSize, paper: paper, loadPicture: { id in try await api.uploadData(id) })
        controller.onChange = { [weak self] html in
            self?.html = html
            self?.edited = true
        }
        controller.onPictureSelection = { [weak self] on in self?.pictureSelected = on }
        controller.onFiles = { [weak self] files in
            for f in files { self?.upload(f.data, filename: f.filename, kind: .picture) }
        }
    }

    func load(_ html: String) {
        self.html = html
        edited = false
        controller.load(html)
    }

    /// Plain text at the caret (template placeholders).
    func insertText(_ text: String) {
        let escaped = text.replacingOccurrences(of: "&", with: "&amp;").replacingOccurrences(of: "<", with: "&lt;").replacingOccurrences(of: ">", with: "&gt;")
        controller.insertPicture(escaped)
    }

    func addLink() {
        let alert = NSAlert()
        alert.messageText = String(localized: "Add a link")
        alert.informativeText = String(localized: "The selected text links to this address.")
        let field = NSTextField(frame: NSRect(x: 0, y: 0, width: 280, height: 24))
        field.placeholderString = "https://example.com"
        alert.accessoryView = field
        alert.addButton(withTitle: String(localized: "Add Link"))
        alert.addButton(withTitle: String(localized: "Cancel"))
        alert.window.initialFirstResponder = field
        guard alert.runModal() == .alertFirstButtonReturn else { return }
        var s = field.stringValue.trimmingCharacters(in: .whitespaces)
        guard !s.isEmpty else { return }
        if !s.contains(":") { s = s.contains("@") ? "mailto:\(s)" : "https://\(s)" }
        controller.link(s)
    }

    /// "Add Picture…": a logo or photo from this Mac.
    func choosePicture(kind: SignaturePictureKind = .picture) {
        let panel = NSOpenPanel()
        panel.allowedContentTypes = [.image]
        panel.allowsMultipleSelection = kind == .picture
        panel.message = kind == .picture ? String(localized: "Choose a logo or photo for your signature.")
                                         : String(localized: "Choose a scan or photo of your signature. The paper around it is removed.")
        guard panel.runModal() == .OK else { return }
        for url in panel.urls {
            guard let data = try? Data(contentsOf: url) else { continue }
            upload(data, filename: url.lastPathComponent, kind: kind)
        }
    }

    /// Uploads a picture as a signature picture and puts it at the caret.
    func upload(_ data: Data, filename: String, kind: SignaturePictureKind) {
        guard let (bytes, name, type) = Self.uploadable(data, filename: filename) else {
            error = String(localized: "This file isn't a picture.")
            return
        }
        uploading = true
        error = nil
        Task {
            defer { uploading = false }
            do {
                let up = try await api.upload(data: bytes, filename: name, contentType: type, signature: kind)
                let tag = SignatureHTML.pictureTag(up, alt: SignatureHTML.altText(kind: kind, filename: filename))
                if drawingGoesFirst { controller.insertPictureAtStart(tag) } else { controller.insertPicture(tag) }
                drawingGoesFirst = false
            } catch {
                self.error = SettingsErrorText.describe(error, fallback: String(localized: "The picture wasn't added. Try again."))
            }
        }
    }

    /// PNG, JPEG and GIF go as they are; anything else (HEIC, TIFF, WebP…) becomes PNG first.
    static func uploadable(_ data: Data, filename: String) -> (Data, String, String)? {
        let b = [UInt8](data.prefix(4))
        if b.starts(with: [0x89, 0x50, 0x4E, 0x47]) { return (data, filename, "image/png") }
        if b.starts(with: [0xFF, 0xD8]) { return (data, filename, "image/jpeg") }
        if b.starts(with: [0x47, 0x49, 0x46]) { return (data, filename, "image/gif") }
        guard let rep = NSImage(data: data).flatMap({ $0.tiffRepresentation }).flatMap(NSBitmapImageRep.init(data:)),
              let png = rep.representation(using: .png, properties: [:]) else { return nil }
        let stem = (filename as NSString).deletingPathExtension
        return (png, (stem.isEmpty ? "picture" : stem) + ".png", "image/png")
    }
}

/// The editor with its format bar.
struct SignatureEditorView: View {
    var model: SignatureEditorModel
    var minHeight: CGFloat = 120

    var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: 2) {
                tool("bold", "Bold") { model.controller.exec(.bold) }
                tool("italic", "Italic") { model.controller.exec(.italic) }
                tool("underline", "Underline") { model.controller.exec(.underline) }
                Divider().frame(height: 14).padding(.horizontal, 4)
                tool("link", "Add a link") { model.addLink() }
                tool("list.bullet", "Bulleted list") { model.controller.exec(.insertUnorderedList) }
                Spacer()
                if model.pictures {
                    if model.uploading { ProgressView().controlSize(.small).padding(.trailing, 4) }
                    if model.pictureSelected {
                        Button("Remove Picture", systemImage: "trash") { model.controller.removeSelectedPicture() }
                            .buttonStyle(.borderless)
                            .help("Remove the selected picture")
                    }
                    Menu {
                        Button("Add Picture…") { model.choosePicture() }
                        Button("Draw Signature…") { model.drawing = true }
                        Button("Upload a Scan of Your Signature…") { model.choosePicture(kind: .handwriting) }
                    } label: {
                        Label("Add Picture", systemImage: "photo.badge.plus")
                    }
                    .menuStyle(.borderlessButton)
                    .fixedSize()
                    .help("Add a logo, a photo or your handwritten signature")
                    .accessibilityIdentifier("signature.addPicture")
                    .disabled(model.uploading)
                }
            }
            .padding(.horizontal, 6)
            .padding(.vertical, 4)
            Divider()
            WebEditorHost(webView: model.controller.webView)
                .frame(minHeight: minHeight)
        }
        .background(model.paper ? AnyShapeStyle(.background) : AnyShapeStyle(Color(nsColor: .textBackgroundColor)))
        .clipShape(RoundedRectangle(cornerRadius: 6))
        .overlay(RoundedRectangle(cornerRadius: 6).strokeBorder(.separator))
        .sheet(isPresented: Binding(get: { model.drawing }, set: { model.drawing = $0 })) {
            DrawSignatureSheet { data in
                model.upload(data, filename: "signature.png", kind: .handwriting)
            } chooseFile: {
                model.choosePicture(kind: .handwriting)
            }
        }
    }

    private func tool(_ symbol: String, _ help: LocalizedStringKey, _ action: @escaping () -> Void) -> some View {
        Button(action: action) { Image(systemName: symbol).frame(width: 22, height: 18) }
            .buttonStyle(.borderless)
            .help(help)
            .accessibilityLabel(help)
    }
}

private struct WebEditorHost: NSViewRepresentable {
    let webView: NSView
    func makeNSView(context: Context) -> NSView { webView }
    func updateNSView(_ nsView: NSView, context: Context) {}
}

/// A signature as it will look (pictures included), read-only, sized to its content.
struct SignaturePreview: View {
    let html: String
    let api: APIClient
    @State private var holder = PreviewHolder()

    var body: some View {
        WebEditorHost(webView: holder.controller(html: html, api: api).webView)
            .frame(height: max(holder.height, 16))
            .onChange(of: html) { holder.controller(html: html, api: api).load(html) }
    }

    @MainActor
    @Observable
    final class PreviewHolder {
        var height: Double = 18
        @ObservationIgnored private var made: SignatureEditorController?

        func controller(html: String, api: APIClient) -> SignatureEditorController {
            if let made { return made }
            let c = SignatureEditorController(html: html, pictures: false, editable: false, fontSize: NSFont.systemFontSize,
                                              loadPicture: { id in try await api.uploadData(id) })
            c.onHeight = { [weak self] h in self?.height = h }
            made = c
            return c
        }
    }
}

// MARK: - Drawing a signature

/// "Draw Signature": sign with the trackpad, a mouse or a drawing tablet on white paper.
struct DrawSignatureSheet: View {
    let insert: (Data) -> Void
    let chooseFile: () -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var pad = InkPadModel()

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("Draw your signature").font(.headline)
            Text("Sign with the trackpad, a mouse or a drawing tablet. The empty space around it is trimmed.")
                .font(.callout)
                .foregroundStyle(.secondary)
            ZStack(alignment: .bottom) {
                InkPadView(model: pad)
                    .accessibilityLabel(Text("Signature drawing area"))
                Rectangle()
                    .fill(Color(white: 0.78))
                    .frame(height: 1)
                    .padding(.horizontal, 28)
                    .padding(.bottom, 44)
                    .allowsHitTesting(false)
                if pad.isEmpty {
                    Text("Sign here")
                        .foregroundStyle(Color(white: 0.6))
                        .padding(.bottom, 52)
                        .allowsHitTesting(false)
                }
            }
            .frame(width: 520, height: 220)
            .background(RoundedRectangle(cornerRadius: 8).fill(.white))
            .clipShape(RoundedRectangle(cornerRadius: 8))
            .overlay(RoundedRectangle(cornerRadius: 8).strokeBorder(.separator))
            .environment(\.colorScheme, .light)
            HStack {
                Picker("Ink", selection: $pad.ink) {
                    Text("Black").tag(InkPadModel.Ink.black)
                    Text("Blue").tag(InkPadModel.Ink.blue)
                }
                .pickerStyle(.segmented)
                .fixedSize()
                .labelsHidden()
                Button("Undo", systemImage: "arrow.uturn.backward") { pad.undo() }
                    .keyboardShortcut("z", modifiers: .command)
                    .disabled(pad.isEmpty)
                Button("Clear") { pad.clear() }.disabled(pad.isEmpty)
                Spacer()
                Button("Upload an Image Instead…") {
                    dismiss()
                    DispatchQueue.main.async { chooseFile() }
                }
            }
            HStack {
                Spacer()
                Button("Cancel", role: .cancel) { dismiss() }.keyboardShortcut(.cancelAction)
                Button("Insert") {
                    if let png = pad.png() { insert(png) }
                    dismiss()
                }
                .keyboardShortcut(.defaultAction)
                .disabled(pad.isEmpty)
            }
        }
        .padding(20)
    }
}

@MainActor
@Observable
final class InkPadModel {
    enum Ink: Hashable { case black, blue }
    struct Stroke {
        var points: [CGPoint]
        var widths: [CGFloat]
        var ink: Ink
    }

    var ink: Ink = .black
    private(set) var strokes: [Stroke] = []
    /// Bumped on every change so the view redraws.
    private(set) var revision = 0
    var isEmpty: Bool { strokes.isEmpty }
    var size = CGSize(width: 520, height: 220)

    func begin(_ p: CGPoint, pressure: CGFloat) {
        strokes.append(Stroke(points: [p], widths: [Self.width(pressure)], ink: ink))
        revision += 1
    }

    func move(_ p: CGPoint, pressure: CGFloat) {
        guard var s = strokes.popLast() else { return }
        if let last = s.points.last, hypot(last.x - p.x, last.y - p.y) < 0.8 {
            strokes.append(s)
            return
        }
        s.points.append(p)
        s.widths.append(Self.width(pressure))
        strokes.append(s)
        revision += 1
    }

    func undo() {
        _ = strokes.popLast()
        revision += 1
    }

    func clear() {
        strokes = []
        revision += 1
    }

    /// Mouse and trackpad have no pressure (0 or 1): a steady pen. Tablets vary the line.
    static func width(_ pressure: CGFloat) -> CGFloat {
        guard pressure > 0, pressure < 1 else { return 2.4 }
        return 1.2 + 2.6 * pressure
    }

    static func color(_ ink: Ink) -> NSColor {
        switch ink {
        case .black: NSColor(srgbRed: 0.07, green: 0.07, blue: 0.1, alpha: 1)
        case .blue: NSColor(srgbRed: 0.08, green: 0.2, blue: 0.62, alpha: 1)
        }
    }

    /// Draws the strokes (smoothed with quadratic curves through the midpoints).
    func draw(in ctx: CGContext) {
        ctx.setLineCap(.round)
        ctx.setLineJoin(.round)
        for s in strokes {
            ctx.setStrokeColor(Self.color(s.ink).cgColor)
            ctx.setFillColor(Self.color(s.ink).cgColor)
            if s.points.count == 1 {
                let p = s.points[0], r = s.widths[0] / 2
                ctx.fillEllipse(in: CGRect(x: p.x - r, y: p.y - r, width: 2 * r, height: 2 * r))
                continue
            }
            var prevMid = s.points[0]
            for i in 1..<s.points.count {
                let a = s.points[i - 1], b = s.points[i]
                let mid = CGPoint(x: (a.x + b.x) / 2, y: (a.y + b.y) / 2)
                ctx.beginPath()
                ctx.move(to: prevMid)
                ctx.addQuadCurve(to: mid, control: a)
                ctx.setLineWidth((s.widths[i - 1] + s.widths[i]) / 2)
                ctx.strokePath()
                prevMid = mid
            }
            ctx.beginPath()
            ctx.move(to: prevMid)
            ctx.addLine(to: s.points[s.points.count - 1])
            ctx.strokePath()
        }
    }

    /// The drawing as a PNG with a transparent background at 2× (the Hub trims it).
    func png(scale: CGFloat = 2) -> Data? {
        guard !strokes.isEmpty else { return nil }
        let w = Int(size.width * scale), h = Int(size.height * scale)
        guard let rep = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: w, pixelsHigh: h, bitsPerSample: 8, samplesPerPixel: 4,
                                         hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0),
              let gc = NSGraphicsContext(bitmapImageRep: rep) else { return nil }
        let ctx = gc.cgContext
        ctx.clear(CGRect(x: 0, y: 0, width: w, height: h))
        ctx.scaleBy(x: scale, y: scale)
        draw(in: ctx)
        gc.flushGraphics()
        return rep.representation(using: .png, properties: [:])
    }
}

/// The drawing surface: follows the pointer (trackpad, mouse, tablet with pressure).
private struct InkPadView: NSViewRepresentable {
    let model: InkPadModel

    func makeNSView(context: Context) -> InkView {
        let v = InkView()
        v.model = model
        return v
    }

    func updateNSView(_ v: InkView, context: Context) {
        _ = model.revision
        v.needsDisplay = true
    }

    final class InkView: NSView {
        var model: InkPadModel?
        override var isFlipped: Bool { false }
        override var acceptsFirstResponder: Bool { true }
        override func acceptsFirstMouse(for event: NSEvent?) -> Bool { true }

        override func draw(_ dirtyRect: NSRect) {
            guard let ctx = NSGraphicsContext.current?.cgContext else { return }
            MainActor.assumeIsolated { model?.draw(in: ctx) }
        }

        override func setFrameSize(_ newSize: NSSize) {
            super.setFrameSize(newSize)
            MainActor.assumeIsolated { model?.size = newSize }
        }

        override func mouseDown(with e: NSEvent) {
            let p = convert(e.locationInWindow, from: nil)
            MainActor.assumeIsolated { model?.begin(p, pressure: CGFloat(e.pressure)) }
            needsDisplay = true
        }

        override func mouseDragged(with e: NSEvent) {
            let p = convert(e.locationInWindow, from: nil)
            MainActor.assumeIsolated { model?.move(p, pressure: CGFloat(e.pressure)) }
            needsDisplay = true
        }

        override func tabletPoint(with e: NSEvent) {
            mouseDragged(with: e)
        }
    }
}
