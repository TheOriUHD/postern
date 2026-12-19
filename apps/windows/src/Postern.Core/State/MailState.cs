using System.Text.Json;
using Postern.Core.Json;
using Postern.Core.Models;

namespace Postern.Core.State;

/// <summary>What a batch of changes touched, so the UI refreshes only what it must.</summary>
public sealed record ChangeSummary
{
    /// <summary>Mailboxes, folders, spaces or tags changed: rebuild the navigation pane.</summary>
    public bool Navigation { get; init; }
    /// <summary>Thread or message changes, or an "invalidate threads": reload the visible list.</summary>
    public bool Threads { get; init; }
    /// <summary>Anything that moves unread counts.</summary>
    public bool Counts { get; init; }
    public IReadOnlySet<string> ThreadIds { get; init; } = new HashSet<string>();
    /// <summary>The device's session or user went away (a "device" delete for this device).</summary>
    public bool SignedOut { get; init; }
    /// <summary>Split inbox tabs were added, changed or removed: load them again.</summary>
    public bool Splits { get; init; }
    /// <summary>The account's settings changed (here or on another device): load them again.</summary>
    public bool Settings { get; init; }
}

/// <summary>
/// The control-plane state the navigation pane needs (mailboxes, folders, spaces, tags),
/// kept from /sync/bootstrap and the change feed (protocol Change, EntityPayloads). Thread
/// lists are not kept here; they are queried page by page from /threads.
/// </summary>
public sealed class MailState
{
    private readonly Dictionary<string, Mailbox> _mailboxes = [];
    private readonly Dictionary<string, Folder> _folders = [];
    private readonly Dictionary<string, Space> _spaces = [];
    private readonly Dictionary<string, Tag> _tags = [];

    public long Cursor { get; private set; }
    public HubInfo? Hub { get; private set; }
    public User? User { get; private set; }
    public string? DeviceId { get; private set; }

    public IReadOnlyList<Mailbox> Mailboxes => [.. _mailboxes.Values.OrderBy(m => m.SortOrder).ThenBy(m => m.Email, StringComparer.OrdinalIgnoreCase)];
    public IReadOnlyList<Space> Spaces => [.. _spaces.Values.OrderBy(s => s.SortOrder).ThenBy(s => s.Name, StringComparer.CurrentCultureIgnoreCase)];
    public IReadOnlyList<Tag> Tags => [.. _tags.Values.OrderBy(t => t.SortOrder).ThenBy(t => t.Name, StringComparer.CurrentCultureIgnoreCase)];

    public Mailbox? Mailbox(string id) => _mailboxes.GetValueOrDefault(id);
    public Folder? Folder(string id) => _folders.GetValueOrDefault(id);
    public IEnumerable<Folder> AllFolders => _folders.Values;
    public Tag? Tag(string id) => _tags.GetValueOrDefault(id);
    public Space? Space(string id) => _spaces.GetValueOrDefault(id);

    /// <summary>After the settings window changed the profile or the Hub's name.</summary>
    public void SetUser(User user) => User = user;
    public void SetHub(HubInfo hub) => Hub = hub;

    /// <summary>The visible folders of one mailbox: inbox first, then the other system folders, then the rest by path.</summary>
    public IReadOnlyList<Folder> FoldersOf(string mailboxId) => FoldersOf(mailboxId, includeHidden: false);

    /// <summary>The folders of one mailbox in sidebar order (<see cref="FolderModel.SidebarOrder"/>): system folders, each followed by the folders inside it, then the user's own as a tree.</summary>
    public IReadOnlyList<Folder> FoldersOf(string mailboxId, bool includeHidden) =>
        [.. FolderModel.SidebarOrder(_folders.Values.Where(f => f.MailboxId == mailboxId && (includeHidden || !f.Hidden))).Select(r => r.Folder)];

    /// <summary>A folder the app created, renamed, moved or changed (the change feed confirms it later).</summary>
    public void UpsertFolder(Folder f) => _folders[f.Id] = f;

    /// <summary>A folder the app deleted, or the old id of one an IMAP rename gave a new id.</summary>
    public bool RemoveFolder(string id) => _folders.Remove(id);

    /// <summary>Colour of the first mailbox of a thread (its marker on the row); null when unknown.</summary>
    public string? ColorFor(IReadOnlyList<string> mailboxIds) =>
        mailboxIds.Select(id => _mailboxes.GetValueOrDefault(id)?.Color).FirstOrDefault(c => !string.IsNullOrEmpty(c));

    public static int RoleOrder(string role) => role switch
    {
        FolderRoles.Inbox => 0,
        FolderRoles.Starred => 1,
        FolderRoles.Important => 2,
        FolderRoles.Drafts => 3,
        FolderRoles.Sent => 4,
        FolderRoles.Archive => 5,
        FolderRoles.All => 6,
        FolderRoles.Spam => 7,
        FolderRoles.Trash => 8,
        _ => 9,
    };

    public void ApplyBootstrap(Bootstrap b)
    {
        Cursor = b.Cursor;
        Hub = b.Hub;
        User = b.User;
        DeviceId = b.Device.Id;
        Replace(_mailboxes, b.Mailboxes, m => m.Id);
        Replace(_folders, b.Folders, f => f.Id);
        foreach (var p in b.FolderPrefs) ApplyPref(p, p.Id);
        Replace(_spaces, b.Spaces, s => s.Id);
        Replace(_tags, b.Tags, t => t.Id);
    }

    /// <summary>Applies one page from /sync/changes (in seq order) and advances the cursor.</summary>
    public ChangeSummary Apply(ChangesPage page)
    {
        bool nav = false, threads = false, counts = false, signedOut = false, splits = false, settings = false;
        var threadIds = new HashSet<string>();
        var ctx = PosternJsonContext.Default;
        foreach (var c in page.Changes)
        {
            var del = c.Op == "delete";
            switch (c.Entity)
            {
                case "mailbox":
                    nav |= Upsert(_mailboxes, c, del, ctx.Mailbox);
                    counts = true;
                    break;
                case "folder":
                    nav |= Upsert(_folders, c, del, ctx.Folder);
                    counts = true;
                    break;
                case "space":
                    nav |= Upsert(_spaces, c, del, ctx.Space);
                    break;
                case "tag":
                    nav |= Upsert(_tags, c, del, ctx.Tag);
                    break;
                case "thread":
                    threads = counts = true;
                    threadIds.Add(c.Id);
                    break;
                case "message":
                    threads = counts = true;
                    if (!del && Decode(c, ctx.Message) is { } m) threadIds.Add(m.ThreadId);
                    break;
                case "mark":
                case "sender":
                    threads = counts = true;
                    break;
                case "folderPref":
                    // The Hub sends the folder too where it knows it; an engine may send only the pref.
                    if (!del && Decode(c, ctx.FolderPref) is { } pref) ApplyPref(pref, c.Id);
                    nav = true;
                    break;
                case "split":
                    splits = counts = true;
                    break;
                case "invalidate":
                    if (c.Id == "threads") threads = true;
                    counts = true;
                    break;
                case "device":
                    if (del && c.Id == DeviceId) signedOut = true;
                    break;
                case "settings":
                    settings = true;
                    break;
            }
        }
        Cursor = Math.Max(Cursor, page.Cursor);
        return new ChangeSummary { Navigation = nav, Threads = threads, Counts = counts, ThreadIds = threadIds, SignedOut = signedOut, Splits = splits, Settings = settings };
    }

    private void ApplyPref(FolderPref pref, string fallbackId)
    {
        if (_folders.TryGetValue(pref.Id is { Length: > 0 } id ? id : fallbackId, out var f))
            _folders[f.Id] = f with { Favorite = pref.Favorite, Hidden = pref.Hidden, SortOrder = pref.SortOrder, Color = pref.Color };
    }

    private static T? Decode<T>(Change c, System.Text.Json.Serialization.Metadata.JsonTypeInfo<T> type) where T : class
    {
        if (c.Data is not { ValueKind: JsonValueKind.Object } d) return null;
        try
        {
            return d.Deserialize(type);
        }
        catch (JsonException)
        {
            return null;
        }
    }

    private static bool Upsert<T>(Dictionary<string, T> into, Change c, bool delete, System.Text.Json.Serialization.Metadata.JsonTypeInfo<T> type) where T : class
    {
        if (delete) return into.Remove(c.Id);
        var v = Decode(c, type);
        if (v is null) return false;
        into[c.Id] = v;
        return true;
    }

    private static void Replace<T>(Dictionary<string, T> into, IEnumerable<T> items, Func<T, string> id)
    {
        into.Clear();
        foreach (var i in items) into[id(i)] = i;
    }
}
