import AppKit
import PosternKit
import SwiftUI

/// Brand logos (BIMI) fetched once per URL for this run of the app. The Hub serves SVG;
/// NSImage reads it directly. A logo that fails to load is remembered as missing.
@MainActor
final class BrandLogoCache {
    static let shared = BrandLogoCache()
    private var images: [String: NSImage] = [:]
    private var missing: Set<String> = []
    private var loading: [String: Task<NSImage?, Never>] = [:]

    func cached(_ logo: String) -> NSImage? { images[logo] }

    func image(_ logo: String, api: APIClient) async -> NSImage? {
        if let i = images[logo] { return i }
        if missing.contains(logo) { return nil }
        if let t = loading[logo] { return await t.value }
        let task = Task<NSImage?, Never> {
            guard let data = try? await api.brandLogo(logo), let img = NSImage(data: data), img.isValid else { return nil }
            return img
        }
        loading[logo] = task
        let img = await task.value
        loading[logo] = nil
        if let img { images[logo] = img } else { missing.insert(logo) }
        return img
    }
}

/// The sender picture: the brand's logo when the message carries a verified BIMI logo
/// (with a check mark when a Verified Mark Certificate backs it), else the initials.
struct SenderAvatar: View {
    let message: Message
    let api: APIClient
    var size: CGFloat = 36
    @State private var logo: NSImage?

    var body: some View {
        Group {
            if let brand = message.brand, let logo {
                Image(nsImage: logo)
                    .resizable()
                    .interpolation(.high)
                    .aspectRatio(contentMode: .fill)
                    .frame(width: size, height: size)
                    .clipShape(Circle())
                    .overlay(Circle().strokeBorder(Color.primary.opacity(0.08)))
                    .overlay(alignment: .bottomTrailing) {
                        if brand.verified {
                            Image(systemName: "checkmark.seal.fill")
                                .symbolRenderingMode(.palette)
                                .foregroundStyle(.white, Color.accentColor)
                                .font(.system(size: size * 0.38))
                                .offset(x: 3, y: 3)
                        }
                    }
                    .help(brand.verified ? verifiedText : "")
                    .accessibilityElement()
                    .accessibilityLabel(brand.verified ? verifiedText : message.from.displayName)
            } else {
                AvatarView(address: message.from, size: size)
            }
        }
        .task(id: message.brand?.logo) {
            guard let l = message.brand?.logo else { logo = nil; return }
            logo = BrandLogoCache.shared.cached(l)
            if logo == nil { logo = await BrandLogoCache.shared.image(l, api: api) }
        }
    }

    private var domain: String {
        SenderDomain.registrable(of: message.from.email) ?? message.from.email
    }

    private var verifiedText: String { String(localized: "Verified sender: \(domain)") }
}
