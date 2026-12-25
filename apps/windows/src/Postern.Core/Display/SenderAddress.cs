namespace Postern.Core.Display;

/// <summary>An address cut around the part that says who owns it, which the apps emphasise.</summary>
public readonly record struct AddressParts(string Before, string Domain, string After);

public static class SenderAddress
{
    /// <summary>
    /// "service@dhl.paket-status.x7kqz2.top" with senderDomain "x7kqz2.top" →
    /// ("service@dhl.paket-status.", "x7kqz2.top", ""). Without a usable domain the whole address is Before.
    /// </summary>
    public static AddressParts Split(string email, string? senderDomain)
    {
        var at = email.LastIndexOf('@');
        if (at < 0 || string.IsNullOrWhiteSpace(senderDomain)) return new(email, "", "");
        var host = email[(at + 1)..];
        var trimmed = host.TrimEnd('.');
        if (!trimmed.EndsWith(senderDomain, StringComparison.OrdinalIgnoreCase)) return new(email, "", "");
        var start = trimmed.Length - senderDomain.Length;
        if (start > 0 && trimmed[start - 1] != '.') return new(email, "", "");
        return new(email[..(at + 1 + start)], host.Substring(start, senderDomain.Length), host[(start + senderDomain.Length)..]);
    }
}
