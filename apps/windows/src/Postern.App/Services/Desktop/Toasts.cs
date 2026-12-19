using Microsoft.Windows.AppNotifications;
using Microsoft.Windows.AppNotifications.Builder;
using Postern.Core.Models;
using Postern.Core.Localization;

namespace Postern.App.Services.Desktop;

/// <summary>What a pressed notification asks for: "open" (the body), "archive", "read" or "reply".</summary>
public sealed record ToastAction(string Action, string? ThreadId, string? MessageIdHeader);

/// <summary>
/// Windows notifications through the Windows App SDK (AppNotificationManager). Unpackaged apps
/// register at start (Register(name, icon): the SDK writes the app's display name, icon and a COM
/// activator under HKCU\Software\Classes\AppUserModelId\… and …\CLSID\…) and unregister their
/// activator at exit. Clicks arrive in <see cref="Invoked"/>; a click that started Postern comes in
/// as the launch's activation (see App).
/// </summary>
public static class Toasts
{
    private static bool _registered;

    /// <summary>Raised on a background thread.</summary>
    public static event Action<ToastAction>? Invoked;

    public static bool Registered => _registered;

    public static void Register()
    {
        if (_registered) return;
        try
        {
            var m = AppNotificationManager.Default;
            m.NotificationInvoked += (_, e) =>
            {
                var a = Parse(e.Arguments);
                Log.Info($"notification: pressed {a?.Action ?? "?"}");
                if (a is not null) Invoked?.Invoke(a);
            };
            var icon = new Uri(Path.Combine(AppContext.BaseDirectory, "Assets", "Postern-256.png"));
            m.Register("Postern", icon);
            _registered = true;
            Log.Info($"notifications: registered (supported={AppNotificationManager.IsSupported()}, setting={m.Setting})");
        }
        catch (Exception e)
        {
            Log.Info("notifications: register failed: " + e.Message);
        }
    }

    public static void Unregister()
    {
        if (!_registered) return;
        try
        {
            // Test runs with their own data folder leave nothing behind; a real install keeps its
            // registration so notifications in the Action Center can still start Postern.
            if (AppPaths.IsDevData) AppNotificationManager.Default.UnregisterAll();
            else AppNotificationManager.Default.Unregister();
        }
        catch (Exception e)
        {
            Log.Info("notifications: unregister: " + e.Message);
        }
        _registered = false;
    }

    public static ToastAction? Parse(IDictionary<string, string>? args)
    {
        if (args is null || !args.TryGetValue("action", out var action) || string.IsNullOrEmpty(action)) return null;
        return new ToastAction(action, args.TryGetValue("thread", out var t) && t.Length > 0 ? t : null, args.TryGetValue("mid", out var m) && m.Length > 0 ? m : null);
    }

    /// <summary>
    /// Shows a notification: title and text from the Hub, the mailbox as attribution, and for new
    /// mail the buttons Archive, Mark read and Reply. Silent when Sound is off on this computer.
    /// </summary>
    public static bool Show(MailNotification n, string? mailbox, bool sound)
    {
        if (!_registered) return false;
        try
        {
            AppNotificationBuilder Args(AppNotificationBuilder b, string action)
            {
                b.AddArgument("action", action);
                if (!string.IsNullOrEmpty(n.ThreadId)) b.AddArgument("thread", n.ThreadId);
                if (!string.IsNullOrEmpty(n.MessageIdHeader)) b.AddArgument("mid", n.MessageIdHeader);
                return b;
            }
            AppNotificationButton Button(string label, string action)
            {
                var b = new AppNotificationButton(label).AddArgument("action", action);
                if (!string.IsNullOrEmpty(n.ThreadId)) b.AddArgument("thread", n.ThreadId);
                if (!string.IsNullOrEmpty(n.MessageIdHeader)) b.AddArgument("mid", n.MessageIdHeader);
                return b;
            }
            var builder = Args(new AppNotificationBuilder(), "open").AddText(n.Title);
            if (!string.IsNullOrWhiteSpace(n.Body)) builder.AddText(n.Body);
            if (!string.IsNullOrEmpty(mailbox)) builder.SetAttributionText(mailbox);
            var canAct = n.Kind is "mail" or "followup" or "snooze" && (n.ThreadId is not null || n.MessageIdHeader is not null);
            if (canAct)
            {
                builder.AddButton(Button(Loc.Get("Toast_Archive"), "archive"));
                builder.AddButton(Button(Loc.Get("Toast_MarkRead"), "read"));
                builder.AddButton(Button(Loc.Get("Toast_Reply"), "reply"));
            }
            if (!sound) builder.MuteAudio();
            var note = builder.BuildNotification();
            note.Tag = Tag(n);
            note.Group = "mail";
            AppNotificationManager.Default.Show(note);
            Log.Info($"notification: shown {n.Kind} {n.Id} (sound={sound}, buttons={canAct})");
            return true;
        }
        catch (Exception e)
        {
            Log.Info("notification: show failed: " + e.Message);
            return false;
        }
    }

    /// <summary>One tag per message (at most 64 characters), so a repeat replaces the earlier one.</summary>
    private static string Tag(MailNotification n)
    {
        var t = n.MessageIdHeader ?? n.ThreadId ?? n.Id;
        if (t.Length <= 64) return t;
        var hash = System.Security.Cryptography.SHA256.HashData(System.Text.Encoding.UTF8.GetBytes(t));
        return Convert.ToHexString(hash)[..32];
    }

    /// <summary>Removes the notifications about a conversation once it was read or archived here.</summary>
    public static void Remove(string? messageIdHeader)
    {
        if (!_registered || string.IsNullOrEmpty(messageIdHeader)) return;
        try
        {
            _ = AppNotificationManager.Default.RemoveByTagAndGroupAsync(messageIdHeader.Length <= 64 ? messageIdHeader : Convert.ToHexString(System.Security.Cryptography.SHA256.HashData(System.Text.Encoding.UTF8.GetBytes(messageIdHeader)))[..32], "mail");
        }
        catch (Exception e)
        {
            Log.Info("notification: remove: " + e.Message);
        }
    }
}
