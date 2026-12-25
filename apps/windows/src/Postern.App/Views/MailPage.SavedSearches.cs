using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Input;
using Postern.App.Services;
using Postern.Core.Api;
using Postern.Core.Localization;
using Postern.Core.Models;
using Postern.Core.Search;
using Postern.Core.Settings;

namespace Postern.App.Views;

/// <summary>
/// Saved searches (smart folders) in the sidebar: splits with placement "sidebar" in a section of
/// their own, each with its unread count (GET /counts splits), opening view "saved:&lt;id&gt;".
/// Right-click: rename, edit the search, show it in the inbox as a tab instead, delete. They
/// sync like splits (entity "split" in the change feed). Capability "savedSearches".
/// </summary>
public sealed partial class MailPage
{
    private List<Split> _savedSearches = [];

    private void InitSavedSearches()
    {
        _s.MailChanged += c =>
        {
            if (c.Splits) _ = LoadSavedSearchesAsync();
        };
        NavList.ContextRequested += OnSavedSearchContext;
        _ = LoadSavedSearchesAsync();
    }

    private async Task LoadSavedSearchesAsync()
    {
        if (_s.Api is not { } api) return;
        List<Split> saved = [];
        if (HasCapability(SearchCapabilities.SavedSearches))
        {
            try
            {
                saved = SearchResults.SavedSearches(await api.GetSplitsAsync());
            }
            catch (PosternApiException e)
            {
                Log.Info("saved searches: " + e.Message);
                return;
            }
        }
        var same = saved.Count == _savedSearches.Count && saved.Zip(_savedSearches).All(p => p.First.Id == p.Second.Id && p.First.Name == p.Second.Name && p.First.Query == p.Second.Query);
        _savedSearches = saved;
        Log.Info($"saved searches: {saved.Count}");
        if (!same) BuildNav();
        // The saved search on screen was deleted (here or on another device): back to the Inbox.
        if (SearchResults.SavedId(_query.View) is { } open && saved.All(s => s.Id != open) && _searchText is null)
        {
            _currentNav = null;
            SelectNav("view:inbox");
        }
        else if (!same && SearchResults.SavedId(_query.View) is { } shown && saved.FirstOrDefault(s => s.Id == shown) is { } now && _listTitle != now.Name)
        {
            _listTitle = now.Name;
            ListTitle.Text = now.Name;
        }
    }

    /// <summary>The sidebar's "Saved searches" section (after Favorites).</summary>
    private void AddSavedSearches(List<NavItem> items)
    {
        if (_savedSearches.Count == 0) return;
        items.Add(new NavItem { Kind = NavKind.Section, Key = "section:saved", Label = Loc.Get("MailNav_SavedSearches") });
        foreach (var s in _savedSearches)
            items.Add(new NavItem
            {
                Kind = NavKind.View, Key = SearchResults.SavedView(s.Id), Label = s.Name, Title = s.Name, Glyph = "\uE721", Tip = s.Query,
                Unread = UnreadText(_counts?.Splits.GetValueOrDefault(s.Id)?.Unread ?? 0),
                Query = new ThreadListQuery { View = SearchResults.SavedView(s.Id) },
            });
    }

    private void OnSavedSearchContext(UIElement sender, ContextRequestedEventArgs e)
    {
        if (e.Handled) return;
        var el = e.OriginalSource as FrameworkElement;
        if ((el?.DataContext ?? (el as ContentControl)?.Content) is not NavItem item || SearchResults.SavedId(item.Key) is not { } id) return;
        if (_savedSearches.FirstOrDefault(x => x.Id == id) is not { } s) return;
        e.Handled = true;
        var f = new MenuFlyout();
        f.Items.Add(Item(Loc.Get("MailSaved_Rename"), "\uE8AC", () => EditSavedSearchAsync(s, queryToo: false), auto: "SavedRename"));
        f.Items.Add(Item(Loc.Get("MailSaved_EditQuery"), "\uE70F", () => EditSavedSearchAsync(s, queryToo: true), auto: "SavedEdit"));
        f.Items.Add(Item(Loc.Get("MailSaved_ShowInInbox"), "\uE8A9", () => ChangeSavedSearchAsync(s, new JsonObject { ["placement"] = Split.Inbox }, Loc.Format("MailSaved_MovedToInbox", s.Name)), auto: "SavedToInbox"));
        f.Items.Add(new MenuFlyoutSeparator());
        f.Items.Add(Item(Loc.Get("MailSaved_Delete"), "\uE74D", () => DeleteSavedSearchAsync(s), auto: "SavedDelete"));
        if (e.TryGetPosition(sender, out var p)) f.ShowAt(sender, p);
        else f.ShowAt(el ?? sender as FrameworkElement);
    }

    private async Task EditSavedSearchAsync(Split s, bool queryToo)
    {
        var name = new TextBox { Header = Loc.Get("MailSearch_SaveName"), Text = s.Name, Width = 360 };
        AutomationProperties.SetAutomationId(name, "SavedName");
        var query = new TextBox { Header = Loc.Get("MailSaved_QueryLabel"), Text = s.Query ?? "", Width = 360, IsSpellCheckEnabled = false, Visibility = queryToo ? Visibility.Visible : Visibility.Collapsed };
        AutomationProperties.SetAutomationId(query, "SavedQuery");
        var d = new ContentDialog
        {
            XamlRoot = XamlRoot,
            Title = Loc.Get(queryToo ? "MailSaved_EditTitle" : "MailSaved_RenameTitle"),
            Content = new StackPanel { Spacing = 12, Children = { name, query } },
            PrimaryButtonText = Loc.Get("MailSearch_SaveButton"),
            CloseButtonText = Loc.Get("MailAct_Cancel"),
            DefaultButton = ContentDialogButton.Primary,
            RequestedTheme = ActualTheme,
        };
        d.Opened += (_, _) => (queryToo ? query : name).Focus(FocusState.Programmatic);
        if (await d.ShowAsync() != ContentDialogResult.Primary) return;
        var change = new JsonObject();
        if (name.Text.Trim() is { Length: > 0 } n && n != s.Name) change["name"] = n;
        if (queryToo && query.Text.Trim() is { Length: > 0 } q && q != s.Query) change["query"] = q;
        if (change.Count == 0) return;
        await ChangeSavedSearchAsync(s, change, null);
    }

    private async Task ChangeSavedSearchAsync(Split s, JsonObject change, string? done)
    {
        if (_s.Api is not { } api) return;
        try
        {
            await api.UpdateSplitAsync(s.Id, change);
            Log.Info("saved search: changed " + string.Join(",", change.Select(kv => kv.Key)));
            if (done is not null) ShowNote(done);
            await AfterSavedSearchChangeAsync(s.Id, reloadList: change.ContainsKey("query"));
        }
        catch (PosternApiException e)
        {
            Log.Info("saved search: change failed: " + e.Message);
            ShowNote(Loc.Format("MailSaved_Failed", SettingsText.ErrorText(e)), error: true);
        }
    }

    private async Task DeleteSavedSearchAsync(Split s)
    {
        if (_s.Api is not { } api) return;
        if (!await ConfirmAsync(Loc.Format("MailSaved_DeleteTitle", s.Name), Loc.Get("MailSaved_DeleteBody"), Loc.Get("MailSaved_Delete"))) return;
        try
        {
            await api.DeleteSplitAsync(s.Id);
            Log.Info("saved search: deleted");
            ShowNote(Loc.Format("MailSaved_Deleted", s.Name));
            await AfterSavedSearchChangeAsync(s.Id, reloadList: false);
        }
        catch (PosternApiException e)
        {
            Log.Info("saved search: delete failed: " + e.Message);
            ShowNote(Loc.Format("MailSaved_Failed", SettingsText.ErrorText(e)), error: true);
        }
    }

    private async Task AfterSavedSearchChangeAsync(string id, bool reloadList)
    {
        await LoadSavedSearchesAsync();
        _ = LoadSplitsAsync();
        _ = LoadCountsAsync();
        if (reloadList && SearchResults.SavedId(_query.View) == id) _ = ReloadListAsync(keepSelection: false);
    }
}
