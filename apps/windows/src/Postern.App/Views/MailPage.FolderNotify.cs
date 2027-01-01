using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Controls.Primitives;
using Microsoft.UI.Xaml.Input;
using Postern.Core.Api;
using Postern.Core.Localization;
using Postern.Core.Models;
using Postern.Core.Settings;

namespace Postern.App.Views;

/// <summary>
/// Per-folder notifications (batch 2K): "Notify about new mail" on a folder in the sidebar, for
/// mail that a rule or a server filter puts there. Not for Inbox (always notifies), Sent, Drafts,
/// Trash and Spam.
/// </summary>
public sealed partial class MailPage
{
    /// <summary>What was just set here, until the change feed brings the folder back with it.</summary>
    private readonly Dictionary<string, bool> _folderNotify = [];

    private void InitFolderNotify() => NavList.ContextRequested += OnNavFolderContextRequested;

    private static bool CanNotifyFolder(Folder f) =>
        f.Role is not (FolderRoles.Inbox or FolderRoles.Sent or FolderRoles.Drafts or FolderRoles.Trash or FolderRoles.Spam);

    private bool FolderNotifies(Folder f)
    {
        var known = f.Notify == true;
        if (!_folderNotify.TryGetValue(f.Id, out var set)) return known;
        if (set == known) _folderNotify.Remove(f.Id);
        return set;
    }

    private void OnNavFolderContextRequested(UIElement sender, ContextRequestedEventArgs e)
    {
        if (e.Handled || (e.OriginalSource as FrameworkElement)?.DataContext is not NavItem { Kind: NavKind.Folder } item) return;
        if (!item.Key.StartsWith("folder:", StringComparison.Ordinal) || _s.State.Folder(item.Key[7..]) is not { } folder || !CanNotifyFolder(folder)) return;
        e.Handled = true;
        var on = FolderNotifies(folder);
        var toggle = new ToggleMenuFlyoutItem { Text = Loc.Get("MailFolder_Notify"), IsChecked = on, Icon = new FontIcon { Glyph = Glyph.NotifyReplies } };
        AutomationProperties.SetAutomationId(toggle, "FolderMenuNotify");
        toggle.Click += async (_, _) => await SetFolderNotifyAsync(folder, !on);
        var menu = new MenuFlyout();
        menu.Items.Add(toggle);
        var anchor = NavList.ContainerFromItem(item) as FrameworkElement ?? NavList;
        if (e.TryGetPosition(anchor, out var p)) menu.ShowAt(anchor, new FlyoutShowOptions { Position = p });
        else menu.ShowAt(anchor);
    }

    private async Task SetFolderNotifyAsync(Folder folder, bool on)
    {
        if (_s.Api is not { } api) return;
        _folderNotify[folder.Id] = on;
        try
        {
            await api.SendJsonAsync(HttpMethod.Patch, $"/api/v1/folders/{Uri.EscapeDataString(folder.Id)}", new JsonObject { ["notify"] = on });
            ShowNote(Loc.Format(on ? "MailFolder_NotifyOn" : "MailFolder_NotifyOff", folder.Title));
        }
        catch (PosternApiException ex)
        {
            _folderNotify.Remove(folder.Id);
            ShowNote(Loc.Format("MailFolder_NotifyFailed", SettingsText.ErrorText(ex)), error: true);
        }
    }
}
