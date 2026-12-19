using System.Text.Json.Nodes;

namespace Postern.Core.State;

/// <summary>
/// Whether a sender is a VIP, as far as this window has asked (PosternKit MailStore.senderVIP). A
/// conversation's IsVip only says one of its people is a VIP; the per-message menu needs the
/// sender's own flag.
/// </summary>
public sealed class SenderVips
{
    private readonly Dictionary<string, bool> _known = new(StringComparer.OrdinalIgnoreCase);

    /// <summary>The sender's own flag; null until it was looked up.</summary>
    public bool? Get(string email) => _known.TryGetValue(email, out var v) ? v : null;

    public bool Has(string email) => _known.ContainsKey(email);

    public void Note(string email, bool vip)
    {
        if (email.Length > 0) _known[email] = vip;
    }

    /// <summary>Notes the flag from a GET /contacts?q= answer: the contact with that address, or not a VIP.</summary>
    public void NoteFromContacts(string email, JsonNode? answer)
    {
        var vip = false;
        if (answer?["contacts"] is JsonArray contacts)
            foreach (var c in contacts)
                if (c?["emails"] is JsonArray emails && emails.Any(e => string.Equals(e?.GetValue<string>(), email, StringComparison.OrdinalIgnoreCase)))
                {
                    vip = c["vip"]?.GetValue<bool>() == true;
                    break;
                }
        Note(email, vip);
    }

    /// <summary>What the menu shows: the sender's own flag, or (not looked up yet) the conversation's when the sender is its only person.</summary>
    public bool Shown(string email, Models.ThreadSummary? thread) =>
        Get(email) ?? (thread is { IsVip: true, Participants.Count: 1 });
}
