using System.Text;
using System.Text.RegularExpressions;
using Postern.Core.Models;

namespace Postern.Core.Compose;

/// <summary>Address parsing and mailto: links, ported from packages/core/src/util/address.ts and mailto.ts.</summary>
public static partial class Addresses
{
    [GeneratedRegex(@"^[^\s@<>(),;:""\[\]]+@[^\s@<>(),;:""\[\]]+\.[^\s@<>(),;:""\[\]]+$")] private static partial Regex EmailRe();
    [GeneratedRegex(@"^(.*)<([^<>]+)>\s*$", RegexOptions.Singleline)] private static partial Regex Angle();
    [GeneratedRegex(@"[\"",;:<>@()\[\]\\]")] private static partial Regex NeedsQuotes();

    public static bool IsValidEmail(string email) => EmailRe().IsMatch(email.Trim());

    public static string Format(Address a)
    {
        if (string.IsNullOrEmpty(a.Name) || a.Name == a.Email) return a.Email;
        var name = NeedsQuotes().IsMatch(a.Name) ? "\"" + a.Name.Replace("\\", "\\\\", StringComparison.Ordinal).Replace("\"", "\\\"", StringComparison.Ordinal) + "\"" : a.Name;
        return $"{name} <{a.Email}>";
    }

    public static Address? Parse(string input)
    {
        var s = input.Trim();
        if (s.Length == 0) return null;
        if (Angle().Match(s) is { Success: true } m)
        {
            var email = m.Groups[2].Value.Trim();
            if (!IsValidEmail(email)) return null;
            var name = m.Groups[1].Value.Trim();
            if (name.Length >= 2 && name[0] == '"' && name[^1] == '"') name = Regex.Replace(name[1..^1], @"\\([""\\])", "$1");
            return name.Length > 0 ? new Address { Name = name, Email = email } : new Address { Email = email };
        }
        var bare = s.StartsWith("mailto:", StringComparison.OrdinalIgnoreCase) ? s[7..] : s;
        return IsValidEmail(bare) ? new Address { Email = bare } : null;
    }

    /// <summary>Splits on commas, semicolons and newlines, respecting quotes and angle brackets.</summary>
    public static List<string> SplitList(string input)
    {
        var o = new List<string>();
        var cur = new StringBuilder();
        var inQuote = false;
        var depth = 0;
        for (var i = 0; i < input.Length; i++)
        {
            var ch = input[i];
            if (ch == '"' && (i == 0 || input[i - 1] != '\\')) inQuote = !inQuote;
            else if (!inQuote && ch == '<') depth++;
            else if (!inQuote && ch == '>') depth = Math.Max(0, depth - 1);
            if (!inQuote && depth == 0 && ch is ',' or ';' or '\n')
            {
                if (cur.ToString().Trim().Length > 0) o.Add(cur.ToString().Trim());
                cur.Clear();
                continue;
            }
            cur.Append(ch);
        }
        if (cur.ToString().Trim().Length > 0) o.Add(cur.ToString().Trim());
        return o;
    }

    public static (List<Address> Valid, List<string> Invalid) ParseList(string input)
    {
        var valid = new List<Address>();
        var invalid = new List<string>();
        foreach (var part in SplitList(input))
        {
            if (Parse(part) is { } a) valid.Add(a);
            else invalid.Add(part);
        }
        return (valid, invalid);
    }

    public static List<Address> Dedupe(IEnumerable<Address> list)
    {
        var seen = new HashSet<string>(StringComparer.OrdinalIgnoreCase);
        return list.Where(a => seen.Add(a.Email)).ToList();
    }

    // A '+' in an address is part of the address (a+tag@example.com); RFC 6068 has no '+'-as-space.
    // The web's mailto.ts turns every '+' into a space, which breaks such addresses; here only
    // subject and body read '+' as a space (what some pages write).
    private static string Decode(string s, bool plusIsSpace = false)
    {
        try
        {
            return Uri.UnescapeDataString(plusIsSpace ? s.Replace("+", "%20", StringComparison.Ordinal) : s);
        }
        catch (UriFormatException)
        {
            return s;
        }
    }

    public sealed record MailtoParts(List<Address> To, List<Address> Cc, List<Address> Bcc, string Subject, string Body, string? InReplyTo);

    /// <summary>mailto:a@b?cc=…&amp;subject=…&amp;body=… (RFC 6068), as the web's parseMailto.</summary>
    public static MailtoParts? ParseMailto(string url)
    {
        var t = url.Trim();
        if (!t.StartsWith("mailto:", StringComparison.OrdinalIgnoreCase)) return null;
        var rest = t[7..];
        var q = rest.IndexOf('?');
        var path = q >= 0 ? rest[..q] : rest;
        var query = q >= 0 ? rest[(q + 1)..] : "";
        var to = new List<Address>();
        var cc = new List<Address>();
        var bcc = new List<Address>();
        string subject = "", body = "";
        string? inReplyTo = null;
        if (path.Length > 0) to.AddRange(ParseList(Decode(path)).Valid);
        foreach (var pair in query.Split('&'))
        {
            if (pair.Length == 0) continue;
            var eq = pair.IndexOf('=');
            var key = Decode(eq >= 0 ? pair[..eq] : pair).ToLowerInvariant();
            var raw = eq >= 0 ? pair[(eq + 1)..] : "";
            var value = Decode(raw, key is "subject" or "body");
            switch (key)
            {
                case "to": to.AddRange(ParseList(value).Valid); break;
                case "cc": cc.AddRange(ParseList(value).Valid); break;
                case "bcc": bcc.AddRange(ParseList(value).Valid); break;
                case "subject": subject = value; break;
                case "body": body = value.Replace("\r\n", "\n", StringComparison.Ordinal); break;
                case "in-reply-to": inReplyTo = value; break;
            }
        }
        return new MailtoParts(to, cc, bcc, subject, body, inReplyTo);
    }
}
