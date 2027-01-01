import SwiftUI

// The numbers of docs/dev/DESIGN.md. New views take their distances, corners and greys from here;
// scripts/design-check.py counts the ones that don't.

/// Distances. Things that belong together are closer (`xs`, `s`) than things that don't (`m`, `l`).
public enum Gap {
    public static let xxs: CGFloat = 2
    public static let xs: CGFloat = 4
    public static let s: CGFloat = 8
    public static let m: CGFloat = 12
    public static let l: CGFloat = 16
    public static let xl: CGFloat = 24
    public static let xxl: CGFloat = 32
}

/// Corners: a control, a card, a large surface.
public enum Radius {
    public static let control: CGFloat = 8
    public static let card: CGFloat = 12
    public static let surface: CGFloat = 20
}

/// Text and symbol colours that mean something. The accent, at full strength, is for what can be
/// tapped; quiet grey is for what can only be read. `.secondary` inside a button or menu is a faded
/// accent, which looks switched off: use `Ink.quiet` there.
public enum Ink {
    #if os(macOS)
    public static let quiet = Color(nsColor: .secondaryLabelColor)
    #elseif os(watchOS)
    public static let quiet = Color.gray
    #else
    public static let quiet = Color(uiColor: .secondaryLabel)
    #endif
}

/// The lines a message is drawn on (phone and iPad). Vertical: the page edge, and the text line where
/// the sender's name starts; everything between subject and message begins on one of the two.
public enum MessageLines {
    public static let edge: CGFloat = Gap.l
    /// The column between the two lines: the sender's picture, and the symbols of the notes below it.
    public static let picture: CGFloat = 40
    public static let gap: CGFloat = Gap.m
    /// From the page edge to the text line.
    public static let text: CGFloat = picture + gap
}

/// Horizontal: the line through the middle of the sender's name. The date and the buttons beside
/// it sit on it too.
extension VerticalAlignment {
    private enum NameLine: AlignmentID {
        static func defaultValue(in d: ViewDimensions) -> CGFloat { d[VerticalAlignment.center] }
    }

    public static let nameLine = VerticalAlignment(NameLine.self)
}

/// What stays in view above a message while it scrolls (Settings ▸ Appearance). Kept on the
/// device: a large screen has room for what a phone needs for the text.
public enum ReadingHeader: String, CaseIterable, Identifiable, Sendable {
    /// Everything scrolls.
    case scrolls
    /// The subject and the mailbox stay.
    case subject
    /// Subject, sender and notes stay; only the message scrolls.
    case everything

    public static let key = "readingHeader"

    public var id: Self { self }

    public var title: LocalizedStringKey {
        switch self {
        case .scrolls: "Scrolls with the message"
        case .subject: "Subject stays"
        case .everything: "Subject and sender stay"
        }
    }
}
