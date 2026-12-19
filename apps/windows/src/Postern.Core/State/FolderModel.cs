using Postern.Core.Localization;
using Postern.Core.Models;

namespace Postern.Core.State;

/// <summary>A folder in the sidebar and how deep it sits.</summary>
public sealed record FolderRow(Folder Folder, int Depth);

/// <summary>The question a folder delete asks.</summary>
public sealed record DeleteQuestion(string Title, string Description, int Subfolders);

/// <summary>Where a folder can be moved: "Top level" (when it isn't there already) and the folders that can hold it.</summary>
public sealed record MoveDestinations(bool TopLevel, IReadOnlyList<Folder> Parents);

/// <summary>
/// Folder management without UI (web features/mail/folderModel.ts): which folders can be changed,
/// where a folder may go, what deleting one does, the folders a conversation can be moved to (recent
/// ones first), and which folders the sidebar shows (favourites, hidden ones, the tree).
/// </summary>
public static class FolderModel
{
    /// <summary>The same colours as the web and the Mac app, with their names' resource keys.</summary>
    public static readonly IReadOnlyList<(string Hex, string NameKey)> Colors =
    [
        ("#3b6cf6", "Folder_ColorBlue"), ("#e5484d", "Folder_ColorRed"), ("#30a46c", "Folder_ColorGreen"), ("#f5a524", "Folder_ColorAmber"),
        ("#8e4ec6", "Folder_ColorPurple"), ("#12a594", "Folder_ColorTeal"), ("#d6409f", "Folder_ColorPink"), ("#6e56cf", "Folder_ColorViolet"),
    ];

    public const int RecentsMax = 5;

    /// <summary>Only the user's own folders can be renamed, moved or deleted; inbox, sent, trash… stay.</summary>
    public static bool IsCustom(Folder f) => f.Role == FolderRoles.Custom;

    /// <summary>Gmail labels can't go under the inbox; IMAP, Outlook and JMAP folders can.</summary>
    public static bool CanHoldFolders(Folder f, Mailbox? mailbox) =>
        f.Role == FolderRoles.Custom || (f.Role == FolderRoles.Inbox && mailbox?.Provider != "gmail");

    /// <summary>The folder and every folder below it.</summary>
    public static HashSet<string> SubtreeIds(IEnumerable<Folder> folders, string rootId)
    {
        var list = folders.ToList();
        var output = new HashSet<string> { rootId };
        for (var grew = true; grew;)
        {
            grew = false;
            foreach (var f in list)
                if (!output.Contains(f.Id) && f.ParentId is { } p && output.Contains(p)) grew |= output.Add(f.Id);
        }
        return output;
    }

    /// <summary>
    /// Where <paramref name="folder"/> can be moved inside its mailbox: folders that can hold folders,
    /// except itself, its subfolders and the parent it is in already; hidden ones only when shown.
    /// The inbox first, then by path.
    /// </summary>
    public static MoveDestinations Destinations(Folder folder, IEnumerable<Folder> folders, Mailbox? mailbox, bool showHidden = false)
    {
        var list = folders.Where(f => f.MailboxId == folder.MailboxId).ToList();
        var own = SubtreeIds(list, folder.Id);
        var parents = list
            .Where(f => !own.Contains(f.Id) && f.Id != folder.ParentId && CanHoldFolders(f, mailbox) && (showHidden || !f.Hidden))
            .OrderBy(f => f.Role == FolderRoles.Inbox ? 0 : 1).ThenBy(f => f.Path, StringComparer.CurrentCultureIgnoreCase)
            .ToList();
        return new MoveDestinations(!string.IsNullOrEmpty(folder.ParentId), parents);
    }

    /// <summary>Can a dragged folder go onto <paramref name="target"/> (null: its mailbox, the top level)?</summary>
    public static bool CanNest(Folder folder, Folder? target, IEnumerable<Folder> folders, Mailbox? mailbox)
    {
        if (!IsCustom(folder)) return false;
        if (target is null) return !string.IsNullOrEmpty(folder.ParentId);
        if (target.MailboxId != folder.MailboxId || target.Id == folder.ParentId) return false;
        if (!CanHoldFolders(target, mailbox)) return false;
        return !SubtreeIds(folders, folder.Id).Contains(target.Id);
    }

    /// <summary>Is <paramref name="name"/> used already next to where the folder would go? (The Hub answers 409 too.)</summary>
    public static bool NameTaken(IEnumerable<Folder> folders, string mailboxId, string? parentId, string name, string? except = null)
    {
        var n = name.Trim();
        var parent = string.IsNullOrEmpty(parentId) ? null : parentId;
        return folders.Any(f => f.Id != except && f.MailboxId == mailboxId && (string.IsNullOrEmpty(f.ParentId) ? null : f.ParentId) == parent
            && string.Equals(f.Name, n, StringComparison.OrdinalIgnoreCase));
    }

    /// <summary>What's wrong with a folder name (as text), or null. Mirrors the Hub's rules.</summary>
    public static string? NameProblem(string name)
    {
        var n = name.Trim();
        if (n.Length == 0) return Loc.Get("Folder_NameEmpty");
        if (n.Length > 200) return Loc.Get("Folder_NameTooLong");
        if (n.Contains('/') || n.Contains('\\')) return Loc.Get("Folder_NameSlash");
        return null;
    }

    /// <summary>The question a delete asks: what goes, and what happens to the mail (Mailbox.folderDelete).</summary>
    public static DeleteQuestion DeleteQuestionFor(Folder folder, IEnumerable<Folder> folders, Mailbox? mailbox)
    {
        var subfolders = SubtreeIds(folders, folder.Id).Count - 1;
        var what = subfolders > 0 ? Loc.Plural("Folder_DeleteWhatSub", subfolders, folder.Name) : Loc.Format("Folder_DeleteWhat", folder.Name);
        var mail = mailbox?.FolderDelete == "keep" ? Loc.Get("Folder_DeleteKeep") : Loc.Get("Folder_DeleteTrash");
        return new DeleteQuestion(Loc.Format("Folder_DeleteTitle", folder.Name), what + " " + mail, subfolders);
    }

    /// <summary>Folders a conversation can be moved into (any mailbox): selectable, not Sent/Drafts/All Mail/Starred, not hidden.</summary>
    public static bool IsMoveTarget(Folder f) =>
        f.Selectable && !f.Hidden && f.Role is not (FolderRoles.Drafts or FolderRoles.Sent or FolderRoles.All or FolderRoles.Starred);

    /// <summary>The newest first, each once, at most <paramref name="max"/>.</summary>
    public static List<string> PushRecent(IEnumerable<string> list, string id, int max = RecentsMax) =>
        [.. new[] { id }.Concat(list.Where(x => x != id)).Take(max)];

    /// <summary>Recent targets that still exist and can be moved to, in order.</summary>
    public static List<Folder> RecentTargets(IEnumerable<string> recents, Func<string, Folder?> folder) =>
        [.. recents.Select(folder).OfType<Folder>().Where(IsMoveTarget)];

    /// <summary>
    /// One mailbox's folders as the sidebar lists them: system folders by role, each followed by the
    /// folders inside it (IMAP's INBOX/Clients); then the user's own folders as a tree (siblings by
    /// order, then name). A folder whose parent is not in the list (hidden, missing) is a root.
    /// </summary>
    public static List<FolderRow> SidebarOrder(IEnumerable<Folder> folders)
    {
        var list = folders.ToList();
        var ids = list.Select(f => f.Id).ToHashSet();
        var kids = list.Where(f => f.ParentId is { } p && ids.Contains(p)).GroupBy(f => f.ParentId!).ToDictionary(g => g.Key, g => g.ToList());
        var output = new List<FolderRow>();
        var seen = new HashSet<string>();
        void Walk(string parent, int depth)
        {
            if (!kids.TryGetValue(parent, out var children)) return;
            foreach (var k in children.OrderBy(f => f.SortOrder).ThenBy(f => f.Name, StringComparer.CurrentCultureIgnoreCase))
            {
                if (!seen.Add(k.Id)) continue;
                output.Add(new FolderRow(k, depth));
                Walk(k.Id, depth + 1);
            }
        }
        bool IsRoot(Folder f) => f.ParentId is not { } p || !ids.Contains(p);
        foreach (var f in list.Where(f => f.Role != FolderRoles.Custom && IsRoot(f))
                     .OrderBy(f => MailState.RoleOrder(f.Role)).ThenBy(f => f.SortOrder).ThenBy(f => f.Path, StringComparer.CurrentCultureIgnoreCase))
        {
            if (!seen.Add(f.Id)) continue;
            output.Add(new FolderRow(f, 0));
            Walk(f.Id, 1);
        }
        foreach (var f in list.Where(f => f.Role == FolderRoles.Custom && IsRoot(f))
                     .OrderBy(f => f.SortOrder).ThenBy(f => f.Name, StringComparer.CurrentCultureIgnoreCase))
        {
            if (!seen.Add(f.Id)) continue;
            output.Add(new FolderRow(f, 0));
            Walk(f.Id, 1);
        }
        // Folders caught in a parent loop still get a row.
        foreach (var f in list) if (seen.Add(f.Id)) output.Add(new FolderRow(f, 0));
        return output;
    }

    /// <summary>The Favorites section: favourite folders of the given mailboxes, in mailbox order; hidden ones only when shown.</summary>
    public static List<Folder> Favorites(IEnumerable<Folder> folders, IReadOnlyList<Mailbox> mailboxes, bool showHidden)
    {
        var order = mailboxes.Select((m, i) => (m.Id, i)).ToDictionary(x => x.Id, x => x.i);
        return [.. folders.Where(f => f.Favorite && order.ContainsKey(f.MailboxId) && (showHidden || !f.Hidden))
            .OrderBy(f => order[f.MailboxId]).ThenBy(f => f.SortOrder).ThenBy(f => f.Path, StringComparer.CurrentCultureIgnoreCase)];
    }

    /// <summary>
    /// The folder on screen went away (an IMAP rename gives a new id; moved; deleted). Where it is now:
    /// at its new path when the rename is known, else at the same path, else null (go to the inbox).
    /// </summary>
    public static Folder? Follow(Folder gone, IEnumerable<Folder> folders, (string MailboxId, string From, string To)? rename = null)
    {
        var path = gone.Path;
        if (rename is { } r && r.MailboxId == gone.MailboxId)
        {
            if (path == r.From) path = r.To;
            else if (path.StartsWith(r.From + "/", StringComparison.Ordinal)) path = r.To + path[r.From.Length..];
        }
        return folders.FirstOrDefault(f => f.MailboxId == gone.MailboxId && f.Path == path);
    }

    /// <summary>Are two folder colours the same (case-insensitive; null and "" both mean none)?</summary>
    public static bool SameColor(string? a, string? b) =>
        string.Equals(string.IsNullOrEmpty(a) ? "" : a, string.IsNullOrEmpty(b) ? "" : b, StringComparison.OrdinalIgnoreCase);
}
