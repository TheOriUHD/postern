using System.Globalization;
using System.Net;
using System.Text;
using System.Text.RegularExpressions;
using Postern.Core.Models;

namespace Postern.Core.Compose;

/// <summary>What a template's placeholders are filled from: the first To recipient, the sending identity, the clock and the app language.</summary>
/// <param name="To">The first To recipient (its name from the address book when known), or null.</param>
/// <param name="Identity">The sending identity's name and address, or null.</param>
/// <param name="Now">Local time.</param>
/// <param name="Lang">"en" or "de".</param>
public sealed record PlaceholderContext(Address? To, Address? Identity, DateTime Now, string Lang);

/// <summary>
/// Template placeholders (protocol TEMPLATE_PLACEHOLDERS; shared test vectors in
/// packages/protocol/testdata/template-placeholders.json): {first name}, {Vorname}, {my email},
/// {date}, {cursor}… filled in on this device when a template is inserted. Case, spaces, "_" and
/// "-" in the key don't matter; unknown keys and keys without a value stay as written.
/// </summary>
public static partial class TemplatePlaceholders
{
    /// <summary>The placeholders, by protocol name, with every key that means it (normalized).</summary>
    public static readonly IReadOnlyDictionary<string, string[]> Keys = new Dictionary<string, string[]>
    {
        ["firstName"] = ["first name", "vorname"],
        ["lastName"] = ["last name", "nachname"],
        ["name"] = ["name", "full name", "vollständiger name"],
        ["email"] = ["email", "e-mail", "e-mail-adresse"],
        ["myName"] = ["my name", "mein name"],
        ["myFirstName"] = ["my first name", "mein vorname"],
        ["myEmail"] = ["my email", "meine e-mail", "meine email"],
        ["date"] = ["date", "datum"],
        ["weekday"] = ["weekday", "day", "wochentag", "tag"],
        ["time"] = ["time", "uhrzeit", "zeit"],
        ["cursor"] = ["cursor"],
    };

    /// <summary>The order of the editor's "Insert placeholder" menu.</summary>
    public static readonly string[] MenuOrder = ["firstName", "lastName", "name", "email", "myName", "myFirstName", "myEmail", "date", "weekday", "time", "cursor"];

    private static readonly Dictionary<string, string> ByKey = Keys
        .SelectMany(kv => kv.Value.Select(k => (Key: Normalize(k), Name: kv.Key)))
        .DistinctBy(x => x.Key)
        .ToDictionary(x => x.Key, x => x.Name);

    [GeneratedRegex(@"\{\{([^{}\r\n]{1,40})\}\}|\{([^{}\r\n]{1,40})\}")]
    private static partial Regex Placeholder();

    [GeneratedRegex(@"^(\p{L}+)[._](\p{L}+)$")]
    private static partial Regex LocalPart();

    /// <summary>The "Insert placeholder" menu row: "First name {first name}" ("Vorname {Vorname}" in German).</summary>
    public static (string Label, string Token) MenuItem(string name)
    {
        var key = "Placeholder_" + name;
        return (Localization.Loc.Get(key), Localization.Loc.Get(key + "_Token"));
    }

    /// <summary>Lower-case, without spaces, "_" and "-".</summary>
    public static string Normalize(string key)
    {
        var sb = new StringBuilder(key.Length);
        foreach (var c in key.ToLowerInvariant())
            if (!char.IsWhiteSpace(c) && c != '_' && c != '-') sb.Append(c);
        return sb.ToString();
    }

    /// <summary>The protocol name of a typed key ("First_Name" → "firstName"), or null.</summary>
    public static string? NameOf(string key) => ByKey.GetValueOrDefault(Normalize(key));

    /// <summary>
    /// Fills the placeholders of <paramref name="text"/>. In HTML, values are escaped. {cursor} becomes
    /// <paramref name="cursorMarker"/> (the first one; the editor puts the caret there and removes it),
    /// or nothing.
    /// </summary>
    public static string Fill(string text, PlaceholderContext ctx, bool html, string? cursorMarker = null)
    {
        if (string.IsNullOrEmpty(text) || text.IndexOf('{') < 0) return text;
        var values = Values(ctx);
        var cursorUsed = false;
        return Placeholder().Replace(text, m =>
        {
            var raw = m.Groups[1].Success ? m.Groups[1].Value : m.Groups[2].Value;
            var key = html ? WebUtility.HtmlDecode(raw) : raw;
            if (NameOf(key) is not { } name) return m.Value;
            if (name == "cursor")
            {
                if (cursorMarker is null || cursorUsed) return "";
                cursorUsed = true;
                return cursorMarker;
            }
            if (!values.TryGetValue(name, out var v) || string.IsNullOrEmpty(v)) return m.Value;
            return html ? WebUtility.HtmlEncode(v) : v;
        });
    }

    /// <summary>The known values for a context (protocol names); unknown ones are absent.</summary>
    public static Dictionary<string, string> Values(PlaceholderContext ctx)
    {
        var v = new Dictionary<string, string>();
        if (ctx.To is { } to)
        {
            var (first, last, name) = PersonName(to.Name, to.Email, localPartFallback: true);
            if (first is not null) v["firstName"] = first;
            if (last is not null) v["lastName"] = last;
            if (name is not null) v["name"] = name;
            if (to.Email.Trim().Length > 0) v["email"] = to.Email.Trim();
        }
        if (ctx.Identity is { } me)
        {
            var (first, _, name) = PersonName(me.Name, me.Email, localPartFallback: false);
            if (name is not null) v["myName"] = name;
            if (first is not null) v["myFirstName"] = first;
            if (me.Email.Trim().Length > 0) v["myEmail"] = me.Email.Trim();
        }
        var de = ctx.Lang.StartsWith("de", StringComparison.OrdinalIgnoreCase);
        var culture = CultureInfo.GetCultureInfo(de ? "de-DE" : "en-US");
        v["date"] = ctx.Now.ToString(de ? "d. MMMM yyyy" : "MMMM d, yyyy", culture);
        v["weekday"] = ctx.Now.ToString("dddd", culture);
        v["time"] = de ? ctx.Now.ToString("HH:mm", culture) : ctx.Now.ToString("h:mm", culture) + (ctx.Now.Hour < 12 ? " AM" : " PM");
        return v;
    }

    /// <summary>First name, last name and full name of a display name (see the protocol rules); null = unknown.</summary>
    public static (string? First, string? Last, string? Name) PersonName(string? displayName, string email, bool localPartFallback)
    {
        var n = (displayName ?? "").Trim().Trim('"', '\'').Trim();
        if (n.Length == 0 || string.Equals(n, email.Trim(), StringComparison.OrdinalIgnoreCase))
        {
            if (!localPartFallback) return (null, null, null);
            var at = email.IndexOf('@');
            var local = at > 0 ? email[..at] : "";
            var m = LocalPart().Match(local);
            if (!m.Success) return (null, null, null);
            var f = Capitalize(m.Groups[1].Value);
            var l = Capitalize(m.Groups[2].Value);
            return (f, l, f + " " + l);
        }
        var comma = n.IndexOf(',');
        if (comma > 0)
        {
            var last = n[..comma].Trim();
            var first = n[(comma + 1)..].Trim();
            if (first.Length > 0 && last.Length > 0) return (first, last, first + " " + last);
        }
        var words = n.Split((char[]?)null, StringSplitOptions.RemoveEmptyEntries);
        return (words[0], words.Length >= 2 ? words[^1] : null, n);
    }

    private static string Capitalize(string s) => s.Length == 0 ? s : char.ToUpperInvariant(s[0]) + s[1..].ToLowerInvariant();
}
