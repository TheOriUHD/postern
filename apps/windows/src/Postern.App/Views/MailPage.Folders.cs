using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Controls.Primitives;
using Microsoft.UI.Xaml.Input;
using Microsoft.UI.Xaml.Media;
using Postern.App.Services;
using Postern.App.Services.Desktop;
using Postern.Core.Api;
using Postern.Core.Localization;
using Postern.Core.Models;
using Postern.Core.State;
using Windows.ApplicationModel.DataTransfer;
using Postern.Core.Settings;

namespace Postern.App.Views;

/// <summary>
/// Folder management in the sidebar, as in the web app (features/mail/FolderMenu.tsx, Pickers.tsx,
/// dnd.ts) and the Mac app: the folder menu (right-click, Shift+F10 or the menu key) with New
/// subfolder, Rename, Move to, Color, Favorites, Hide, Show hidden folders and Delete; the mailbox
/// menu (New folder, New folder in Inbox, Inbox in Favorites); the name, move and delete dialogs;
/// dragging a folder onto another one (or its mailbox) to nest it; and the searchable move picker
/// for conversations with recent folders on top. Logic without UI is in Postern.Core FolderModel.
/// </summary>
public sealed partial class MailPage
{
    private static bool ShowHiddenFolders => DesktopSettings.ShowHiddenFolders;

    /// <summary>The folder on screen, as last seen: when its id goes (an IMAP rename), where it went is found by path.</summary>
    private Folder? _shownFolder;

    /// <summary>The last rename or move made here: the folder on screen (or one inside it) follows it.</summary>
    private (string MailboxId, string From, string To, DateTime At)? _folderRenamed;

    private Mailbox? MailboxOf(Folder f) => _s.State.Mailbox(f.MailboxId);

    // ───────────────────────────────────────────── menus ──

    /// <summary>The row a context request is about: a right-click on it, or Shift+F10 / the menu key on the focused row.</summary>
    private NavItem? NavItemFrom(object source) =>
        source is ListViewItem lvi ? NavList.ItemFromContainer(lvi) as NavItem : NavTarget(source);

    private void OnNavContextRequested(UIElement sender, ContextRequestedEventArgs e)
    {
        var item = NavItemFrom(e.OriginalSource);
        MenuFlyout? menu = item switch
        {
            { Kind: NavKind.Folder or NavKind.Favorite, FolderId: { } id } when _s.State.Folder(id) is { } f => FolderMenu(f),
            { Kind: NavKind.Mailbox, MailboxId: { } mid } when _s.State.Mailbox(mid) is { } mb => MailboxMenu(mb),
            _ => null,
        };
        if (item is { Query: { } q } && item.Kind != NavKind.Section && MarkAllReadCommands(q) is { } markCommands)
        {
            menu ??= new MenuFlyout();
            if (menu.Items.Count > 0) menu.Items.Add(new MenuFlyoutSeparator());
            menu.Items.Add(NavMarkAllReadItem(q, markCommands, item.Key));
        }
        if (menu is null) return;
        e.Handled = true;
        if (e.TryGetPosition(NavList, out var p)) menu.ShowAt(NavList, new FlyoutShowOptions { Position = p });
        else menu.ShowAt(NavList.ContainerFromItem(item) as FrameworkElement ?? NavList);
    }

    private static MenuFlyoutItem MenuItem(string text, string glyph, Action act, string? auto = null)
    {
        var i = new MenuFlyoutItem { Text = text, Icon = new FontIcon { Glyph = glyph } };
        if (auto is not null) AutomationProperties.SetAutomationId(i, auto);
        i.Click += (_, _) => act();
        return i;
    }

    private ToggleMenuFlyoutItem ShowHiddenItem(int hiddenCount)
    {
        var i = new ToggleMenuFlyoutItem { Text = Loc.Get("Folder_ShowHidden"), IsChecked = ShowHiddenFolders };
        if (hiddenCount > 0) i.KeyboardAcceleratorTextOverride = hiddenCount.ToString(System.Globalization.CultureInfo.CurrentCulture);
        AutomationProperties.SetAutomationId(i, "FolderShowHidden");
        i.Click += (_, _) =>
        {
            DesktopSettings.ShowHiddenFolders = !ShowHiddenFolders;
            Log.Info("folders: show hidden " + (ShowHiddenFolders ? "on" : "off"));
            BuildNav();
        };
        return i;
    }

    /// <summary>A folder's menu. System folders: Favorites, Color, Hide only (and New subfolder for an inbox that can hold folders).</summary>
    private MenuFlyout FolderMenu(Folder folder)
    {
        var m = new MenuFlyout();
        var mailbox = MailboxOf(folder);
        var custom = FolderModel.IsCustom(folder);
        var nests = FolderModel.CanHoldFolders(folder, mailbox);
        if (nests) m.Items.Add(MenuItem(Loc.Get("Folder_MenuNewSubfolder"), "\uE8F4", () => _ = CreateFolderAsync(folder.MailboxId, folder.Id), "FolderNewSub"));
        if (custom)
        {
            m.Items.Add(MenuItem(Loc.Get("Folder_MenuRename"), "\uE8AC", () => _ = RenameFolderAsync(folder), "FolderRename"));
            m.Items.Add(MenuItem(Loc.Get("Folder_MenuMove"), "\uE8DE", () => _ = MoveFolderDialogAsync(folder), "FolderMove"));
        }
        if (nests) m.Items.Add(new MenuFlyoutSeparator());
        m.Items.Add(MenuItem(Loc.Get(folder.Favorite ? "Folder_RemoveFavorite" : "Folder_AddFavorite"), folder.Favorite ? "\uE735" : "\uE734",
            () => _ = SetFolderPrefsAsync(folder, favorite: !folder.Favorite), "FolderFavorite"));
        m.Items.Add(ColorMenu(folder));
        m.Items.Add(MenuItem(Loc.Get(folder.Hidden ? "Folder_Show" : "Folder_Hide"), folder.Hidden ? "\uE7B3" : "\uED1A", () => _ = HideFolderAsync(folder, !folder.Hidden), "FolderHide"));
        m.Items.Add(ShowHiddenItem(HiddenCount(folder.MailboxId)));
        if (custom)
        {
            m.Items.Add(new MenuFlyoutSeparator());
            m.Items.Add(MenuItem(Loc.Get("Folder_MenuDelete"), "\uE74D", () => _ = DeleteFolderAsync(folder), "FolderDelete"));
        }
        return m;
    }

    private int HiddenCount(string mailboxId) => _s.State.AllFolders.Count(f => f.MailboxId == mailboxId && f.Hidden);

    private MenuFlyoutSubItem ColorMenu(Folder folder)
    {
        var sub = new MenuFlyoutSubItem { Text = Loc.Get("Folder_MenuColor"), Icon = new FontIcon { Glyph = "\uE790" } };
        AutomationProperties.SetAutomationId(sub, "FolderColor");
        void Add(string text, string? hex)
        {
            var i = new ToggleMenuFlyoutItem
            {
                Text = text, IsChecked = FolderModel.SameColor(folder.Color, hex),
                Icon = hex is null ? new FontIcon { Glyph = "\uEA3A" } : new FontIcon { Glyph = Glyph.Dot, Foreground = Ui.Brush(hex) },
            };
            AutomationProperties.SetAutomationId(i, "FolderColor-" + (hex ?? "none"));
            i.Click += (_, _) => _ = SetFolderPrefsAsync(folder, color: hex ?? "");
            sub.Items.Add(i);
        }
        Add(Loc.Get("Folder_NoColor"), null);
        foreach (var (hex, key) in FolderModel.Colors) Add(Loc.Get(key), hex);
        return sub;
    }

    /// <summary>The mailbox row's menu: new folders, its inbox in Favorites, hidden folders.</summary>
    private MenuFlyout MailboxMenu(Mailbox mb)
    {
        var m = new MenuFlyout();
        var inbox = _s.State.AllFolders.FirstOrDefault(f => f.MailboxId == mb.Id && f.Role == FolderRoles.Inbox);
        m.Items.Add(MenuItem(Loc.Get("Folder_MenuNewFolder"), "\uE8F4", () => _ = CreateFolderAsync(mb.Id, null), "MailboxNewFolder"));
        if (inbox is not null && mb.Provider != "gmail")
            m.Items.Add(MenuItem(Loc.Get("Folder_MenuNewInInbox"), "\uE715", () => _ = CreateFolderAsync(mb.Id, inbox.Id), "MailboxNewInInbox"));
        if (inbox is not null)
            m.Items.Add(MenuItem(Loc.Get(inbox.Favorite ? "Folder_RemoveInboxFavorite" : "Folder_AddInboxFavorite"), inbox.Favorite ? "\uE735" : "\uE734",
                () => _ = SetFolderPrefsAsync(inbox, favorite: !inbox.Favorite), "MailboxInboxFavorite"));
        m.Items.Add(new MenuFlyoutSeparator());
        m.Items.Add(ShowHiddenItem(HiddenCount(mb.Id)));
        return m;
    }

    // ─────────────────────────────────────────── operations ──

    private PosternApiClient Api => _s.Api ?? throw new PosternApiException(null, "network", Loc.Get("Api_NoAnswer"));

    /// <summary>Favourite, hidden, colour: shown at once, synced to every device, put back if the Hub refuses.</summary>
    private async Task SetFolderPrefsAsync(Folder f, bool? favorite = null, bool? hidden = null, string? color = null)
    {
        Log.Info($"folders: prefs {(favorite is null ? "" : "favorite ")}{(hidden is null ? "" : "hidden ")}{(color is null ? "" : "color")}");
        var next = f with { Favorite = favorite ?? f.Favorite, Hidden = hidden ?? f.Hidden, Color = color is null ? f.Color : color.Length == 0 ? null : color };
        _s.ChangeFolders(s => s.UpsertFolder(next));
        try
        {
            var saved = await Api.UpdateFolderPrefsAsync(f.Id, favorite, hidden, color: color);
            _s.ChangeFolders(s => s.UpsertFolder(saved));
        }
        catch (PosternApiException e)
        {
            if (_s.State.Folder(f.Id) is { } now) _s.ChangeFolders(s => s.UpsertFolder(now with { Favorite = f.Favorite, Hidden = f.Hidden, Color = f.Color }));
            ShowNote(Loc.Format("Folder_ChangeFailed", SettingsText.ErrorText(e)), error: true);
        }
    }

    private async Task HideFolderAsync(Folder f, bool hidden)
    {
        await SetFolderPrefsAsync(f, hidden: hidden);
        if (hidden && !ShowHiddenFolders && _s.State.Folder(f.Id)?.Hidden == true)
            ShowNote(Loc.Format("Folder_IsHidden", f.Name), actionLabel: Loc.Get("MailAct_Undo"),
                action: () => _s.State.Folder(f.Id) is { } now ? SetFolderPrefsAsync(now, hidden: false) : Task.CompletedTask);
    }

    /// <summary>
    /// Renames and/or moves a custom folder. IMAP folders come back with a new id (and so do the
    /// folders inside): the old ones go, the change feed brings the new subfolders, and the folder on
    /// screen follows (BuildNav → FollowFolder).
    /// </summary>
    private async Task<Folder> ChangeFolderAsync(Folder f, string? name, bool move, string? parentId)
    {
        var next = await Api.UpdateFolderAsync(f.Id, name, move, parentId);
        _folderRenamed = (f.MailboxId, f.Path, next.Path, DateTime.UtcNow);
        _s.ChangeFolders(s =>
        {
            if (next.Id != f.Id)
                foreach (var id in FolderModel.SubtreeIds(s.AllFolders.ToList(), f.Id)) s.RemoveFolder(id);
            s.UpsertFolder(next);
        });
        return next;
    }

    private async Task MoveFolderAsync(Folder f, string? parentId)
    {
        Log.Info("folders: move " + (parentId is null ? "to the top level" : "into another folder"));
        try
        {
            await ChangeFolderAsync(f, null, true, parentId);
            var parent = parentId is null ? null : _s.State.Folder(parentId);
            ShowNote(parent is null ? Loc.Format("Folder_MovedTop", f.Name) : Loc.Format("Folder_Moved", f.Name, parent.Name));
        }
        catch (PosternApiException e)
        {
            ShowNote(Loc.Format("Folder_MoveFailed", SettingsText.ErrorText(e)), error: true);
        }
    }

    private async Task DeleteFolderAsync(Folder f)
    {
        var q = FolderModel.DeleteQuestionFor(f, _s.State.AllFolders.ToList(), MailboxOf(f));
        var d = new ContentDialog
        {
            XamlRoot = XamlRoot, Title = q.Title,
            Content = new TextBlock { Text = q.Description, TextWrapping = TextWrapping.Wrap, MaxWidth = 420 },
            PrimaryButtonText = Loc.Get("Folder_DeleteButton"), CloseButtonText = Loc.Get("MailAct_Cancel"),
            DefaultButton = ContentDialogButton.Close, RequestedTheme = ActualTheme,
        };
        if (await d.ShowAsync() != ContentDialogResult.Primary) return;
        Log.Info($"folders: delete ({q.Subfolders} subfolders)");
        try
        {
            var gone = await Api.DeleteFolderAsync(f.Id);
            _s.ChangeFolders(s =>
            {
                foreach (var id in gone.Count > 0 ? gone : [f.Id]) s.RemoveFolder(id);
            });
            ShowNote(Loc.Format("Folder_Deleted", f.Name));
        }
        catch (PosternApiException e)
        {
            ShowNote(Loc.Format("Folder_DeleteFailed", SettingsText.ErrorText(e)), error: true);
        }
    }

    // ───────────────────────────────────────────── dialogs ──

    private Task RenameFolderAsync(Folder f) => FolderNameDialogAsync(f.MailboxId, f.ParentId, f);

    /// <summary>New folder (at the top or inside <paramref name="parentId"/>); returns it, or null when cancelled.</summary>
    private Task<Folder?> CreateFolderAsync(string mailboxId, string? parentId, string initial = "") => FolderNameDialogAsync(mailboxId, parentId, null, initial);

    /// <summary>The name dialog for a new folder or a rename: says where it goes, checks the name, shows the Hub's answer in place.</summary>
    private async Task<Folder?> FolderNameDialogAsync(string mailboxId, string? parentId, Folder? editing, string initial = "")
    {
        var mailbox = _s.State.Mailbox(mailboxId);
        var parent = string.IsNullOrEmpty(parentId) ? null : _s.State.Folder(parentId);
        var name = new TextBox { Header = Loc.Get("Folder_NameHeader"), Text = editing?.Name ?? initial, MinWidth = 340 };
        AutomationProperties.SetAutomationId(name, "FolderNameBox");
        var where = new TextBlock
        {
            Text = parent is not null ? Loc.Format("Folder_Inside", parent.Name, mailbox?.Email ?? "") : Loc.Format("Folder_AtTop", mailbox?.Email ?? ""),
            Foreground = (Brush)Application.Current.Resources["TextFillColorSecondaryBrush"], TextWrapping = TextWrapping.Wrap,
        };
        var error = new TextBlock { Foreground = (Brush)Application.Current.Resources["SystemFillColorCriticalBrush"], TextWrapping = TextWrapping.Wrap, Visibility = Visibility.Collapsed };
        AutomationProperties.SetLiveSetting(error, Microsoft.UI.Xaml.Automation.Peers.AutomationLiveSetting.Assertive);
        var d = new ContentDialog
        {
            XamlRoot = XamlRoot,
            Title = Loc.Get(editing is not null ? "Folder_RenameTitle" : parent is not null ? "Folder_NewSubfolderTitle" : "Folder_NewFolderTitle"),
            Content = new StackPanel { Spacing = 8, Children = { name, where, error } },
            PrimaryButtonText = Loc.Get(editing is not null ? "Folder_RenameButton" : "Folder_CreateButton"),
            CloseButtonText = Loc.Get("MailAct_Cancel"),
            DefaultButton = ContentDialogButton.Primary,
            RequestedTheme = ActualTheme,
        };
        void Problem(string? text)
        {
            error.Text = text ?? "";
            error.Visibility = text is null ? Visibility.Collapsed : Visibility.Visible;
        }
        name.TextChanged += (_, _) => Problem(null);
        d.Opened += (_, _) =>
        {
            name.Focus(FocusState.Programmatic);
            name.SelectAll();
        };
        Folder? result = null;
        d.PrimaryButtonClick += async (_, args) =>
        {
            var n = name.Text.Trim();
            var problem = FolderModel.NameProblem(n)
                ?? (FolderModel.NameTaken(_s.State.AllFolders, mailboxId, editing?.ParentId ?? parentId, n, editing?.Id) ? Loc.Get("Folder_NameTaken") : null);
            if (editing is not null && problem is null && n == editing.Name) return; // nothing to do
            if (problem is not null)
            {
                args.Cancel = true;
                Problem(problem);
                return;
            }
            var deferral = args.GetDeferral();
            d.IsPrimaryButtonEnabled = false;
            try
            {
                if (editing is not null)
                {
                    Log.Info("folders: rename");
                    result = await ChangeFolderAsync(editing, n, false, null);
                    ShowNote(Loc.Format("Folder_Renamed", n));
                }
                else
                {
                    Log.Info("folders: create" + (parentId is null ? "" : " inside a folder"));
                    var created = await Api.CreateFolderAsync(mailboxId, n, parentId);
                    _s.ChangeFolders(s => s.UpsertFolder(created));
                    result = created;
                    ShowNote(Loc.Format("Folder_Created", n));
                }
            }
            catch (PosternApiException e)
            {
                args.Cancel = true;
                Problem(e.Status == System.Net.HttpStatusCode.Conflict ? Loc.Get("Folder_NameTaken")
                    : Loc.Format(editing is not null ? "Folder_ChangeFailed" : "Folder_CreateFailed", SettingsText.ErrorText(e)));
            }
            finally
            {
                d.IsPrimaryButtonEnabled = true;
                deferral.Complete();
            }
        };
        await d.ShowAsync();
        return result;
    }

    /// <summary>Move to…: "Top level" and every folder of the mailbox that can hold this one.</summary>
    private async Task MoveFolderDialogAsync(Folder f)
    {
        var dest = FolderModel.Destinations(f, _s.State.AllFolders.ToList(), MailboxOf(f), ShowHiddenFolders);
        var list = new ListView { SelectionMode = ListViewSelectionMode.Single, MaxHeight = 380, MinWidth = 360 };
        AutomationProperties.SetAutomationId(list, "FolderMoveList");
        AutomationProperties.SetName(list, Loc.Format("Folder_MoveTitle", f.Name));
        if (dest.TopLevel) list.Items.Add(DestinationRow(Loc.Get("Folder_TopLevel"), "\uE8B7", null, null));
        foreach (var p in dest.Parents)
            list.Items.Add(DestinationRow(p.Path.Replace("/", " › ", StringComparison.Ordinal), FolderGlyph(p.Role), p.Color, p.Id));
        var d = new ContentDialog
        {
            XamlRoot = XamlRoot,
            Title = Loc.Format("Folder_MoveTitle", f.Name),
            Content = list.Items.Count > 0 ? list : new TextBlock { Text = Loc.Get("Folder_NoDestination"), TextWrapping = TextWrapping.Wrap },
            PrimaryButtonText = Loc.Get("Folder_MoveButton"),
            CloseButtonText = Loc.Get("MailAct_Cancel"),
            DefaultButton = ContentDialogButton.Primary,
            IsPrimaryButtonEnabled = false,
            RequestedTheme = ActualTheme,
        };
        list.SelectionChanged += (_, _) => d.IsPrimaryButtonEnabled = list.SelectedItem is not null;
        var chosen = false;
        d.PrimaryButtonClick += (_, _) => chosen = true;
        list.DoubleTapped += (_, _) =>
        {
            if (list.SelectedItem is null) return;
            chosen = true;
            d.Hide();
        };
        d.Opened += (_, _) => list.Focus(FocusState.Programmatic);
        await d.ShowAsync();
        if (!chosen || list.SelectedItem is not FrameworkElement { Tag: var tag }) return;
        await MoveFolderAsync(f, tag as string);
    }

    private static Grid DestinationRow(string text, string glyph, string? color, string? id)
    {
        var row = new Grid { ColumnSpacing = 10, MinHeight = 32, Tag = id };
        row.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(20) });
        row.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        var icon = new FontIcon { Glyph = glyph, FontSize = 15 };
        if (!string.IsNullOrEmpty(color)) icon.Foreground = Ui.Brush(color);
        row.Children.Add(icon);
        var label = new TextBlock { Text = text, VerticalAlignment = VerticalAlignment.Center, TextTrimming = TextTrimming.CharacterEllipsis };
        Grid.SetColumn(label, 1);
        row.Children.Add(label);
        AutomationProperties.SetName(row, text);
        return row;
    }

    // ─────────────────────────────── following the folder on screen ──

    /// <summary>Called by BuildNav: remembers the folder on screen while it exists.</summary>
    private void RememberShownFolder()
    {
        if (_currentNav is { Kind: NavKind.Folder or NavKind.Favorite, FolderId: { } id } && _s.State.Folder(id) is { } f) _shownFolder = f;
    }

    /// <summary>
    /// The folder on screen is no longer in the sidebar. Where to go: the same folder's other entry
    /// (a favourite removed), the folder at its new path (an IMAP rename gives new ids, here or on
    /// another device), its mailbox's inbox when it was deleted. "" means wait a moment: a rename
    /// made here whose new folders are still on their way.
    /// </summary>
    private string? FollowFolder(NavItem gone)
    {
        if (gone.FolderId is not { } id) return null;
        string? Key(string folderId) => _nav.FirstOrDefault(n => n.Key == "folder:" + folderId)?.Key ?? _nav.FirstOrDefault(n => n.Key == "fav:" + folderId)?.Key;
        if (_s.State.Folder(id) is not null) return Key(id);
        if (_shownFolder is not { } was || was.Id != id) return null;
        var fresh = _folderRenamed is { } r && DateTime.UtcNow - r.At < TimeSpan.FromSeconds(15) ? _folderRenamed : null;
        var rename = fresh is { } x ? ((string, string, string)?)(x.MailboxId, x.From, x.To) : null;
        if (FolderModel.Follow(was, _s.State.AllFolders, rename) is { } now && Key(now.Id) is { } key) return key;
        if (fresh is { } y && (was.Path == y.From || was.Path.StartsWith(y.From + "/", StringComparison.Ordinal))) return "";
        return _nav.FirstOrDefault(n => n.Key == "mailbox:" + was.MailboxId)?.Key;
    }

    /// <summary>The wait for a renamed folder's new id ran out: its mailbox's inbox, else the Inbox.</summary>
    private void GiveUpFollowing(NavItem gone)
    {
        var timer = DispatcherQueue.CreateTimer();
        timer.Interval = TimeSpan.FromSeconds(5);
        timer.IsRepeating = false;
        timer.Tick += (_, _) =>
        {
            if (_currentNav is not null && _currentNav.Key != gone.Key) return;
            if (_currentNav is null && NavList.SelectedItem is NavItem) return;
            Log.Info("nav: the renamed folder didn't come back, showing the Inbox");
            _currentNav = null;
            SelectNav(_nav.Any(n => n.Key == "mailbox:" + gone.MailboxId) ? "mailbox:" + gone.MailboxId : "view:inbox");
        };
        timer.Start();
    }

    // ───────────────────────────────────────── drag and drop ──

    /// <summary>A custom folder can be dragged onto another folder of its mailbox (or the mailbox row: the top level).</summary>
    private void OnNavDragStarting(object sender, DragItemsStartingEventArgs e)
    {
        if (e.Items.FirstOrDefault() is not NavItem { Kind: NavKind.Folder, FolderId: { } id } || _s.State.Folder(id) is not { } f || !FolderModel.IsCustom(f))
        {
            e.Cancel = true;
            return;
        }
        e.Data.Properties["postern/folder"] = id;
        e.Data.SetText(f.Name);
        e.Data.RequestedOperation = DataPackageOperation.Move;
    }

    /// <summary>Where a dragged folder may go (null target folder: the top level); false when it can't.</summary>
    private bool FolderDropTarget(DragEventArgs e, out Folder? dragged, out Folder? into, out NavItem? target)
    {
        dragged = into = null;
        target = NavTarget(e.OriginalSource);
        if (!e.DataView.Properties.TryGetValue("postern/folder", out var raw) || raw is not string id || _s.State.Folder(id) is not { } f) return false;
        dragged = f;
        var mailbox = MailboxOf(f);
        switch (target)
        {
            case { Kind: NavKind.Folder or NavKind.Favorite, FolderId: { } tid } when _s.State.Folder(tid) is { } t:
                into = t;
                return FolderModel.CanNest(f, t, _s.State.AllFolders.ToList(), mailbox);
            case { Kind: NavKind.Mailbox, MailboxId: { } mid } when mid == f.MailboxId:
                return FolderModel.CanNest(f, null, _s.State.AllFolders.ToList(), mailbox);
            default:
                return false;
        }
    }

    /// <summary>DragOver for a folder; false when the drag is not a folder (conversations are handled by the caller).</summary>
    private bool FolderDragOver(DragEventArgs e)
    {
        if (!e.DataView.Properties.ContainsKey("postern/folder")) return false;
        if (!FolderDropTarget(e, out _, out var into, out _))
        {
            e.AcceptedOperation = DataPackageOperation.None;
            return true;
        }
        e.AcceptedOperation = DataPackageOperation.Move;
        e.DragUIOverride.Caption = into is null ? Loc.Get("MailDrop_TopLevel") : Loc.Format("MailDrop_Nest", into.Name);
        e.DragUIOverride.IsCaptionVisible = true;
        return true;
    }

    /// <summary>Drop of a folder: nests it; false when the drag is not a folder.</summary>
    private async Task<bool> FolderDropAsync(DragEventArgs e)
    {
        if (!e.DataView.Properties.ContainsKey("postern/folder")) return false;
        if (FolderDropTarget(e, out var dragged, out var into, out _) && dragged is not null) await MoveFolderAsync(dragged, into?.Id);
        return true;
    }

    // ─────────────────────────────────────── moving conversations ──

    private static void RememberMoveTarget(string folderId) => DesktopSettings.MoveRecents = FolderModel.PushRecent(DesktopSettings.MoveRecents, folderId);

    /// <summary>The conversations' own mailboxes first, then the others (moving there copies the mail over); all when none is known.</summary>
    private (List<Mailbox> Groups, HashSet<string> Own) MoveGroups(IReadOnlyList<string> ids)
    {
        var own = ids.Select(Summary).OfType<ThreadSummary>().SelectMany(t => t.MailboxIds).ToHashSet();
        var groups = _s.State.Mailboxes.OrderBy(m => own.Contains(m.Id) ? 0 : 1).ToList();
        return (groups, own);
    }

    private string GroupHeading(Mailbox mb, HashSet<string> own) =>
        own.Count == 0 || own.Contains(mb.Id) ? mb.Email : Loc.Format("MovePick_CopiesThere", mb.Email);

    private IEnumerable<Folder> MoveTargetsOf(string mailboxId) =>
        FolderModel.SidebarOrder(_s.State.AllFolders.Where(f => f.MailboxId == mailboxId)).Select(r => r.Folder).Where(FolderModel.IsMoveTarget);

    private FontIcon FolderIcon(Folder f) => string.IsNullOrEmpty(f.Color)
        ? new FontIcon { Glyph = FolderGlyph(f.Role) }
        : new FontIcon { Glyph = FolderGlyph(f.Role), Foreground = Ui.Brush(f.Color) };

    /// <summary>Move to (menus): search, recent folders, every mailbox's folders, New folder.</summary>
    private MenuFlyoutSubItem MoveMenu(IReadOnlyList<string> ids)
    {
        var sub = new MenuFlyoutSubItem { Text = Loc.Get("MailMenu_MoveTo"), Icon = Icon(Glyph.Move) };
        AutomationProperties.SetAutomationId(sub, "MenuMove");
        var search = Item(Loc.Get("MovePick_Search"), "\uE721", () => MovePickerAsync(ids), "thread.move", "Move-search");
        sub.Items.Add(search);
        var (groups, own) = MoveGroups(ids);
        var recent = FolderModel.RecentTargets(DesktopSettings.MoveRecents, _s.State.Folder);
        if (recent.Count > 0)
        {
            sub.Items.Add(new MenuFlyoutSeparator());
            sub.Items.Add(new MenuFlyoutItem { Text = Loc.Get("MovePick_Recent"), IsEnabled = false });
            foreach (var f in recent)
            {
                var f1 = f;
                var text = f.Path.Replace("/", " › ", StringComparison.Ordinal);
                if (groups.Count > 1 && _s.State.Mailbox(f.MailboxId) is { } mb) text += " · " + mb.Email;
                var i = Item(text, FolderGlyph(f.Role), () => Move(ids, f1), auto: "Move-recent-" + f.Id);
                i.Icon = FolderIcon(f);
                sub.Items.Add(i);
            }
        }
        sub.Items.Add(new MenuFlyoutSeparator());
        foreach (var mb in groups)
        {
            var group = new MenuFlyoutSubItem { Text = GroupHeading(mb, own), Icon = new FontIcon { Glyph = Glyph.Dot, Foreground = Ui.Brush(mb.Color) } };
            foreach (var f in MoveTargetsOf(mb.Id))
            {
                var f1 = f;
                var item = Item(f.Path.Replace("/", " › ", StringComparison.Ordinal), FolderGlyph(f.Role), () => Move(ids, f1), auto: "Move-" + f.Id);
                item.Icon = FolderIcon(f);
                group.Items.Add(item);
            }
            if (group.Items.Count == 0) continue;
            if (groups.Count == 1) foreach (var i in group.Items.ToList()) { group.Items.Remove(i); sub.Items.Add(i); }
            else sub.Items.Add(group);
        }
        var home = groups.FirstOrDefault();
        if (home is not null)
        {
            sub.Items.Add(new MenuFlyoutSeparator());
            sub.Items.Add(Item(Loc.Get("Folder_MenuNewFolder"), "\uE8F4", async () =>
            {
                if (await CreateFolderAsync(home.Id, null) is { } created) await Move(ids, created);
            }, auto: "Move-new"));
        }
        return sub;
    }

    /// <summary>
    /// The searchable move picker (web MovePicker): type to filter every mailbox's folders by the
    /// start of their words; recent folders on top while nothing is typed; "New folder “name”"
    /// creates it in the conversations' mailbox and moves there. Arrows and Enter pick.
    /// </summary>
    private async Task MovePickerAsync(IReadOnlyList<string> ids)
    {
        if (ids.Count == 0) return;
        var (groups, own) = MoveGroups(ids);
        var home = groups.FirstOrDefault();
        var recent = FolderModel.RecentTargets(DesktopSettings.MoveRecents, _s.State.Folder);
        var box = new AutoSuggestBox { PlaceholderText = Loc.Get("MovePick_Placeholder"), QueryIcon = new SymbolIcon(Symbol.Find) };
        AutomationProperties.SetAutomationId(box, "MovePickerBox");
        AutomationProperties.SetName(box, Loc.Get("MovePick_Title"));
        var list = new ListView { Height = 380, SelectionMode = ListViewSelectionMode.Single, IsItemClickEnabled = true };
        AutomationProperties.SetAutomationId(list, "MovePickerList");
        ContentDialog? dialog = null;
        Func<Task>? chosen = null;

        ListViewItem Heading(string text) => new()
        {
            Content = new TextBlock { Text = text, Style = (Style)Application.Current.Resources["CaptionTextBlockStyle"], Foreground = (Brush)Application.Current.Resources["TextFillColorSecondaryBrush"] },
            IsEnabled = false, IsTabStop = false, MinHeight = 26, Padding = new Thickness(12, 6, 12, 0),
        };
        ListViewItem Row(string text, FontIcon icon, string? meta, Func<Task> run, string auto)
        {
            var g = new Grid { ColumnSpacing = 10 };
            g.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(20) });
            g.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
            g.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
            icon.FontSize = 15;
            g.Children.Add(icon);
            var t = new TextBlock { Text = text, VerticalAlignment = VerticalAlignment.Center, TextTrimming = TextTrimming.CharacterEllipsis };
            Grid.SetColumn(t, 1);
            g.Children.Add(t);
            if (meta is not null)
            {
                var m = new TextBlock { Text = meta, VerticalAlignment = VerticalAlignment.Center, Style = (Style)Application.Current.Resources["CaptionTextBlockStyle"], Foreground = (Brush)Application.Current.Resources["TextFillColorSecondaryBrush"] };
                Grid.SetColumn(m, 2);
                g.Children.Add(m);
            }
            var item = new ListViewItem { Content = g, Tag = run };
            AutomationProperties.SetName(item, meta is null ? text : $"{text}, {meta}");
            AutomationProperties.SetAutomationId(item, auto);
            return item;
        }
        ListViewItem FolderRowItem(Folder f, string auto, bool withMailbox) =>
            Row(f.Path.Replace("/", " › ", StringComparison.Ordinal), FolderIcon(f), withMailbox ? _s.State.Mailbox(f.MailboxId)?.Email : null, () => Move(ids, f), auto);

        void Fill(string q)
        {
            list.Items.Clear();
            if (q.Length == 0 && recent.Count > 0)
            {
                list.Items.Add(Heading(Loc.Get("MovePick_Recent")));
                foreach (var f in recent) list.Items.Add(FolderRowItem(f, "MovePick-recent-" + f.Id, groups.Count > 1));
            }
            var any = false;
            foreach (var mb in groups)
            {
                var shown = MoveTargetsOf(mb.Id).Where(f => q.Length == 0 || WordPrefixMatch(q, f.Path.Replace("/", " ", StringComparison.Ordinal) + " " + mb.Email)).ToList();
                if (shown.Count == 0) continue;
                any = true;
                if (groups.Count > 1 || q.Length == 0) list.Items.Add(Heading(GroupHeading(mb, own)));
                foreach (var f in shown) list.Items.Add(FolderRowItem(f, "MovePick-" + f.Id, false));
            }
            if (!any && q.Length > 0) list.Items.Add(Heading(Loc.Get("MovePick_None")));
            // New folder: in the conversations' mailbox, at the top level; not when that name is there already.
            if (home is not null && !(q.Length > 0 && FolderModel.NameTaken(_s.State.AllFolders, home.Id, null, q)))
            {
                var text = q.Length > 0 ? Loc.Format("MovePick_NewFolderNamed", q) : Loc.Get("Folder_MenuNewFolder");
                var name = q;
                list.Items.Add(Row(text, new FontIcon { Glyph = "\uE8F4" }, groups.Count > 1 ? home.Email : null, async () =>
                {
                    Folder? created = null;
                    if (name.Length == 0 || FolderModel.NameProblem(name) is not null) created = await CreateFolderAsync(home.Id, null, name);
                    else
                    {
                        try
                        {
                            Log.Info("folders: create from the move picker");
                            created = await Api.CreateFolderAsync(home.Id, name);
                            _s.ChangeFolders(s => s.UpsertFolder(created));
                        }
                        catch (PosternApiException e)
                        {
                            ShowNote(Loc.Format("Folder_CreateFailed", SettingsText.ErrorText(e)), error: true);
                        }
                    }
                    if (created is not null) await Move(ids, created);
                }, "MovePick-new"));
            }
            SelectFirst();
        }
        void SelectFirst()
        {
            var first = list.Items.OfType<ListViewItem>().FirstOrDefault(i => i.IsEnabled);
            list.SelectedItem = first;
        }
        void Step(int delta)
        {
            var rows = list.Items.OfType<ListViewItem>().Where(i => i.IsEnabled).ToList();
            if (rows.Count == 0) return;
            var at = list.SelectedItem is ListViewItem cur ? rows.IndexOf(cur) : -1;
            var next = rows[Math.Clamp(at + delta, 0, rows.Count - 1)];
            list.SelectedItem = next;
            list.ScrollIntoView(next);
        }
        Fill("");
        box.TextChanged += (_, _) => Fill(box.Text.Trim());
        // PreviewKeyDown: the AutoSuggestBox's own TextBox eats Enter (QuerySubmitted) and the arrows.
        box.PreviewKeyDown += (_, e) =>
        {
            switch (e.Key)
            {
                case Windows.System.VirtualKey.Down: Step(+1); e.Handled = true; break;
                case Windows.System.VirtualKey.Up: Step(-1); e.Handled = true; break;
                case Windows.System.VirtualKey.Enter when list.SelectedItem is ListViewItem { Tag: Func<Task> run }:
                    chosen = run;
                    dialog?.Hide();
                    e.Handled = true;
                    break;
                case Windows.System.VirtualKey.Escape: dialog?.Hide(); e.Handled = true; break;
            }
        };
        list.ItemClick += (_, e) =>
        {
            // IsItemClickEnabled with ListViewItem children: ClickedItem is the ListViewItem itself.
            if (e.ClickedItem is ListViewItem { Tag: Func<Task> run }) { chosen = run; dialog?.Hide(); }
        };
        dialog = new ContentDialog
        {
            XamlRoot = XamlRoot,
            Title = ids.Count > 1 ? Loc.Plural("MovePick_TitleMany", ids.Count) : Loc.Get("MovePick_Title"),
            Content = new StackPanel { Spacing = 8, Width = 520, Children = { box, list } },
            CloseButtonText = Loc.Get("MailAct_Close"),
            RequestedTheme = ActualTheme,
        };
        Roomy(dialog);
        dialog.Opened += (_, _) => box.Focus(FocusState.Programmatic);
        Log.Info("move picker: open");
        await dialog.ShowAsync();
        if (chosen is not null) await chosen();
    }

    /// <summary>Dropping conversations on a folder: Trash, Spam, Archive and Inbox of their own mailbox use their own commands (web useMailDrops).</summary>
    private async Task DropOnFolderAsync(IReadOnlyList<string> ids, Folder folder)
    {
        var same = ids.All(id => Summary(id) is not { } t || t.MailboxIds.All(m => m == folder.MailboxId));
        if (same && folder.Role == FolderRoles.Trash) await Trash(ids);
        else if (same && folder.Role == FolderRoles.Spam) await Spam(ids, true);
        else if (same && folder.Role == FolderRoles.Archive) await RunAsync(Count(ids.Count, "MailAct_Archived"), [Postern.Core.Commands.MailCommand.Archive(ids)]);
        else if (same && folder.Role == FolderRoles.Inbox) await MoveToInbox(ids);
        else await Move(ids, folder);
    }

    /// <summary>Dropping conversations on a mailbox row: into its inbox.</summary>
    private async Task DropOnMailboxAsync(IReadOnlyList<string> ids, string mailboxId)
    {
        if (ids.All(id => Summary(id) is { } t && t.MailboxIds.All(m => m == mailboxId))) await MoveToInbox(ids);
        else if (_s.State.AllFolders.FirstOrDefault(f => f.MailboxId == mailboxId && f.Role == FolderRoles.Inbox) is { } inbox) await Move(ids, inbox);
    }
}
