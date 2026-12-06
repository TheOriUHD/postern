using System.Security.Cryptography;
using System.Text.Json.Nodes;
using System.Text.RegularExpressions;

namespace Postern.Core.Settings;

/// <summary>Field checks shared by the settings forms (web: core:util/address.ts and the settings pages).</summary>
public static partial class SettingsValidation
{
    [GeneratedRegex(@"^[^\s@<>(),;:""\[\]]+@[^\s@<>(),;:""\[\]]+\.[^\s@<>(),;:""\[\]]+$")]
    private static partial Regex EmailRe();

    public static bool IsValidEmail(string? email) => email is not null && EmailRe().IsMatch(email.Trim());

    /// <summary>Addresses typed in one line, separated by commas, semicolons or spaces.</summary>
    public static List<string> SplitAddresses(string text) =>
        [.. text.Split([',', ';', ' ', '\t', '\r', '\n'], StringSplitOptions.RemoveEmptyEntries)];

    /// <summary>The error for a recipient list (rule queue "Change recipient"), or null when it is fine.</summary>
    public static string? RecipientsProblem(IReadOnlyList<string> to)
    {
        if (to.Count == 0) return "Add at least one address.";
        var bad = to.FirstOrDefault(x => !IsValidEmail(x));
        return bad is null ? null : $"“{bad}” isn't an email address.";
    }

    /// <summary>"HH:MM" with valid hours and minutes.</summary>
    public static bool IsTime(string? s) =>
        s is { Length: 5 } && s[2] == ':' && int.TryParse(s[..2], out var h) && int.TryParse(s[3..], out var m) && h is >= 0 and < 24 && m is >= 0 and < 60;

    /// <summary>A new password the Hub accepts: at least 10 characters.</summary>
    public static bool IsPasswordLongEnough(string? s) => (s ?? "").Length >= 10;

    /// <summary>A TOTP code typed with or without spaces: six digits.</summary>
    public static string? TotpCode(string? typed)
    {
        var c = new string((typed ?? "").Where(ch => !char.IsWhiteSpace(ch)).ToArray());
        return c.Length == 6 && c.All(char.IsAsciiDigit) ? c : null;
    }

    /// <summary>A template shortcut as stored: no leading ';', no spaces.</summary>
    public static string TemplateShortcut(string typed) => new string(typed.Where(c => !char.IsWhiteSpace(c)).ToArray()).TrimStart(';');

    /// <summary>A hex colour "#rrggbb" (lowercase), or null.</summary>
    public static string? HexColor(string? s)
    {
        var t = (s ?? "").Trim().TrimStart('#');
        if (t.Length == 3) t = string.Concat(t.Select(c => $"{c}{c}"));
        return t.Length == 6 && t.All(char.IsAsciiHexDigit) ? "#" + t.ToLowerInvariant() : null;
    }
}

/// <summary>Client-generated ids for creates (core:util/id.ts): "tag_" + lowercase ULID, so a retried create is idempotent.</summary>
public static class ClientIds
{
    private const string B32 = "0123456789abcdefghjkmnpqrstvwxyz";
    private static readonly Lock Gate = new();
    private static long _lastTime = -1;
    private static int[] _lastRandom = [];

    public static readonly IReadOnlyDictionary<string, string> Prefix = new Dictionary<string, string>
    {
        ["identity"] = "idn", ["space"] = "spc", ["tag"] = "tag", ["rule"] = "rul", ["split"] = "spl", ["template"] = "tpl", ["draft"] = "drf",
    };

    public static string New(string kind, DateTimeOffset? now = null) => (Prefix.TryGetValue(kind, out var p) ? p : kind) + "_" + Ulid(now);

    /// <summary>Lowercase ULID (10 time + 16 random characters), monotonic within a millisecond.</summary>
    public static string Ulid(DateTimeOffset? now = null)
    {
        lock (Gate)
        {
            var time = Math.Max(0, (now ?? DateTimeOffset.UtcNow).ToUnixTimeMilliseconds());
            int[] random;
            if (time <= _lastTime && _lastRandom.Length == 16)
            {
                time = _lastTime;
                random = [.. _lastRandom];
                var i = 15;
                while (i >= 0 && random[i] == 31) random[i--] = 0;
                if (i >= 0) random[i]++;
            }
            else
            {
                random = [.. RandomNumberGenerator.GetBytes(16).Select(b => b & 31)];
            }
            _lastTime = time;
            _lastRandom = random;
            var t = new char[10];
            for (var i = 9; i >= 0; i--)
            {
                t[i] = B32[(int)(time % 32)];
                time /= 32;
            }
            return new string(t) + string.Concat(random.Select(v => B32[v]));
        }
    }
}

/// <summary>Settings → Senders (web: features/settings/senderModel.ts).</summary>
public static class SenderModel
{
    public static readonly string[] Filters = ["all", "vip", "blocked", "images", "screened"];

    /// <summary>The Screener decision: "allow", "block" or null.</summary>
    public static string? ScreenDecision(JsonObject s) => RuleModel.Str(s, "screening") switch
    {
        "allowed" => "allow",
        "blocked" => "block",
        _ => null,
    };

    public static bool HasSetting(JsonObject s) =>
        RuleModel.Bool(s, "vip", false) || RuleModel.Bool(s, "blocked", false) || RuleModel.Bool(s, "allowImages", false) || ScreenDecision(s) is not null;

    public static bool MatchesFilter(JsonObject s, string filter) => filter switch
    {
        "vip" => RuleModel.Bool(s, "vip", false),
        "blocked" => RuleModel.Bool(s, "blocked", false),
        "images" => RuleModel.Bool(s, "allowImages", false),
        "screened" => ScreenDecision(s) is not null,
        _ => true,
    };

    /// <summary>Every word of the query appears in the address.</summary>
    public static bool MatchesQuery(JsonObject s, string query)
    {
        var email = RuleModel.Str(s, "email").ToLowerInvariant();
        return query.ToLowerInvariant().Split(' ', StringSplitOptions.RemoveEmptyEntries).All(email.Contains);
    }

    /// <summary>The rows to show, by address; `keep` holds senders changed on this visit (they stay after their last setting is cleared).</summary>
    public static List<JsonObject> Visible(IEnumerable<JsonObject> all, string query = "", string filter = "all", IReadOnlySet<string>? keep = null) =>
        [.. all.Where(s => (HasSetting(s) || (keep?.Contains(RuleModel.Str(s, "id")) ?? false)) && MatchesFilter(s, filter) && MatchesQuery(s, query))
            .OrderBy(s => RuleModel.Str(s, "email"), StringComparer.OrdinalIgnoreCase).ThenBy(s => RuleModel.Str(s, "id"), StringComparer.Ordinal)];

    public static Dictionary<string, int> Counts(IEnumerable<JsonObject> all)
    {
        var n = Filters.ToDictionary(f => f, _ => 0);
        foreach (var s in all.Where(HasSetting))
        {
            n["all"]++;
            if (RuleModel.Bool(s, "vip", false)) n["vip"]++;
            if (RuleModel.Bool(s, "blocked", false)) n["blocked"]++;
            if (RuleModel.Bool(s, "allowImages", false)) n["images"]++;
            if (ScreenDecision(s) is not null) n["screened"]++;
        }
        return n;
    }

    /// <summary>A change on the Senders page: kind vip|blocked|images with On, or screen with Decision allow|block.</summary>
    public sealed record Change(string Kind, bool On = false, string? Decision = null);

    public static string Message(Change c, string email) => (c.Kind switch
    {
        "vip" => c.On ? "{email} is now a VIP" : "{email} is no longer a VIP",
        "blocked" => c.On ? "Blocked {email}. Their mail goes to Spam from now on." : "Unblocked {email}. Their mail comes to your Inbox again.",
        "images" => c.On ? "Images from {email} are always shown" : "Images from {email} are no longer shown by themselves",
        _ => c.Decision == "allow" ? "{email} can reach your Inbox" : "{email} is screened out",
    }).Replace("{email}", email, StringComparison.Ordinal);

    /// <summary>The change that takes `c` back, for the sender as it was before.</summary>
    public static Change? Inverse(Change c, JsonObject before)
    {
        switch (c.Kind)
        {
            case "vip": return new("vip", RuleModel.Bool(before, "vip", false));
            case "blocked": return new("blocked", RuleModel.Bool(before, "blocked", false));
            case "images": return new("images", RuleModel.Bool(before, "allowImages", false));
            default:
                var was = ScreenDecision(before);
                if (was is not null && was != c.Decision) return new("screen", Decision: was);
                return c.Decision == "block" ? new("screen", Decision: "allow") : null;
        }
    }

    /// <summary>"Clear" on a row: everything that can be switched off.</summary>
    public static List<Change> Clear(JsonObject s)
    {
        var o = new List<Change>();
        if (RuleModel.Bool(s, "vip", false)) o.Add(new("vip", false));
        if (RuleModel.Bool(s, "blocked", false)) o.Add(new("blocked", false));
        if (RuleModel.Bool(s, "allowImages", false)) o.Add(new("images", false));
        return o;
    }

    /// <summary>The sender as it is after the change (shown at once; the Hub confirms through the change feed).</summary>
    public static void Apply(JsonObject s, Change c)
    {
        switch (c.Kind)
        {
            case "vip": s["vip"] = c.On; break;
            case "blocked": s["blocked"] = c.On; break;
            case "images": s["allowImages"] = c.On; break;
            default: s["screening"] = c.Decision == "allow" ? "allowed" : "blocked"; break;
        }
    }
}

/// <summary>Notifications → Alerts about rules: the write-only secrets and what a Save sends (web: RulePages.tsx ChannelCard).</summary>
public sealed record ChannelDraft(bool Enabled, string Server, string Topic, string Secret, bool ClearSecret);

public static class AlertChannelModel
{
    public static readonly string[] Kinds = ["ntfy", "discord", "gotify"];

    public static string Name(string kind) => kind switch { "ntfy" => "ntfy", "discord" => "Discord", _ => "Gotify" };

    public static ChannelDraft Draft(JsonObject channels, string kind)
    {
        var c = channels[kind] as JsonObject;
        return new(RuleModel.Bool(c, "enabled", false), kind == "discord" ? "" : RuleModel.Str(c, "server"), kind == "ntfy" ? RuleModel.Str(c, "topic") : "", "", false);
    }

    public static bool SecretConfigured(JsonObject channels, string kind) =>
        RuleModel.Bool(channels[kind], kind == "discord" ? "webhookConfigured" : "tokenConfigured", false);

    /// <summary>AlertChannelsInput for one channel; an absent secret keeps the saved one, "" removes it.</summary>
    public static JsonObject Input(string kind, ChannelDraft d)
    {
        string? secret = d.ClearSecret ? "" : (d.Secret.Trim().Length > 0 ? d.Secret.Trim() : null);
        var o = new JsonObject { ["enabled"] = d.Enabled };
        if (kind != "discord") o["server"] = d.Server.Trim();
        if (kind == "ntfy") o["topic"] = d.Topic.Trim();
        if (secret is not null) o[kind == "discord" ? "webhookUrl" : "token"] = secret;
        return new JsonObject { [kind] = o };
    }

    public static bool Dirty(ChannelDraft now, ChannelDraft saved) =>
        now.Enabled != saved.Enabled || now.Server != saved.Server || now.Topic != saved.Topic || now.Secret.Length > 0 || now.ClearSecret;
}
