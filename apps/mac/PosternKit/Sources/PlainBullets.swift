import Foundation

/// Bullet lists in a plain-text message. A bullet is the character itself, so what is on screen
/// is what gets sent. Offsets are in characters.
public enum PlainBullets {
    public static let bullet = "• "

    /// What Return does in a bulleted list: at the end of a bulleted line it starts the next
    /// bullet, on an empty bullet it ends the list. Nil when `next` isn't `previous` with one
    /// Return typed into a bulleted line.
    public static func afterReturn(previous: String, next: String) -> (text: String, caret: Int)? {
        let old = Array(previous), new = Array(next)
        guard new.count == old.count + 1 else { return nil }
        var at = 0
        while at < old.count && old[at] == new[at] { at += 1 }
        guard at < new.count, new[at] == "\n", Array(new[(at + 1)...]) == Array(old[at...]) else { return nil }
        // Between two line ends either position gives the same text: the first is a line's end.
        while at > 0 && new[at - 1] == "\n" { at -= 1 }

        let start = lineStart(old, at)
        let line = String(old[start..<at])
        guard line.hasPrefix(bullet) else { return nil }
        if line == bullet { return (String(old[..<start]) + String(old[at...]), start) }
        return (String(new[...at]) + bullet + String(new[(at + 1)...]), at + 1 + bullet.count)
    }

    /// Puts a bullet in front of the line the cursor is in, or takes it away.
    public static func toggle(_ text: String, at caret: Int) -> (text: String, caret: Int) {
        var chars = Array(text)
        let position = min(max(caret, 0), chars.count)
        let start = lineStart(chars, position)
        if String(chars[start...]).hasPrefix(bullet) {
            chars.removeSubrange(start..<(start + bullet.count))
            return (String(chars), max(start, position - bullet.count))
        }
        chars.insert(contentsOf: bullet, at: start)
        return (String(chars), position + bullet.count)
    }

    private static func lineStart(_ chars: [Character], _ position: Int) -> Int {
        var i = position
        while i > 0 && chars[i - 1] != "\n" { i -= 1 }
        return i
    }
}
