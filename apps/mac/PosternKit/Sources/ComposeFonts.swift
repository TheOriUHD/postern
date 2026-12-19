import Foundation
#if os(macOS)
import AppKit
public typealias PlatformFont = NSFont
public typealias PlatformColor = NSColor
public typealias PlatformImage = NSImage
#else
import UIKit
public typealias PlatformFont = UIFont
public typealias PlatformColor = UIColor
public typealias PlatformImage = UIImage
#endif

/// The font and size menus of every composer (docs/dev/COMPOSE-HTML.md §4): the key an identity
/// stores, the menu name, and the CSS stack written into the HTML.
public enum ComposeFonts {
    public struct Family: Identifiable, Sendable, Hashable {
        /// What an identity stores (`Identity.composeFont`).
        public let key: String
        /// The `font-family` value written, exactly.
        public let stack: String
        let englishName: String

        public var id: String { key }

        /// Menu name in the app's language.
        public var name: String {
            switch key {
            case "sans": String(localized: "Sans Serif")
            case "serif": String(localized: "Serif")
            case "mono": String(localized: "Fixed Width")
            default: englishName
            }
        }

        /// The stack's first family, unquoted ("Times New Roman").
        public var firstFamily: String { ComposeFonts.families(in: stack).first ?? englishName }
    }

    /// In menu order.
    public static let families: [Family] = [
        Family(key: "sans", stack: "Arial, Helvetica, sans-serif", englishName: "Sans Serif"),
        Family(key: "serif", stack: "Georgia, 'Times New Roman', serif", englishName: "Serif"),
        Family(key: "mono", stack: "'Courier New', Courier, monospace", englishName: "Fixed Width"),
        Family(key: "arial", stack: "Arial, sans-serif", englishName: "Arial"),
        Family(key: "calibri", stack: "Calibri, Carlito, sans-serif", englishName: "Calibri"),
        Family(key: "georgia", stack: "Georgia, serif", englishName: "Georgia"),
        Family(key: "helvetica", stack: "Helvetica, Arial, sans-serif", englishName: "Helvetica"),
        Family(key: "times", stack: "'Times New Roman', Times, serif", englishName: "Times New Roman"),
        Family(key: "trebuchet", stack: "'Trebuchet MS', sans-serif", englishName: "Trebuchet MS"),
        Family(key: "verdana", stack: "Verdana, Geneva, sans-serif", englishName: "Verdana"),
    ]

    public static func family(key: String?) -> Family? {
        guard let key, !key.isEmpty else { return nil }
        return families.first { $0.key == key }
    }

    /// The menu entry whose stack this is (written by an editor), nil for other values.
    public static func family(stack: String?) -> Family? {
        guard let stack else { return nil }
        let n = normalized(stack)
        return families.first { normalized($0.stack) == n }
    }

    /// A first family shared by two stacks (Arial, Georgia) means the named font, not the generic.
    static let byFirstFamily: [String: String] = [
        "arial": "arial", "georgia": "georgia", "courier new": "mono", "calibri": "calibri", "helvetica": "helvetica",
        "times new roman": "times", "trebuchet ms": "trebuchet", "verdana": "verdana",
    ]

    /// The `font-family` value to keep for a CSS value read from HTML: a menu stack when the value
    /// is one, or its first family is one's (§4); otherwise the value as written (double quotes
    /// become single ones, so it fits in the attribute). nil for values that can't be written safely.
    public static func canonicalStack(_ css: String) -> String? {
        let value = css.trimmingCharacters(in: .whitespacesAndNewlines).replacingOccurrences(of: "\"", with: "'")
        guard !value.isEmpty, value.count < 200, value.allSatisfy({ $0.isLetter || $0.isNumber || " ,'-_.".contains($0) }) else { return nil }
        if let f = family(stack: value) { return f.stack }
        if let first = families(in: value).first?.lowercased(), let key = byFirstFamily[first], let f = family(key: key) { return f.stack }
        return value
    }

    /// The stack for a font installed on this device (text pasted from another app), nil for the
    /// system font and fonts not in the menu.
    public static func stack(forFamilyName name: String) -> String? {
        byFirstFamily[name.lowercased()].flatMap { family(key: $0)?.stack }
    }

    /// The families of a CSS stack, unquoted.
    public static func families(in stack: String) -> [String] {
        stack.split(separator: ",").map { $0.trimmingCharacters(in: .whitespaces).trimmingCharacters(in: CharacterSet(charactersIn: "'\"")) }.filter { !$0.isEmpty }
    }

    static func normalized(_ stack: String) -> String {
        families(in: stack).map { $0.lowercased() }.joined(separator: ",")
    }

    // MARK: Sizes

    public struct Size: Identifiable, Sendable, Hashable {
        /// px written; nil = Normal (no font-size).
        public let px: Int?
        public var id: Int { px ?? 0 }

        public var name: String {
            switch px {
            case nil: String(localized: "Normal")
            case 12: String(localized: "Small")
            case 18: String(localized: "Large")
            case 24: String(localized: "Huge")
            default: "\(px ?? 0) px"
            }
        }
    }

    /// In menu order. Other px sizes read from HTML are kept and show as "Other".
    public static let sizes: [Size] = [Size(px: 12), Size(px: nil), Size(px: 18), Size(px: 24)]

    // MARK: On screen

    /// The platform's normal text size in the composer, in points: what "Normal" looks like.
    #if os(macOS)
    nonisolated(unsafe) public static var normalPointSize: CGFloat = 14
    #else
    nonisolated(unsafe) public static var normalPointSize: CGFloat = 17
    #endif

    /// The px a mail size is written with, on this screen. Normal is 14px.
    public static func points(px: Int) -> CGFloat {
        (CGFloat(px) * normalPointSize / 14).rounded()
    }

    private final class FamilyCache: @unchecked Sendable {
        let lock = NSLock()
        var installed: Set<String>?
        var resolved: [String: String?] = [:]
    }
    private static let cache = FamilyCache()

    /// The installed font family that shows a stack: its first installed family, generic names
    /// mapped to the platform's; nil when none is installed (show the default font).
    public static func platformFamily(forStack stack: String) -> String? {
        cache.lock.lock()
        defer { cache.lock.unlock() }
        if let hit = cache.resolved[stack] { return hit }
        if cache.installed == nil {
            #if os(macOS)
            cache.installed = Set(NSFontManager.shared.availableFontFamilies.map { $0.lowercased() })
            #else
            cache.installed = Set(UIFont.familyNames.map { $0.lowercased() })
            #endif
        }
        let installed = cache.installed ?? []
        var found: String?
        #if os(macOS)
        let names = NSFontManager.shared.availableFontFamilies
        #else
        let names = UIFont.familyNames
        #endif
        for fam in families(in: stack) {
            let generic: String? = switch fam.lowercased() {
            case "sans-serif": "Helvetica"
            case "serif": "Times New Roman"
            case "monospace": "Courier New"
            default: nil
            }
            let want = (generic ?? fam).lowercased()
            if installed.contains(want) {
                found = names.first { $0.lowercased() == want }
                break
            }
        }
        cache.resolved[stack] = found
        return found
    }

    /// The font text is shown in: `family` (a CSS stack) or the base font's, `points` or the base
    /// size, with bold and italic.
    public static func font(stack: String?, points: CGFloat?, bold: Bool, italic: Bool, base: PlatformFont, weight: PlatformFont.Weight? = nil) -> PlatformFont {
        let size = points ?? base.pointSize
        let familyName = stack.flatMap(platformFamily(forStack:))
        #if os(macOS)
        let fm = NSFontManager.shared
        var font: NSFont
        if let familyName, let f = fm.font(withFamily: familyName, traits: [], weight: 5, size: size) {
            font = f
        } else {
            font = NSFont(descriptor: base.fontDescriptor, size: size) ?? NSFont.systemFont(ofSize: size)
        }
        if let weight {
            // Headings: the system font's own weight; other families take their bold.
            font = familyName == nil && font.familyName == NSFont.systemFont(ofSize: size).familyName
                ? NSFont.systemFont(ofSize: size, weight: weight) : fm.convert(font, toHaveTrait: .boldFontMask)
        }
        if bold { font = fm.convert(font, toHaveTrait: .boldFontMask) }
        if italic { font = fm.convert(font, toHaveTrait: .italicFontMask) }
        return font
        #else
        var descriptor = familyName.map { UIFontDescriptor(fontAttributes: [.family: $0]) } ?? base.fontDescriptor
        let systemWeight = weight != nil && familyName == nil && base.familyName == UIFont.systemFont(ofSize: size).familyName
        if let weight, systemWeight { descriptor = UIFont.systemFont(ofSize: size, weight: weight).fontDescriptor }
        var traits = descriptor.symbolicTraits
        if bold || (weight != nil && !systemWeight) { traits.insert(.traitBold) }
        if italic { traits.insert(.traitItalic) }
        if let d = descriptor.withSymbolicTraits(traits) { descriptor = d }
        return UIFont(descriptor: descriptor, size: size)
        #endif
    }

    /// The composer's base font for an identity's default (§5): its family and size, or the
    /// platform's own (`system`) when it has none.
    public static func baseFont(key: String?, px: Int?, system: PlatformFont) -> PlatformFont {
        let stack = family(key: key)?.stack
        let points = px.flatMap { $0 > 0 ? ComposeFonts.points(px: $0) : nil }
        if stack == nil, points == nil { return system }
        return font(stack: stack, points: points, bold: false, italic: false, base: system)
    }

    public static func isBold(_ f: PlatformFont) -> Bool {
        #if os(macOS)
        NSFontManager.shared.traits(of: f).contains(.boldFontMask)
        #else
        f.fontDescriptor.symbolicTraits.contains(.traitBold)
        #endif
    }

    public static func isItalic(_ f: PlatformFont) -> Bool {
        #if os(macOS)
        NSFontManager.shared.traits(of: f).contains(.italicFontMask)
        #else
        f.fontDescriptor.symbolicTraits.contains(.traitItalic)
        #endif
    }

    public static func isMonospace(_ f: PlatformFont) -> Bool {
        #if os(macOS)
        f.isFixedPitch || NSFontManager.shared.traits(of: f).contains(.fixedPitchFontMask)
        #else
        f.fontDescriptor.symbolicTraits.contains(.traitMonoSpace)
        #endif
    }
}

/// CSS colours as "#rrggbb" (COMPOSE-HTML.md §2).
public enum ComposeColor {
    /// "#rrggbb" for `#rgb`, `#rrggbb`, `rgb()`/`rgba()` and named colours; nil for anything else,
    /// and for transparent.
    public static func hex(css: String) -> String? {
        let v = css.trimmingCharacters(in: .whitespacesAndNewlines).lowercased().replacingOccurrences(of: "!important", with: "").trimmingCharacters(in: .whitespaces)
        if v.hasPrefix("#") {
            let h = v.dropFirst()
            guard h.allSatisfy(\.isHexDigit) else { return nil }
            if h.count == 3 || h.count == 4 { return "#" + h.prefix(3).map { "\($0)\($0)" }.joined() }
            if h.count == 6 || h.count == 8 { return "#" + h.prefix(6) }
            return nil
        }
        if v.hasPrefix("rgb") {
            guard let open = v.firstIndex(of: "("), let close = v.lastIndex(of: ")") else { return nil }
            let parts = v[v.index(after: open)..<close].split(whereSeparator: { $0 == "," || $0 == " " || $0 == "/" }).map(String.init)
            guard parts.count >= 3 else { return nil }
            if parts.count >= 4 {
                let a = parts[3].hasSuffix("%") ? (Double(parts[3].dropLast()) ?? 100) / 100 : Double(parts[3]) ?? 1
                if a <= 0.01 { return nil }
            }
            var out = "#"
            for p in parts.prefix(3) {
                let n = p.hasSuffix("%") ? (Double(p.dropLast()) ?? 0) * 2.55 : Double(p) ?? 0
                out += String(format: "%02x", max(0, min(255, Int(n.rounded()))))
            }
            return out
        }
        return named[v]
    }

    static let named: [String: String] = [
        "black": "#000000", "white": "#ffffff", "red": "#ff0000", "green": "#008000", "blue": "#0000ff", "yellow": "#ffff00",
        "orange": "#ffa500", "purple": "#800080", "gray": "#808080", "grey": "#808080", "silver": "#c0c0c0", "maroon": "#800000",
        "olive": "#808000", "lime": "#00ff00", "aqua": "#00ffff", "cyan": "#00ffff", "teal": "#008080", "navy": "#000080",
        "fuchsia": "#ff00ff", "magenta": "#ff00ff", "pink": "#ffc0cb", "brown": "#a52a2a", "darkred": "#8b0000",
        "darkgreen": "#006400", "darkblue": "#00008b", "darkgray": "#a9a9a9", "darkgrey": "#a9a9a9", "lightgray": "#d3d3d3",
        "lightgrey": "#d3d3d3", "gold": "#ffd700", "indigo": "#4b0082", "violet": "#ee82ee", "crimson": "#dc143c",
        "coral": "#ff7f50", "tomato": "#ff6347", "orangered": "#ff4500", "darkorange": "#ff8c00", "royalblue": "#4169e1",
        "steelblue": "#4682b4", "skyblue": "#87ceeb", "lightblue": "#add8e6", "dodgerblue": "#1e90ff", "forestgreen": "#228b22",
        "seagreen": "#2e8b57", "limegreen": "#32cd32", "lightgreen": "#90ee90", "khaki": "#f0e68c", "beige": "#f5f5dc",
        "lightyellow": "#ffffe0", "lavender": "#e6e6fa", "salmon": "#fa8072", "chocolate": "#d2691e", "tan": "#d2b48c",
        "dimgray": "#696969", "dimgrey": "#696969", "slategray": "#708090", "slategrey": "#708090", "whitesmoke": "#f5f5f5",
    ]

    /// Near-black: the default text colour, never written (§2).
    public static func isDefaultText(_ hex: String) -> Bool {
        guard let v = UInt32(hex.dropFirst(), radix: 16), hex.count == 7 else { return false }
        return (v >> 16) & 0xff < 34 && (v >> 8) & 0xff < 34 && v & 0xff < 34
    }

    public static func color(_ hex: String) -> PlatformColor? {
        guard hex.wholeMatch(of: /#[0-9a-fA-F]{6}/) != nil, let v = UInt32(hex.dropFirst(), radix: 16) else { return nil }
        #if os(macOS)
        return NSColor(srgbRed: CGFloat((v >> 16) & 0xff) / 255, green: CGFloat((v >> 8) & 0xff) / 255, blue: CGFloat(v & 0xff) / 255, alpha: 1)
        #else
        return UIColor(red: CGFloat((v >> 16) & 0xff) / 255, green: CGFloat((v >> 8) & 0xff) / 255, blue: CGFloat(v & 0xff) / 255, alpha: 1)
        #endif
    }
}
