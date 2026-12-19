import AppKit
import PosternKit

/// The notification sounds bundled with the app (apps/shared/sounds): names for pickers and
/// a preview when one is picked.
@MainActor
enum MailSounds {
    static func name(_ s: AccountsMailbox.Sound) -> String {
        switch s {
        case .default: String(localized: "Default")
        case .chime: String(localized: "Chime")
        case .bell: String(localized: "Bell")
        case .ping: String(localized: "Ping")
        case .none: String(localized: "sound.none", defaultValue: "None")
        }
    }

    private static var playing: NSSound?

    /// Plays the sound once (the system's alert sound for Default, nothing for None).
    static func preview(_ s: AccountsMailbox.Sound) {
        playing?.stop()
        switch s {
        case .none: playing = nil
        case .default:
            playing = NSSound(named: "Glass")
            if playing == nil { NSSound.beep() }
            playing?.play()
        default:
            guard let file = s.fileName, let url = Bundle.main.url(forResource: file, withExtension: nil) else { return }
            playing = NSSound(contentsOf: url, byReference: true)
            playing?.play()
        }
    }
}
