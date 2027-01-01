using System.Globalization;
using System.Net;
using System.Text.Json.Nodes;
using System.Text.RegularExpressions;
using Postern.Core.Api;
using Postern.Core.Localization;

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
        var generic = fallback ?? Loc.Get("Err_Generic");
        if (IsHubUnreachable(e)) return Loc.Get("Err_HubUnreachable");
        if (e is PosternApiException a)
        {
            switch (a.Code)
            {
                case "network": return Loc.Get("Err_Network");
                case "timeout": return Loc.Get("Err_Timeout");
                case "gateway": return Loc.Get("Err_Gateway");
                case "aborted": return Loc.Get("Err_Aborted");
                case "unauthorized": return Loc.Get("Err_Unauthorized");
                case "rate_limited": return Loc.Get("Err_RateLimited");
                case "too_large": return Loc.Get("Err_TooLarge");
                case "gone": return Loc.Get("Err_Gone");
            }
            var status = (int?)a.Status ?? 0;
            if (status == 429) return Loc.Get("Err_RateLimited");
            if ((a.UserText || a.Code == "not_found") && Shown(a) is { } words) return words;
            if (a.Code.StartsWith("http_", StringComparison.Ordinal) && status >= 500) return Loc.Get("Err_HubNotAnswering");
            if (status >= 500 || a.Code == "internal") return Loc.Get("Err_HubInternal");
            return Shown(a) ?? generic;
        }
        if (e is TaskCanceledException or OperationCanceledException) return Loc.Get("Err_Timeout");
        if (e is HttpRequestException) return Loc.Get("Err_Network");
        // File and system errors come from .NET in English: say it ourselves. (The exceptions this app
        // throws with its own words are InvalidOperationException, and the drafts' "disk full".)
        if (e is UnauthorizedAccessException) return Loc.Get("Err_File");
        if (e is IOException) return e.Message == Loc.Get("Disk_Full") ? e.Message : Loc.Get("Err_File");
        if (e is InvalidOperationException) return Readable(e.Message) ?? generic;
        return generic;
    }

    // The exact marks of text written by a transport, a protocol or a script, never by us. The same
    // list as in packages/core api.ts and SettingsErrors.swift, tested with
    // packages/protocol/testdata/error-text-cases.json.
    private static readonly string[] TechnicalMarks =
    [
        "imap:", "smtp:", "smtp error ", "dial tcp", "dial udp", "read tcp ", "write tcp ", "x509:", "tls:",
        "i/o timeout", "no such host", "context deadline exceeded", "connection reset by peer", "econnrefused", "econnreset",
        "sql:", "json:", "get \"http", "post \"http", "failed to fetch", "load failed", "networkerror", "network request failed",
        "request failed (", "unexpected token", "is not a function", "cannot read properties", "[object ",
    ];

    private static readonly string[] TechnicalStarts = ["http ", "typeerror", "referenceerror", "syntaxerror", "rangeerror", "error:", "{", "<"];

    // Codes whose message every Hub, old ones too, wrote by hand.
    private static readonly HashSet<string> HandWritten = new(StringComparer.Ordinal)
    {
        "invalid_request", "unauthorized", "forbidden", "not_found", "conflict", "gone", "too_large", "rate_limited", "totp_required",
        "setup_required", "auth_failed", "not_configured", "reauth_required", "plan_limit", "read_only", "locked",
    };

    /// <summary>Whether a message is plainly not a sentence for a person.</summary>
    public static bool IsTechnical(string message)
    {
        var m = message.Trim().ToLowerInvariant();
        if (TechnicalStarts.Any(x => m.StartsWith(x, StringComparison.Ordinal)) || TechnicalMarks.Any(x => m.Contains(x, StringComparison.Ordinal))) return true;
        return m.Contains('_') && !m.Contains(' '); // a bare code: "invalid_request"
    }

    private static string Sentence(string message)
    {
        var m = message.Trim();
        var s = char.ToUpperInvariant(m[0]) + m[1..];
        return s.EndsWith('.') || s.EndsWith('!') || s.EndsWith('?') || s.EndsWith('…') ? s : s + ".";
    }

    /// <summary>A message fit to show as is: a sentence, not a stack trace or status code. Otherwise null.</summary>
    public static string? Readable(string? message)
    {
        var m = (message ?? "").Trim();
        return m.Length == 0 || IsTechnical(m) ? null : Sentence(m);
    }

    /// <summary>The words of an error answer that may be shown, or null when the app has to use its own.</summary>
    public static string? Shown(PosternApiException e) =>
        // A route this Hub doesn't have: it is older than the app.
        e.Code == "not_found" && e.Message.TrimEnd('.') is "Endpoint not found" or "Adresse nicht gefunden" ? Loc.Get("Err_HubTooOld")
        : e.UserText && e.Message.Trim().Length > 0 ? Sentence(e.Message)
        : HandWritten.Contains(e.Code) ? Readable(e.Message) : null;

    /// <summary>A Hub validation error "conditions.0.value: must not be empty" as (path, message); null otherwise.</summary>
    public static (string Path, string Message)? ParseFieldError(Exception e)
    {
        if (e is not PosternApiException { Status: HttpStatusCode.BadRequest } a) return null;
        var m = FieldError().Match(a.Message.Trim());
        if (!m.Success) return null;
        return (m.Groups[1].Value, Readable(m.Groups[2].Value) ?? Loc.Get("Err_CheckField"));
    }

    [GeneratedRegex(@"^([a-zA-Z]+(?:\.[a-zA-Z0-9_]+)*):\s*(.+)$", RegexOptions.Singleline)]
    private static partial Regex FieldError();

    /// <summary>Why an undo of a rule action didn't work; Final: it never will, so the Undo button goes away.</summary>
    public static (string Text, bool Final) UndoFailure(Exception e)
    {
        if (e is PosternApiException a)
        {
            if (a.Status == HttpStatusCode.Conflict) return (Loc.Get("Undo_Conflict"), true);
            if (a.Status == HttpStatusCode.BadGateway) return (Loc.Get("Undo_ProviderRefused"), false);
            if (a.Status == HttpStatusCode.NotFound) return (Loc.Get("Undo_NotFound"), true);
            if (IsNotImplemented(a)) return (Loc.Get("Undo_NotImplemented"), true);
            if ((int?)a.Status < 500 && Shown(a) is { } r) return (r, false);
        }
        return (Loc.Get("Undo_Failed"), false);
    }

    // ───────────────────────────── counts and sizes ──

    public static string Count(long n) => n.ToString("N0", Loc.Culture);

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
        if (seconds < 60) return Loc.Get("Time_UnderMinute");
        if (seconds < 3600) return Loc.Plural("Time_Minutes", (long)Math.Round(seconds / 60));
        if (seconds < 86400) return Loc.Plural("Time_Hours", (long)Math.Round(seconds / 3600));
        return Loc.Plural("Time_Days", (long)Math.Round(seconds / 86400));
    }

    /// <summary>"3 days, 4 hours" or "4 hours".</summary>
    public static string Uptime(long seconds)
    {
        var d = seconds / 86400;
        var h = seconds % 86400 / 3600;
        return d > 0 ? $"{Loc.Plural("Time_Days", d)}, {Loc.Plural("Time_Hours", h)}" : Loc.Plural("Time_Hours", h);
    }

    // ───────────────────────────── mailboxes ──

    public static MailboxStatusText MailboxStatus(string status, string? statusMessage, double progress) => status switch
    {
        "live" => new(Loc.Get("MailboxStatus_Live"), "ok"),
        "backfilling" => new(Loc.Format("MailboxStatus_Backfilling", Math.Round(progress * 100)), "muted"),
        "connecting" => new(Loc.Get("MailboxStatus_Connecting"), "muted"),
        "degraded" => new(Loc.Get("MailboxStatus_Degraded"), "warn", NullIfEmpty(statusMessage)),
        "auth_error" => new(Loc.Get("MailboxStatus_AuthError"), "error", NullIfEmpty(statusMessage)),
        "paused" => new(Loc.Get("MailboxStatus_Paused"), "muted"),
        _ => new(Loc.Get("MailboxStatus_Checking"), "muted"),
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
        var c = culture ?? Loc.Culture;
        var local = at.ToLocalTime();
        return Use24h(c) ? local.ToString("HH:mm", c) : local.ToString("h:mm tt", c);
    }

    /// <summary>A date in a list: "14:05" today, "Yesterday", "Mar 5" this year, "Mar 5, 2024" before.</summary>
    public static string ListDate(DateTimeOffset at, DateTimeOffset? now = null, CultureInfo? culture = null)
    {
        var c = culture ?? Loc.Culture;
        var n = (now ?? DateTimeOffset.Now).ToLocalTime();
        var d = at.ToLocalTime();
        if (d.Date == n.Date) return Time(at, c);
        if (d.Date == n.Date.AddDays(-1)) return Loc.Get("Date_Yesterday");
        if (d.Year == n.Year) return d.ToString(Loc.Get("Date_MonthDay"), c);
        return d.ToString(Loc.Get("Date_MonthDayYear"), c);
    }

    /// <summary>A date and time in full: "Tue, Mar 5, 2024, 14:05".</summary>
    public static string FullDate(DateTimeOffset at, CultureInfo? culture = null)
    {
        var c = culture ?? Loc.Culture;
        return at.ToLocalTime().ToString(Loc.Get("Date_FullDay"), c) + ", " + Time(at, c);
    }

    /// <summary>A time ahead: "in 5 minutes", "today at 14:05", "tomorrow at 9:00", "Mar 8 at 9:00".</summary>
    public static string FutureDate(DateTimeOffset at, DateTimeOffset? now = null, CultureInfo? culture = null)
    {
        var c = culture ?? Loc.Culture;
        var n = (now ?? DateTimeOffset.Now).ToLocalTime();
        var d = at.ToLocalTime();
        var mins = (d - n).TotalMinutes;
        if (mins < 1) return Loc.Get("Time_Now");
        if (mins < 60) return Loc.Plural("Time_InMinutes", (long)Math.Round(mins));
        if (d.Date == n.Date) return Loc.Format("Time_TodayAt", Time(at, c));
        if (d.Date == n.Date.AddDays(1)) return Loc.Format("Time_TomorrowAt", Time(at, c));
        return Loc.Format("Time_DateAt", d.Year == n.Year ? d.ToString(Loc.Get("Date_MonthDay"), c) : d.ToString(Loc.Get("Date_MonthDayYear"), c), Time(at, c));
    }

    /// <summary>"Yesterday" in the middle of a sentence: "last seen yesterday".</summary>
    public static string InSentence(string s) => s == Loc.Get("Date_Yesterday") ? Loc.Get("Date_YesterdayInSentence") : s;

    public static DateTimeOffset? Date(JsonNode? n) =>
        n is JsonValue v && v.TryGetValue<string>(out var s) && DateTimeOffset.TryParse(s, CultureInfo.InvariantCulture, DateTimeStyles.RoundtripKind, out var d) ? d : null;

    // ───────────────────────────── security log ──

    public static string SecurityEventLabel(string kind) => kind switch
    {
        "login" => Loc.Get("SecurityEvent_Login"),
        "login_failed" => Loc.Get("SecurityEvent_LoginFailed"),
        "logout" => Loc.Get("SecurityEvent_Logout"),
        "device_paired" => Loc.Get("SecurityEvent_DevicePaired"),
        "device_revoked" => Loc.Get("SecurityEvent_DeviceRevoked"),
        "password_changed" => Loc.Get("SecurityEvent_PasswordChanged"),
        "totp_enabled" => Loc.Get("SecurityEvent_TotpEnabled"),
        "totp_disabled" => Loc.Get("SecurityEvent_TotpDisabled"),
        "passkey_added" => Loc.Get("SecurityEvent_PasskeyAdded"),
        "passkey_removed" => Loc.Get("SecurityEvent_PasskeyRemoved"),
        "mailbox_added" => Loc.Get("SecurityEvent_MailboxAdded"),
        "mailbox_removed" => Loc.Get("SecurityEvent_MailboxRemoved"),
        "export" => Loc.Get("SecurityEvent_Export"),
        "vault_access" => Loc.Get("SecurityEvent_VaultAccess"),
        "encryption_enabled" => Loc.Get("SecurityEvent_EncryptionEnabled"),
        "encryption_disabled" => Loc.Get("SecurityEvent_EncryptionDisabled"),
        "password_recovered" => Loc.Get("SecurityEvent_PasswordRecovered"),
        "recovery_failed" => Loc.Get("SecurityEvent_RecoveryFailed"),
        _ => Loc.Get("SecurityEvent_Other"),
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
