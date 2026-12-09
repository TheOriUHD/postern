using System.Text;
using System.Text.RegularExpressions;
using Postern.Core.Models;

namespace Postern.Core.Compose;

/// <summary>Address parsing and mailto: links, ported from packages/core/src/util/address.ts and mailto.ts.</summary>
public static partial class Addresses
{
    [GeneratedRegex(@"^[^\s@<>(),;:""\[\]]+@[^\s@<>(),;:""\[\]]+\.[^\s@<>(),;:""\[\]]+$")] private static partial Regex EmailRe();
    // The closing bracket is sometimes left behind when copying.
    [GeneratedRegex(@"^(.*)<([^<>]*)>?$", RegexOptions.Singleline)] private static partial Regex Angle();
    // Spaces of every kind, and the invisible characters web pages and chats put around an address.
    private const string Pad = @"\s\u00a0\u200b-\u200f\u2060\ufeff\u202a-\u202e,;";
    [GeneratedRegex("^[" + Pad + "]+|[" + Pad + "]+$")] private static partial Regex PadEnds();
    [GeneratedRegex("[" + Pad + "]+")] private static partial Regex PadRun();
    [GeneratedRegex(@"^[\p{L}'\u2019. -]+$")] private static partial Regex NameOnly();
    [GeneratedRegex(@"[\"",;:<>@()\[\]\\]")] private static partial Regex NeedsQuotes();

    public static bool IsValidEmail(string email) => EmailRe().IsMatch(email.Trim());

    public static string Format(Address a)
    {
        if (string.IsNullOrEmpty(a.Name) || a.Name == a.Email) return a.Email;
        var name = NeedsQuotes().IsMatch(a.Name) ? "\"" + a.Name.Replace("\\", "\\\\", StringComparison.Ordinal).Replace("\"", "\\\"", StringComparison.Ordinal) + "\"" : a.Name;
        return $"{name} <{a.Email}>";
    }

    /// <summary>Pasted text without the invisible characters and separators around it.</summary>
    public static string Trim(string s) => PadEnds().Replace(s, "");

    private static string CleanEmail(string raw)
    {
        var s = Trim(Trim(raw).Trim('"', '\'', '<', '>', '(', ')', '[', ']'));
        if (s.StartsWith("mailto:", StringComparison.OrdinalIgnoreCase)) s = Decode(s[7..].Split('?')[0]);
        // A full stop picked up from the end of a sentence.
        if (s.Contains('@')) s = s.TrimEnd('.');
        return Trim(s);
    }

    /// <summary>One address: <c>Name &lt;a@b.c&gt;</c>, <c>a@b.c</c>, <c>&lt;a@b.c&gt;</c> or a mailto: link.</summary>
    public static Address? Parse(string input)
    {
        var s = Trim(input);
        if (s.Length == 0) return null;
        if (Angle().Match(s) is { Success: true } m)
        {
            var email = CleanEmail(m.Groups[2].Value);
            if (!IsValidEmail(email)) return null;
            var name = Trim(m.Groups[1].Value);
            if (name.Length >= 2 && name[0] == '"' && name[^1] == '"') name = Regex.Replace(name[1..^1], @"\\([""\\])", "$1");
            else if (name.Length >= 2 && name[0] == '\'' && name[^1] == '\'') name = name[1..^1];
            return name.Length > 0 && !name.Equals(email, StringComparison.OrdinalIgnoreCase) ? new Address { Name = name, Email = email } : new Address { Email = email };
        }
        var bare = CleanEmail(s);
        return IsValidEmail(bare) ? new Address { Email = bare } : null;
    }

    // Another address before the next separator (a quoted name may hold commas of its own).
    private static readonly Regex MoreAddress = new("""\G(?:"[^"]*"|[^,;\n\r"])*?@""");

    // A bare address in front of "Name <a@b.c>".
    private static readonly Regex LeadingAddress = new("""^\s*([^\s"<>,;]+@[^\s"<>,;]+)\s+(?=\S)""");

    /// <summary>
    /// Splits on commas, semicolons and newlines, respecting quotes and angle brackets, and where
    /// two addresses stand side by side with only a space between them.
    /// </summary>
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
            else if (!inQuote && ch == '<')
            {
                if (depth == 0 && LeadingAddress.Match(cur.ToString()) is { Success: true } first)
                {
                    o.Add(first.Groups[1].Value);
                    cur.Remove(0, first.Length);
                }
                depth++;
            }
            else if (!inQuote && ch == '>')
            {
                depth = Math.Max(0, depth - 1);
                if (depth == 0 && MoreAddress.IsMatch(input, i + 1))
                {
                    cur.Append(ch);
                    if (Trim(cur.ToString()) is { Length: > 0 } done) o.Add(done);
                    cur.Clear();
                    continue;
                }
            }
            if (!inQuote && depth == 0 && ch is ',' or ';' or '\n' or '\r')
            {
                if (Trim(cur.ToString()) is { Length: > 0 } piece) o.Add(piece);
                cur.Clear();
                continue;
            }
            cur.Append(ch);
        }
        if (Trim(cur.ToString()) is { Length: > 0 } last) o.Add(last);
        return o;
    }

    /// <summary>
    /// Every address in what was typed or pasted: one, or a list split by commas, semicolons,
    /// lines or spaces. What is no address comes back in Invalid, so the field can mark it.
    /// </summary>
    public static (List<Address> Valid, List<string> Invalid) ParseList(string input)
    {
        // "Doe, Jane <jane@x.test>", as some mail programs copy it: the first comma is part of the name.
        var pieces = new List<string>();
        string? surname = null;
        foreach (var piece in SplitList(input))
        {
            if (NameOnly().IsMatch(piece))
            {
                if (surname is not null) pieces.Add(surname);
                surname = piece;
                continue;
            }
            var open = piece.IndexOf('<');
            if (surname is null) pieces.Add(piece);
            else if (open > 0) pieces.Add($"\"{surname}, {Trim(piece[..open])}\" {piece[open..]}");
            else pieces.AddRange([surname, piece]);
            surname = null;
        }
        if (surname is not null) pieces.Add(surname);

        var valid = new List<Address>();
        var invalid = new List<string>();
        foreach (var piece in pieces)
        {
            var words = piece.Contains('<') ? [] : PadRun().Split(piece).Select(CleanEmail).Where(w => w.Length > 0).ToList();
            if (words.Count > 1 && words.All(IsValidEmail)) valid.AddRange(words.Select(w => new Address { Email = w }));
            else if (Parse(piece) is { } a) valid.Add(a);
            else invalid.Add(piece);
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
