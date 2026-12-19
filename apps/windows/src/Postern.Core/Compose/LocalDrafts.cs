using System.Text.Json;
using System.Text.Json.Nodes;
using Postern.Core.Localization;

namespace Postern.Core.Compose;

/// <summary>Where <see cref="LocalDrafts"/> keeps its copies: a folder (the app) or memory (tests).</summary>
public interface IDraftCopyStore
{
    IReadOnlyList<string> Keys();
    string? Get(string key);
    /// <summary>Throws (IOException, or anything else) when the copy can't be stored.</summary>
    void Set(string key, string value);
    void Remove(string key);
}

/// <summary>One file per copy in a folder of its own (%LOCALAPPDATA%\Postern\compose-drafts).</summary>
public sealed class FolderDraftCopyStore(string folder) : IDraftCopyStore
{
    public string Folder { get; } = folder;

    private string PathOf(string key) => Path.Combine(Folder, Uri.EscapeDataString(key) + ".json");

    public IReadOnlyList<string> Keys()
    {
        try
        {
            if (!Directory.Exists(Folder)) return [];
            return Directory.GetFiles(Folder, "*.json").Select(f => Uri.UnescapeDataString(Path.GetFileNameWithoutExtension(f))).ToList();
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            return [];
        }
    }

    public string? Get(string key)
    {
        try
        {
            var p = PathOf(key);
            return File.Exists(p) ? File.ReadAllText(p) : null;
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            return null;
        }
    }

    public void Set(string key, string value)
    {
        Directory.CreateDirectory(Folder);
        var p = PathOf(key);
        // Written whole or not at all: a crash in the middle of a write must not cost the last good copy.
        var tmp = p + ".tmp";
        File.WriteAllText(tmp, value);
        File.Move(tmp, p, overwrite: true);
    }

    public void Remove(string key)
    {
        try
        {
            File.Delete(PathOf(key));
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            // nothing to do
        }
    }
}

/// <summary>In memory: tests, and a stand-in when no folder can be used.</summary>
public sealed class MemoryDraftCopyStore : IDraftCopyStore
{
    private readonly Dictionary<string, string> _data = [];

    /// <summary>Tests: writes longer than this fail, like a full disk.</summary>
    public int Limit { get; set; } = int.MaxValue;

    public IReadOnlyList<string> Keys() => _data.Keys.ToList();

    public string? Get(string key) => _data.GetValueOrDefault(key);

    public void Set(string key, string value)
    {
        if (value.Length > Limit) throw new IOException(Loc.Get("Disk_Full"));
        _data[key] = value;
    }

    public void Remove(string key) => _data.Remove(key);
}

/// <summary>
/// The copy of an unsaved message that this computer keeps until the server has confirmed the
/// save (port of apps/web/src/features/compose/localDrafts.ts). It is written while typing, so a
/// crash, a power cut or a failed save never costs the text: the next start opens it again.
///
/// A copy is JSON with the web's fields: v (1), id (the draft's id on the server, or the one this
/// window uses until its first save), userId (whose text it is: a copy is only ever offered back
/// to the same person), at (ms, set on write), onServer, base (updatedAt of the server version
/// the text is based on), threadId, prefill {mode, messageId}, fields {identityId, to, cc, bcc,
/// subject, attachments, replyMode, inReplyToMessageId, forwardOfMessageId,
/// includeOriginalAttachments, inReplyToHeader, referencesHeader}, body (inline pictures as cid:),
/// signature, signatureRemoved, quote, quoteDropped, showCc, touched, followUp {at, label}.
/// </summary>
public sealed class LocalDrafts(IDraftCopyStore? store, Func<DateTimeOffset>? now = null)
{
    public const string Prefix = "mc-compose-draft:";

    /// <summary>Copies older than this are thrown away unseen.</summary>
    public static readonly TimeSpan MaxAge = TimeSpan.FromDays(30);

    private readonly Func<DateTimeOffset> _now = now ?? (() => DateTimeOffset.UtcNow);

    private long NowMs => _now().ToUnixTimeMilliseconds();

    /// <summary>True when the copy is safely stored. Too big: tries again without the quoted original.</summary>
    public bool Write(JsonObject copy)
    {
        if (store is null || (string?)copy["id"] is not { Length: > 0 } id) return false;
        var stamped = (JsonObject)copy.DeepClone();
        stamped["at"] = NowMs;
        try
        {
            store.Set(Prefix + id, stamped.ToJsonString());
            return true;
        }
        catch (Exception)
        {
            // disk full, folder not writable
        }
        if ((string?)stamped["quote"] is not { Length: > 0 }) return false;
        stamped["quote"] = "";
        stamped["quoteDropped"] = true;
        try
        {
            store.Set(Prefix + id, stamped.ToJsonString());
            return true;
        }
        catch (Exception)
        {
            return false;
        }
    }

    public void Remove(string? id)
    {
        if (id is null) return;
        try
        {
            store?.Remove(Prefix + id);
        }
        catch (Exception)
        {
            // nothing to do
        }
    }

    public JsonObject? Get(string id, string userId)
    {
        var copy = Read(Prefix + id);
        return copy is not null && (string?)copy["userId"] == userId ? copy : null;
    }

    /// <summary>This person's copies, oldest first. Copies that are too old, or unreadable, are removed.</summary>
    public List<JsonObject> List(string userId)
    {
        var out_ = new List<(long At, JsonObject Copy)>();
        foreach (var key in OwnKeys())
        {
            var copy = Read(key);
            if (copy is null)
            {
                Drop(key);
                continue;
            }
            var at = At(copy);
            if (NowMs - at > (long)MaxAge.TotalMilliseconds)
            {
                Drop(key);
                continue;
            }
            if ((string?)copy["userId"] == userId) out_.Add((at, copy));
        }
        return out_.OrderBy(x => x.At).Select(x => x.Copy).ToList();
    }

    /// <summary>Remove every copy, or every copy that is not this person's.</summary>
    public void Clear(string? keepUserId = null)
    {
        foreach (var key in OwnKeys())
        {
            if (keepUserId is not null && (string?)Read(key)?["userId"] == keepUserId) continue;
            Drop(key);
        }
    }

    private static long At(JsonObject copy) => copy["at"] is JsonValue v && v.TryGetValue<long>(out var n) ? n : 0;

    private IEnumerable<string> OwnKeys()
    {
        if (store is null) return [];
        try
        {
            return store.Keys().Where(k => k.StartsWith(Prefix, StringComparison.Ordinal)).ToList();
        }
        catch (Exception)
        {
            return [];
        }
    }

    private JsonObject? Read(string key)
    {
        try
        {
            var raw = store?.Get(key);
            if (string.IsNullOrEmpty(raw)) return null;
            if (JsonNode.Parse(raw) is not JsonObject copy) return null;
            if (copy["v"] is not JsonValue v || !v.TryGetValue<int>(out var ver) || ver != 1) return null;
            if ((string?)(copy["id"] as JsonValue) is null || (copy["userId"] as JsonValue)?.TryGetValue<string>(out _) != true) return null;
            if ((copy["body"] as JsonValue)?.TryGetValue<string>(out _) != true || copy["fields"] is not JsonObject) return null;
            return copy;
        }
        catch (Exception e) when (e is JsonException or InvalidOperationException or FormatException)
        {
            return null;
        }
    }

    private void Drop(string key)
    {
        try
        {
            store?.Remove(key);
        }
        catch (Exception)
        {
            // nothing to do
        }
    }
}
