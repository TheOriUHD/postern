import AVFoundation
import CoreImage.CIFilterBuiltins
import PosternKit
import SwiftUI
import UIKit
import VisionKit

/// The ways in besides the Hub's sign-in page: a QR code or a typed code from a device that is
/// already signed in.
struct ConnectSheet: View {
    enum Start: Hashable, Identifiable {
        case scan
        case type
        case link(PairingLink)

        var id: Self { self }
    }

    let start: Start
    @State private var link: PairingLink?
    /// Typed by hand or scanned here: the user is looking at their other device, so the code is
    /// used at once and that device asks right away. A link opened from elsewhere asks first.
    @State private var typed = false
    @State private var mode: Start = .scan
    @State private var attempt = UUID()
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            Group {
                if let link {
                    PairingView(link: link, confirmed: typed, again: {
                        self.link = nil
                        mode = .scan
                    })
                    .id(attempt)
                } else if mode == .type {
                    CodeEntry(scan: { mode = .scan }) { found in
                        typed = true
                        attempt = UUID()
                        link = found
                    }
                } else {
                    ScanView(type: { mode = .type }) { found in
                        typed = true
                        attempt = UUID()
                        link = found
                    }
                }
            }
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Close", systemImage: "xmark") { dismiss() }
                }
            }
        }
        .onAppear {
            if case .link(let l) = start { link = l } else { mode = start }
        }
    }
}

private struct ScanView: View {
    let type: () -> Void
    let found: (PairingLink) -> Void
    @State private var camera = AVCaptureDevice.authorizationStatus(for: .video)
    @State private var wrongCode = false
    @Environment(\.openURL) private var openURL

    var body: some View {
        VStack(spacing: 16) {
            Text("On a device that is signed in, or on your Hub’s web page, open Settings, Devices, Connect a Device, then point the camera at the code.")
                .multilineTextAlignment(.center)
                .foregroundStyle(.secondary)
            Group {
                if !DataScannerViewController.isSupported {
                    ContentUnavailableView("No camera to scan with", systemImage: "qrcode.viewfinder", description: Text("Type the code instead."))
                } else if camera == .authorized {
                    Scanner { text in
                        if let url = URL(string: text), let link = PairingLink(url) {
                            found(link)
                        } else {
                            wrongCode = true
                        }
                    }
                    .clipShape(RoundedRectangle(cornerRadius: 20))
                } else if camera == .notDetermined {
                    ProgressView()
                } else {
                    ContentUnavailableView {
                        Label("Camera is off", systemImage: "camera")
                    } description: {
                        Text("Allow the camera for Postern in Settings to scan the code.")
                    } actions: {
                        Button("Open Settings") {
                            if let url = URL(string: UIApplication.openSettingsURLString) { openURL(url) }
                        }
                    }
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            if wrongCode { Text("That isn’t a Postern code.").foregroundStyle(.orange) }
            Button("Enter the Code Instead", action: type)
        }
        .padding(24)
        .navigationTitle("Scan QR Code")
        .task {
            guard camera == .notDetermined, DataScannerViewController.isSupported else { return }
            _ = await AVCaptureDevice.requestAccess(for: .video)
            camera = AVCaptureDevice.authorizationStatus(for: .video)
        }
    }

    private struct Scanner: UIViewControllerRepresentable {
        let read: (String) -> Void

        final class Coordinator: NSObject, DataScannerViewControllerDelegate {
            var read: (String) -> Void
            init(read: @escaping (String) -> Void) { self.read = read }

            func dataScanner(_ scanner: DataScannerViewController, didAdd added: [RecognizedItem], allItems: [RecognizedItem]) {
                for case .barcode(let code) in added {
                    if let text = code.payloadStringValue { read(text) }
                }
            }
        }

        func makeCoordinator() -> Coordinator { Coordinator(read: read) }

        func makeUIViewController(context: Context) -> DataScannerViewController {
            let scanner = DataScannerViewController(recognizedDataTypes: [.barcode(symbologies: [.qr])], isHighlightingEnabled: true)
            scanner.delegate = context.coordinator
            try? scanner.startScanning()
            return scanner
        }

        func updateUIViewController(_ scanner: DataScannerViewController, context: Context) {
            context.coordinator.read = read
        }

        static func dismantleUIViewController(_ scanner: DataScannerViewController, coordinator: Coordinator) {
            scanner.stopScanning()
        }
    }
}

private struct CodeEntry: View {
    let scan: () -> Void
    let done: (PairingLink) -> Void
    @AppStorage("lastHubAddress") private var address = ""
    @State private var code = ""
    @State private var problem: String?

    var body: some View {
        Form {
            Section {
                TextField("mail.example.com", text: $address)
                    .textContentType(.URL)
                    .keyboardType(.URL)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
            } header: {
                Text("Hub address")
            }
            Section {
                TextField("K7QF-2M9X", text: $code)
                    .textInputAutocapitalization(.characters)
                    .autocorrectionDisabled()
                    .font(.body.monospaced())
                    .onSubmit(go)
            } header: {
                Text("Code")
            } footer: {
                Text(problem ?? String(localized: "The code is shown under Settings, Devices, Connect a Device."))
            }
            Section {
                Button("Continue", action: go)
                    .disabled(address.trimmingCharacters(in: .whitespaces).isEmpty || code.trimmingCharacters(in: .whitespaces).count < 6)
                Button("Scan the QR Code Instead", action: scan)
            }
        }
        .navigationTitle("Enter a Code")
    }

    private func go() {
        guard let hub = PairingLink.hub(address) else {
            problem = String(localized: "That isn’t a Hub address. Over the internet it has to use HTTPS.")
            return
        }
        done(PairingLink(hub: hub, code: code.trimmingCharacters(in: .whitespaces).uppercased()))
    }
}

private struct PairingView: View {
    let link: PairingLink
    @State var confirmed: Bool
    let again: () -> Void

    private enum Phase: Equatable { case claiming, waiting, approved, failed(String) }
    @State private var phase = Phase.claiming
    @Environment(AppSession.self) private var session

    private var host: String { link.hub.host() ?? link.hub.absoluteString }

    var body: some View {
        VStack(spacing: 16) {
            Image(systemName: failed ? "exclamationmark.triangle" : "server.rack")
                .font(.system(size: 40))
                .foregroundStyle(failed ? AnyShapeStyle(.orange) : AnyShapeStyle(.tint))
            if !confirmed {
                Text("Connect to this Hub?").font(.title2.bold())
                Text(host).font(.title3.weight(.semibold)).textSelection(.enabled)
                Text("\(EngineHost.thisDevice.capitalizedFirst) will sign in to the Hub at this address and show its mail. Continue only if it is your Hub, the one whose code you just opened.")
                    .foregroundStyle(.secondary)
                if link.hub.scheme == "http" {
                    Text("Not encrypted (HTTP). Fine only on your own network.").font(.footnote.weight(.semibold)).foregroundStyle(.orange)
                }
                Button("Continue") { confirmed = true }.buttonStyle(.borderedProminent).controlSize(.large)
            } else {
                switch phase {
                case .claiming:
                    ProgressView()
                    Text("Contacting \(host)…").foregroundStyle(.secondary)
                case .waiting:
                    Text("Approve on your other device").font(.title2.bold())
                    Text("It asks whether to let \(DeviceName.current) in. Approve if it shows this code:").foregroundStyle(.secondary)
                    Text(link.code)
                        .font(.system(.title, design: .monospaced).weight(.semibold))
                        .textSelection(.enabled)
                        .padding(.vertical, 4)
                    Text(host).font(.footnote).foregroundStyle(.secondary)
                    ProgressView()
                case .approved:
                    ProgressView()
                    Text("Setting up your mail…").foregroundStyle(.secondary)
                case .failed(let message):
                    Text("Not connected").font(.title2.bold())
                    Text(message).foregroundStyle(.secondary)
                    Button("Try Another Code", action: again).buttonStyle(.borderedProminent).controlSize(.large)
                }
            }
        }
        .multilineTextAlignment(.center)
        .frame(maxWidth: 420, maxHeight: .infinity)
        .padding(24)
        .task(id: confirmed) { if confirmed { await pair() } }
    }

    private var failed: Bool { if case .failed = phase { true } else { false } }

    private func pair() async {
        let api = APIClient(baseURL: link.hub, token: nil, edgeHeaders: link.edgeHeaders ?? [:])
        do {
            // The approving device seals the account key to this key (zero-access).
            let key = session.deviceKeyForSignIn()
            let claim = try await api.claimPairing(code: link.code, deviceName: DeviceName.current, publicKey: key?.publicKeyBase64)
            phase = .waiting
            let deadline = claim.expiresAt ?? Date().addingTimeInterval(300)
            while !Task.isCancelled {
                try await Task.sleep(for: .seconds(2))
                guard Date() < deadline else { break }
                let status: PairingStatus
                do {
                    status = try await api.pairingStatus(claim)
                } catch APIError.transport {
                    continue // the network blinked: keep asking until the code runs out
                }
                switch status.status {
                case "approved":
                    guard let auth = status.auth else { continue }
                    phase = .approved
                    try await session.signedIn(hub: link.hub, auth: auth, edgeHeaders: auth.edgeHeaders ?? link.edgeHeaders, hubName: nil,
                                               sealedAccountKey: status.sealedAccountKey)
                    return
                case "denied":
                    phase = .failed(String(localized: "The request was declined on your other device."))
                    return
                case "expired":
                    phase = .failed(String(localized: "The request ran out of time before it was approved."))
                    return
                default:
                    continue
                }
            }
            if !Task.isCancelled { phase = .failed(String(localized: "The request ran out of time before it was approved.")) }
        } catch is CancellationError {
        } catch let e as APIError where e.status == 404 || e.status == 410 {
            phase = .failed(String(localized: "This code has expired or was already used. Make a new one on your other device."))
        } catch APIError.gateway {
            phase = .failed(String(localized: "Your Hub has an extra access check in front of it. Scan the QR code from the Hub’s web page: it lets \(EngineHost.thisDevice) through."))
        } catch APIError.transport {
            phase = .failed(String(localized: "Can’t reach \(host). Is \(EngineHost.thisDevice) on a network that can reach your Hub?"))
        } catch {
            phase = .failed(error.localizedDescription)
        }
    }
}

extension String {
    var capitalizedFirst: String { prefix(1).uppercased() + dropFirst() }
}

/// "Connect a Device" on a signed-in iPhone or iPad: a one-time code for the other device.
struct ShowCodeSheet: View {
    let store: MailStore
    @State private var code: DevicesPairingCode?
    @State private var problem: String?
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(spacing: 16) {
                    if let code {
                        Text("Scan this with Postern on the new device.").foregroundStyle(.secondary)
                        if let image = Self.qr(code.qr) {
                            Image(uiImage: image)
                                .interpolation(.none)
                                .resizable()
                                .scaledToFit()
                                .frame(maxWidth: 260)
                                .padding(16)
                                .background(.white, in: RoundedRectangle(cornerRadius: 20))
                                .accessibilityLabel("QR code")
                        }
                        Text("Or type the code").font(.footnote).foregroundStyle(.secondary)
                        Text(code.code).font(.title.monospaced().bold()).textSelection(.enabled)
                        Text("Works once, until \(code.expiresAt.formatted(date: .omitted, time: .shortened)). You approve the new device here.")
                            .font(.footnote).foregroundStyle(.secondary)
                    } else if let problem {
                        ContentUnavailableView("No code could be made", systemImage: "exclamationmark.triangle", description: Text(problem))
                    } else {
                        ProgressView()
                    }
                    Button("New Code") { Task { await make() } }
                }
                .multilineTextAlignment(.center)
                .frame(maxWidth: .infinity)
                .padding(24)
            }
            .navigationTitle("Connect a Device")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("Done", systemImage: "checkmark") { dismiss() }
                }
            }
        }
        .task { await make() }
    }

    private func make() async {
        code = nil
        problem = nil
        do { code = try await store.api.createPairingCode() } catch { problem = error.localizedDescription }
    }

    private static func qr(_ text: String) -> UIImage? {
        let filter = CIFilter.qrCodeGenerator()
        filter.message = Data(text.utf8)
        guard let out = filter.outputImage, let cg = CIContext().createCGImage(out, from: out.extent) else { return nil }
        return UIImage(cgImage: cg)
    }
}
