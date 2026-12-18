using System.Globalization;
using System.Net;
using System.Text.Json.Nodes;
using System.Text.RegularExpressions;
using Postern.Core.Api;

namespace Postern.Core.Settings;

/// <summary>How a mailbox is doing, in words (web: features/settings/mailboxStatus.ts).</summary>
public sealed record MailboxStatusText(string Text, string Tone, string? Details = null);

/// <summary>
/// Words and numbers for the settings screens: errors for a person, dates, counts, sizes. One place,
/// so every screen says the same thing the same way (web: lib/errors.ts, lib/i18n.ts, core:util/dates).
/// </summary>
public static partial class SettingsText
{
    // ───────────────────────────── errors ──

    /// <summary>The Hub behind this computer's engine is away (503 provider_error from a proxied route).</summary>
    public static bool IsHubUnreachable(Exception e) =>
        e is PosternApiException { Status: HttpStatusCode.ServiceUnavailable, Code: "provider_error" };

    /// <summary>The Hub has the endpoint in its protocol but not built yet (501 not_implemented).</summary>
    public static bool IsNotImplemented(Exception e) =>
        e is PosternApiException a && (a.Code == "not_implemented" || a.Status == HttpStatusCode.NotImplemented);

    /// <summary>What went wrong, in words for a person. Server internals never reach the screen.</summary>
    public static string ErrorText(Exception e, string? fallback = null)
    {
        var generic = fallback ?? "Something went wrong. Try again.";
        if (IsHubUnreachable(e)) return "Your Hub can't be reached right now. Try again once it's back.";
        if (e is PosternApiException a)
        {
            switch (a.Code)
            {
                case "network": return "Can't connect right now. Check your connection and try again.";
                case "timeout": return "That took too long. Check your connection and try again.";
                case "gateway": return "The access check in front of your Hub turned this request away. Sign in again.";
                case "aborted": return "That was canceled.";
                case "unauthorized": return "You've been signed out. Sign in again to continue.";
                case "rate_limited": return "Too many tries. Wait a minute, then try again.";
                case "too_large": return "That's too large to send. Try something smaller.";
                case "gone": return "This page is out of date. Open it again and try again.";
            }
            var status = (int?)a.Status ?? 0;
            if (status == 429) return "Too many tries. Wait a minute, then try again.";
            if (status >= 500 || a.Code == "internal") return "Something went wrong on your Hub. Try again in a moment.";
            return Readable(a.Message) ?? generic;
        }
        if (e is TaskCanceledException or OperationCanceledException) return "That took too long. Check your connection and try again.";
        if (e is HttpRequestException) return "Can't connect right now. Check your connection and try again.";
        return Readable(e.Message) ?? generic;
    }

    [GeneratedRegex(@"failed to fetch|load failed|networkerror|request failed|^http \d|^\w*error\b|^typeerror|unexpected token|is not a function|undefined|null\b|[{}<>]|\b[45]\d\d\b|^\w+_\w+$|i/o timeout|econn|dial tcp|^imap:|^smtp:", RegexOptions.IgnoreCase)]
    private static partial Regex Technical();

    /// <summary>A message fit to show as is: a sentence, not a stack trace or status code. Otherwise null.</summary>
    public static string? Readable(string? message)
    {
        var m = (message ?? "").Trim();
        if (m.Length == 0 || m.Length > 220 || Technical().IsMatch(m)) return null;
        var s = char.ToUpperInvariant(m[0]) + m[1..];
        return s.EndsWith('.') || s.EndsWith('!') || s.EndsWith('?') || s.EndsWith('…') ? s : s + ".";
    }

    /// <summary>A Hub validation error "conditions.0.value: must not be empty" as (path, message); null otherwise.</summary>
    public static (string Path, string Message)? ParseFieldError(Exception e)
    {
        if (e is not PosternApiException { Status: HttpStatusCode.BadRequest } a) return null;
        var m = FieldError().Match(a.Message.Trim());
        if (!m.Success) return null;
        return (m.Groups[1].Value, Readable(m.Groups[2].Value) ?? "Check this field.");
    }

    [GeneratedRegex(@"^([a-zA-Z]+(?:\.[a-zA-Z0-9_]+)*):\s*(.+)$", RegexOptions.Singleline)]
    private static partial Regex FieldError();

    /// <summary>Why an undo of a rule action didn't work; Final: it never will, so the Undo button goes away.</summary>
    public static (string Text, bool Final) UndoFailure(Exception e)
    {
        if (e is PosternApiException a)
        {
            if (a.Status == HttpStatusCode.Conflict) return ("This can't be undone any more. The message was probably moved or deleted since.", true);
            if (a.Status == HttpStatusCode.BadGateway) return ("Your mail provider refused the change, so nothing was undone. Try again in a few minutes.", false);
            if (a.Status == HttpStatusCode.NotFound) return ("This entry isn't in the activity log any more.", true);
            if (IsNotImplemented(a)) return ("Your Hub can't undo this yet.", true);
            if ((int?)a.Status < 500 && Readable(a.Message) is { } r) return (r, false);
        }
        return ("That wasn't undone. Try again.", false);
    }

    // ───────────────────────────── counts and sizes ──

    public static string Count(long n) => n.ToString("N0", CultureInfo.CurrentCulture);

    /// <summary>"{n} conversation" / "{n} conversations".</summary>
    public static string Plural(long n, string one, string many) => (n == 1 ? one : many).Replace("{n}", Count(n), StringComparison.Ordinal);

    public static string Bytes(long bytes)
    {
        string[] units = ["B", "KB", "MB", "GB", "TB"];
        double v = bytes;
        var i = 0;
        while (v >= 1024 && i < units.Length - 1)
        {
            v /= 1024;
            i++;
        }
        return i == 0 ? $"{bytes} B" : v.ToString(v < 10 ? "0.#" : "0", CultureInfo.CurrentCulture) + " " + units[i];
    }

    /// <summary>How far behind a mailbox is: "under a minute", "5 minutes", "3 hours", "2 days".</summary>
    public static string Lag(double seconds)
    {
        if (seconds < 60) return "under a minute";
        if (seconds < 3600) return Plural((long)Math.Round(seconds / 60), "{n} minute", "{n} minutes");
        if (seconds < 86400) return Plural((long)Math.Round(seconds / 3600), "{n} hour", "{n} hours");
        return Plural((long)Math.Round(seconds / 86400), "{n} day", "{n} days");
    }

    /// <summary>"3 days, 4 hours" or "4 hours".</summary>
    public static string Uptime(long seconds)
    {
        var d = seconds / 86400;
        var h = seconds % 86400 / 3600;
        return d > 0 ? $"{Plural(d, "{n} day", "{n} days")}, {Plural(h, "{n} hour", "{n} hours")}" : Plural(h, "{n} hour", "{n} hours");
    }

    // ───────────────────────────── mailboxes ──

    public static MailboxStatusText MailboxStatus(string status, string? statusMessage, double progress) => status switch
    {
        "live" => new("Up to date", "ok"),
        "backfilling" => new($"Downloading mail, {Math.Round(progress * 100)}% done", "muted"),
        "connecting" => new("Connecting…", "muted"),
        "degraded" => new("Having trouble getting new mail. Trying again automatically.", "warn", NullIfEmpty(statusMessage)),
        "auth_error" => new("The sign-in no longer works. Reconnect to keep getting mail.", "error", NullIfEmpty(statusMessage)),
        "paused" => new("Paused. No new mail is fetched.", "muted"),
        _ => new("Checking…", "muted"),
    };

    private static string? NullIfEmpty(string? s) => string.IsNullOrWhiteSpace(s) ? null : s;

    // ───────────────────────────── dates ──

    /// <summary>"12h", "24h" or "system" (the timeFormat setting).</summary>
    public static string TimeFormat { get; set; } = "system";

    private static bool Use24h(CultureInfo c) => TimeFormat switch
    {
        "12h" => false,
        "24h" => true,
        _ => !c.DateTimeFormat.ShortTimePattern.Contains('t', StringComparison.Ordinal),
    };

    public static string Time(DateTimeOffset at, CultureInfo? culture = null)
    {
        var c = culture ?? CultureInfo.CurrentCulture;
        var local = at.ToLocalTime();
        return Use24h(c) ? local.ToString("HH:mm", c) : local.ToString("h:mm tt", c);
    }

    /// <summary>A date in a list: "14:05" today, "Yesterday", "Mar 5" this year, "Mar 5, 2024" before.</summary>
    public static string ListDate(DateTimeOffset at, DateTimeOffset? now = null, CultureInfo? culture = null)
    {
        var c = culture ?? CultureInfo.CurrentCulture;
        var n = (now ?? DateTimeOffset.Now).ToLocalTime();
        var d = at.ToLocalTime();
        if (d.Date == n.Date) return Time(at, c);
        if (d.Date == n.Date.AddDays(-1)) return "Yesterday";
        if (d.Year == n.Year) return d.ToString("MMM d", c);
        return d.ToString("MMM d, yyyy", c);
    }

    /// <summary>A date and time in full: "Tue, Mar 5, 2024, 14:05".</summary>
    public static string FullDate(DateTimeOffset at, CultureInfo? culture = null)
    {
        var c = culture ?? CultureInfo.CurrentCulture;
        return at.ToLocalTime().ToString("ddd, MMM d, yyyy", c) + ", " + Time(at, c);
    }

    /// <summary>A time ahead: "in 5 minutes", "today at 14:05", "tomorrow at 9:00", "Mar 8 at 9:00".</summary>
    public static string FutureDate(DateTimeOffset at, DateTimeOffset? now = null, CultureInfo? culture = null)
    {
        var c = culture ?? CultureInfo.CurrentCulture;
        var n = (now ?? DateTimeOffset.Now).ToLocalTime();
        var d = at.ToLocalTime();
        var mins = (d - n).TotalMinutes;
        if (mins < 1) return "now";
        if (mins < 60) return Plural((long)Math.Round(mins), "in {n} minute", "in {n} minutes");
        if (d.Date == n.Date) return "today at " + Time(at, c);
        if (d.Date == n.Date.AddDays(1)) return "tomorrow at " + Time(at, c);
        return (d.Year == n.Year ? d.ToString("MMM d", c) : d.ToString("MMM d, yyyy", c)) + " at " + Time(at, c);
    }

    /// <summary>"Yesterday" in the middle of a sentence: "last seen yesterday".</summary>
    public static string InSentence(string s) => s == "Yesterday" ? "yesterday" : s;

    public static DateTimeOffset? Date(JsonNode? n) =>
        n is JsonValue v && v.TryGetValue<string>(out var s) && DateTimeOffset.TryParse(s, CultureInfo.InvariantCulture, DateTimeStyles.RoundtripKind, out var d) ? d : null;

    // ───────────────────────────── security log ──

    public static string SecurityEventLabel(string kind) => kind switch
    {
        "login" => "Signed in",
        "login_failed" => "Failed sign-in attempt",
        "logout" => "Signed out",
        "device_paired" => "Device connected",
        "device_revoked" => "Device signed out",
        "password_changed" => "Password changed",
        "totp_enabled" => "Two-step verification turned on",
        "totp_disabled" => "Two-step verification turned off",
        "passkey_added" => "Passkey added",
        "passkey_removed" => "Passkey removed",
        "mailbox_added" => "Mailbox added",
        "mailbox_removed" => "Mailbox removed",
        "export" => "Settings exported",
        "vault_access" => "Mailbox sign-ins sent to one of your devices",
        "encryption_enabled" => "Encryption password turned on",
        "encryption_disabled" => "Encryption password turned off",
        "password_recovered" => "New password set with the recovery key",
        "recovery_failed" => "Failed attempt with a recovery key",
        _ => "Account activity",
    };

    /// <summary>A TOTP secret in groups of four: "JBSW Y3DP EHPK 3PXP".</summary>
    public static string GroupSecret(string secret) =>
        string.Join(' ', Enumerable.Range(0, (secret.Length + 3) / 4).Select(i => secret.Substring(i * 4, Math.Min(4, secret.Length - i * 4))));

    /// <summary>A file name for a downloaded message: the subject without characters Windows refuses.</summary>
    public static string EmlName(string subject, string id)
    {
        var b = EmlBad().Replace(subject, " ").Trim();
        if (b.Length > 60) b = b[..60].Trim();
        return (b.Length == 0 ? id : b) + ".eml";
    }

    [GeneratedRegex(@"[\\/:*?""<>|\r\n]+")]
    private static partial Regex EmlBad();
}
