using System.Runtime.InteropServices;
using Postern.Core.Desktop;

namespace Postern.App.Services.Desktop;

/// <summary>
/// The notification sounds of a mailbox (Mailbox.sound): chime, bell and ping ship in
/// Assets\Sounds (copied from apps/shared/sounds). An unpackaged app can't give a toast its own
/// audio file (only ms-appx / ms-winsoundevent sources), so a toast with one of these is silent and
/// the app plays the file itself; "default" keeps Windows' own notification sound on the toast.
/// </summary>
public static class Sounds
{
    private const uint SndAsync = 0x0001, SndNoDefault = 0x0002, SndAlias = 0x00010000, SndFilename = 0x00020000;

    [DllImport("winmm.dll", CharSet = CharSet.Unicode, SetLastError = true)]
    private static extern bool PlaySound(string? sound, nint module, uint flags);

    /// <summary>The bundled file for a mailbox sound, or null.</summary>
    public static string? PathOf(string? file) =>
        string.IsNullOrEmpty(file) ? null : Path.Combine(AppContext.BaseDirectory, "Assets", "Sounds", file);

    /// <summary>Plays what <see cref="NotificationRules.SoundFile"/> picked: a file, Windows' notification sound (""), or nothing (null).</summary>
    public static void Play(string? file)
    {
        if (file is null) return;
        try
        {
            if (file.Length == 0) PlaySound("Notification.Default", 0, SndAlias | SndAsync | SndNoDefault);
            else if (PathOf(file) is { } p && File.Exists(p)) PlaySound(p, 0, SndFilename | SndAsync | SndNoDefault);
            else Log.Info("sound: missing " + file);
        }
        catch (Exception e)
        {
            Log.Info("sound: " + e.Message);
        }
    }

    /// <summary>A preview in the mailbox settings when a sound is picked.</summary>
    public static void Preview(string sound) => Play(NotificationRules.SoundFile(sound, deviceSound: true));
}
