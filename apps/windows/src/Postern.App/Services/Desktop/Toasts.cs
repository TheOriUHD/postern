using Microsoft.Windows.AppNotifications;
using Microsoft.Windows.AppNotifications.Builder;
using Postern.Core.Desktop;
using Postern.Core.Models;
using Postern.Core.Localization;

namespace Postern.App.Services.Desktop;

/// <summary>
/// What a pressed notification asks for: "open" (the body), "inbox" (a summary), "archive", "read",
/// "reply" (open the composer) or "send" (the inline reply: <see cref="ReplyText"/>).
/// </summary>
public sealed record ToastAction(string Action, string? ThreadId, string? MessageIdHeader, string? MessageId = null, string? ReplyText = null);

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
                var a = Parse(e.Arguments, e.UserInput);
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

    /// <summary>Windows doesn't let Postern notify (switched off in Windows Settings).</summary>
    public static bool TurnedOff
    {
        get
        {
            if (!_registered) return false;
            try
            {
                return AppNotificationManager.Default.Setting is AppNotificationSetting.DisabledForApplication
                    or AppNotificationSetting.DisabledForUser or AppNotificationSetting.DisabledByGroupPolicy;
            }
            catch (Exception e)
            {
                Log.Info("notifications: setting: " + e.Message);
                return false;
            }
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

    /// <summary>The text box of the inline reply.</summary>
    public const string ReplyInput = "replyText";

    public static ToastAction? Parse(IDictionary<string, string>? args, IDictionary<string, string>? input = null)
    {
        if (args is null || !args.TryGetValue("action", out var action) || string.IsNullOrEmpty(action)) return null;
        string? Arg(string k) => args.TryGetValue(k, out var v) && v.Length > 0 ? v : null;
        var text = input is not null && input.TryGetValue(ReplyInput, out var t) && !string.IsNullOrWhiteSpace(t) ? t : null;
        return new ToastAction(action, Arg("thread"), Arg("mid"), Arg("msg"), text);
    }

    /// <summary>
    /// Shows a notification: title and text from the Hub, the mailbox as attribution. New mail gets
    /// a reply box with Reply (sends without opening Postern), Archive and Mark as read. One toast per
    /// message (Tag), grouped by conversation (Group); a summary of more mail replaces the previous
    /// summary. <paramref name="sound"/>: null silent, "" Windows' sound, else a bundled file that
    /// Postern plays itself (an unpackaged app can't attach its own audio to a toast).
    /// </summary>
    public static bool Show(MailNotification n, string? mailbox, string? sound)
    {
        if (!_registered) return false;
        try
        {
            var summary = NotificationRules.IsSummary(n);
            void Args(Action<string, string> add, string action)
            {
                add("action", action);
                if (!string.IsNullOrEmpty(n.ThreadId)) add("thread", n.ThreadId);
                if (!string.IsNullOrEmpty(n.MessageIdHeader)) add("mid", n.MessageIdHeader);
                if (!string.IsNullOrEmpty(n.MessageId)) add("msg", n.MessageId);
            }
            AppNotificationButton Button(string label, string action)
            {
                var b = new AppNotificationButton(label);
                Args((k, v) => b.AddArgument(k, v), action);
                return b;
            }
            var builder = new AppNotificationBuilder();
            Args((k, v) => builder.AddArgument(k, v), summary ? "inbox" : "open");
            builder.AddText(n.Title);
            if (!string.IsNullOrWhiteSpace(n.Body)) builder.AddText(n.Body);
            if (!string.IsNullOrEmpty(mailbox)) builder.SetAttributionText(mailbox);
            var canAct = !summary && n.Kind is "mail" or "followup" or "snooze" && (n.ThreadId is not null || n.MessageIdHeader is not null);
            if (canAct)
            {
                builder.AddTextBox(ReplyInput, Loc.Get("Toast_ReplyPlaceholder"), "");
                builder.AddButton(Button(Loc.Get("Toast_Reply"), "send").SetInputId(ReplyInput).SetToolTip(Loc.Get("Toast_SendReply")));
                builder.AddButton(Button(Loc.Get("Toast_Archive"), "archive"));
                builder.AddButton(Button(Loc.Get("Toast_MarkRead"), "read"));
            }
            if (sound is { Length: 0 }) { /* Windows' own notification sound */ }
            else builder.MuteAudio();
            var note = builder.BuildNotification();
            note.Tag = NotificationRules.Tag(n);
            note.Group = NotificationRules.Group(n);
            AppNotificationManager.Default.Show(note);
            if (sound is { Length: > 0 }) Sounds.Play(sound);
            Log.Info($"notification: shown {n.Kind} {n.Id} (sound={sound ?? "off"}, buttons={canAct}, summary={summary})");
            return true;
        }
        catch (Exception e)
        {
            Log.Info("notification: show failed: " + e.Message);
            return false;
        }
    }

    /// <summary>A plain notification from Postern itself (a reply from a notification that didn't go).</summary>
    public static void ShowMessage(string title, string body)
    {
        if (!_registered) return;
        try
        {
            var note = new AppNotificationBuilder().AddArgument("action", "app").AddText(title).AddText(body).BuildNotification();
            note.Group = "postern";
            AppNotificationManager.Default.Show(note);
        }
        catch (Exception e)
        {
            Log.Info("notification: message: " + e.Message);
        }
    }

    /// <summary>Removes the notifications about a conversation once it was read or archived here (all its messages).</summary>
    public static void Remove(string? threadId)
    {
        if (!_registered || string.IsNullOrEmpty(threadId)) return;
        try
        {
            _ = AppNotificationManager.Default.RemoveByGroupAsync(NotificationRules.Short(threadId));
        }
        catch (Exception e)
        {
            Log.Info("notification: remove: " + e.Message);
        }
    }
}
