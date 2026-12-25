using System.Globalization;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Documents;
using Microsoft.UI.Xaml.Media;
using Postern.App.Services;
using Postern.App.Views.Compose;
using Postern.Core.Api;
using Postern.Core.Localization;
using Postern.Core.Models;
using Postern.Core.Search;
using Postern.Core.Settings;

namespace Postern.App.Views;

/// <summary>
/// Search beyond the box (web SearchBar / ThreadList search parts): filter chips under the list
/// title (From, To, Date, Has attachment, Unread, Folder, Mailbox) that write operators into
/// the query, "Search all mail instead" for a search scoped to a folder or view, "Save search"
/// (a saved search in the sidebar), "Top results" above the newest-first list and "Search on
/// server" below it. The chips, top results and server search are gated on the Hub's
/// capabilities where they need the Hub.
/// </summary>
public sealed partial class MailPage
{
    private StackPanel? _searchBar;
    private WrapPanel? _chips;
    private StackPanel? _searchLinks;
    private HyperlinkButton? _allMailLink, _saveSearchLink;
    private StackPanel? _topPanel;
    private StackPanel? _serverPanel;
    private List<ThreadSummary> _top = [];
    private List<ThreadSummary> _serverThreads = [];
    private List<string> _serverNotes = [];
    private string _serverState = "idle";
    private string? _serverError;
    private CancellationTokenSource? _topCts, _serverCts, _chipSuggestCts;

    private bool HasCapability(string capability)
    {
        IEnumerable<string> caps = _s.State.Hub?.Capabilities ?? [];
#if DEBUG
        caps = caps.Concat(DevOptions.ExtraCapabilities);
#endif
        return caps.Contains(capability);
    }

    private bool IsSearching => _query.View == "search" && _searchText is not null;

    private void InitSearchDepth()
    {
        // Chips and links under the list's title, in a row of the header of their own.
        _searchBar = new StackPanel { Spacing = 4, Margin = new Thickness(0, 8, 4, 0), Visibility = Visibility.Collapsed };
        _chips = new WrapPanel { StretchLast = false, HorizontalSpacing = 6, VerticalSpacing = 6 };
        AutomationProperties.SetName(_chips, Loc.Get("MailChips_Automation"));
        AutomationProperties.SetAutomationId(_chips, "SearchChips");
        _searchBar.Children.Add(_chips);
        _searchLinks = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 2, Margin = new Thickness(-8, 0, 0, 0) };
        _allMailLink = LinkButton(Loc.Get("MailSearch_AllMailInstead"), "SearchAllMail", "\uE721", OnSearchAllMail);
        _saveSearchLink = LinkButton(Loc.Get("MailSearch_Save"), "SaveSearch", "\uE74E", () => _ = SaveSearchAsync());
        _searchLinks.Children.Add(_allMailLink);
        _searchLinks.Children.Add(_saveSearchLink);
        _searchBar.Children.Add(_searchLinks);
        ListHeader.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
        Grid.SetRow(_searchBar, ListHeader.RowDefinitions.Count - 1);
        Grid.SetColumnSpan(_searchBar, 3);
        ListHeader.Children.Add(_searchBar);

        // Top results above the list; the server's answer below it, after "Loading older conversations".
        _topPanel = new StackPanel { Visibility = Visibility.Collapsed, HorizontalAlignment = HorizontalAlignment.Stretch };
        AutomationProperties.SetAutomationId(_topPanel, "TopResults");
        ThreadList.Header = _topPanel;
        var oldFooter = ThreadList.Footer as UIElement;
        ThreadList.Footer = null;
        var footer = new StackPanel();
        if (oldFooter is not null) footer.Children.Add(oldFooter);
        _serverPanel = new StackPanel { Visibility = Visibility.Collapsed, Spacing = 6, Padding = new Thickness(0, 4, 0, 16) };
        AutomationProperties.SetAutomationId(_serverPanel, "ServerSearch");
        footer.Children.Add(_serverPanel);
        ThreadList.Footer = footer;
    }

    private static HyperlinkButton LinkButton(string text, string auto, string glyph, Action act)
    {
        var content = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 6 };
        content.Children.Add(new FontIcon { Glyph = glyph, FontSize = 12 });
        content.Children.Add(new TextBlock { Text = text });
        var b = new HyperlinkButton { Content = content, Padding = new Thickness(8, 3, 8, 4) };
        AutomationProperties.SetName(b, text);
        AutomationProperties.SetAutomationId(b, auto);
        b.Click += (_, _) => act();
        return b;
    }

    /// <summary>Chips, links, top results and the server row for the list on screen (called on every list load).</summary>
    private void UpdateSearchChrome()
    {
        if (_searchBar is null) return;
        if (!IsSearching)
        {
            _searchBar.Visibility = Visibility.Collapsed;
            _topPanel!.Visibility = Visibility.Collapsed;
            _serverPanel!.Visibility = Visibility.Collapsed;
            return;
        }
        BuildChips();
        _allMailLink!.Visibility = QueryEdit.HasScope(_query.Q) || _query.Mailbox is not null ? Visibility.Visible : Visibility.Collapsed;
        _saveSearchLink!.Visibility = HasCapability(SearchCapabilities.SavedSearches) ? Visibility.Visible : Visibility.Collapsed;
        _searchLinks!.Visibility = _allMailLink.Visibility == Visibility.Visible || _saveSearchLink.Visibility == Visibility.Visible ? Visibility.Visible : Visibility.Collapsed;
        _searchBar.Visibility = Visibility.Visible;
    }

    /// <summary>A new list: no top results or server answer from the last one; top results asked for when the Hub ranks.</summary>
    private void ResetSearchExtras(ThreadListQuery query)
    {
        _topCts?.Cancel();
        _serverCts?.Cancel();
        _top = [];
        _serverThreads = [];
        _serverNotes = [];
        _serverError = null;
        _serverState = "idle";
        RenderTop();
        RenderServer();
        // Shown again once this list has loaded (UpdateSearchFooter).
        if (_serverPanel is not null) _serverPanel.Visibility = Visibility.Collapsed;
        if (query.View == "search" && HasCapability(SearchCapabilities.Top) && SearchResults.HasFreeText(query.Q))
            _ = LoadTopAsync(query);
    }

    // ───────────────────────────────────────────── filter chips ──

    private void BuildChips()
    {
        var c = _chips!;
        c.Children.Clear();
        var q = _query.Q ?? "";
        c.Children.Add(PersonChip("from", QueryEdit.From(q), "MailChips_From", "MailChips_FromValue", QueryEdit.WithFrom, "ChipFrom"));
        c.Children.Add(PersonChip("to", QueryEdit.To(q), "MailChips_To", "MailChips_ToValue", QueryEdit.WithTo, "ChipTo"));
        c.Children.Add(DateChip(q));
        c.Children.Add(AttachmentChip(q));
        var unread = QueryEdit.Unread(q);
        var u = Chip(Loc.Get("MailChips_Unread"), unread, "ChipUnread", chevron: false);
        u.Click += (_, _) => ApplyChipQuery(QueryEdit.WithUnread(_query.Q, !unread));
        c.Children.Add(u);
        c.Children.Add(FolderChip(q));
        if (_s.State.Mailboxes.Count > 1) c.Children.Add(MailboxChip(q));
    }

    /// <summary>A chip: a rounded button, accent-coloured while its filter is in the query.</summary>
    private static Button Chip(string label, bool active, string auto, bool chevron = true)
    {
        var content = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 6 };
        content.Children.Add(new TextBlock { Text = label, MaxWidth = 200, TextTrimming = TextTrimming.CharacterEllipsis, VerticalAlignment = VerticalAlignment.Center });
        if (chevron) content.Children.Add(new FontIcon { Glyph = "\uE70D", FontSize = 9, VerticalAlignment = VerticalAlignment.Center });
        var b = new Button { Content = content };
        if (active) b.Style = (Style)Application.Current.Resources["AccentButtonStyle"];
        b.Padding = new Thickness(11, 3, chevron ? 9 : 11, 4);
        b.CornerRadius = new CornerRadius(13);
        b.MinHeight = 26;
        AutomationProperties.SetName(b, label);
        AutomationProperties.SetAutomationId(b, auto);
        if (active) AutomationProperties.SetItemStatus(b, Loc.Get("MailChips_Active"));
        return b;
    }

    /// <summary>A search that the chips changed: run it (nothing left: back to the list it came from).</summary>
    private void ApplyChipQuery(string q)
    {
        var t = q.Trim();
        Log.Info("search: chip");
        if (t.Length == 0)
        {
            _search.Text = "";
            EndSearch();
            return;
        }
        SubmitSearch(t);
    }

    private MenuFlyoutItem ClearItem(Func<string?, string> remove)
    {
        var i = new MenuFlyoutItem { Text = Loc.Get("MailChips_Clear"), Icon = new FontIcon { Glyph = "\uE711" } };
        AutomationProperties.SetAutomationId(i, "ChipClear");
        i.Click += (_, _) => ApplyChipQuery(remove(_query.Q));
        return i;
    }

    /// <summary>From / To: a name or address, with the engine's contact suggestions.</summary>
    private Button PersonChip(string op, string? value, string labelKey, string valueKey, Func<string?, string?, string> with, string auto)
    {
        var b = Chip(value is null ? Loc.Get(labelKey) : Loc.Format(valueKey, value), value is not null, auto);
        var flyout = new Flyout { Placement = Microsoft.UI.Xaml.Controls.Primitives.FlyoutPlacementMode.BottomEdgeAlignedLeft };
        var box = new AutoSuggestBox { PlaceholderText = Loc.Get("MailChips_PersonPlaceholder"), Text = value ?? "", Width = 280, UpdateTextOnSelect = false };
        AutomationProperties.SetName(box, Loc.Get(labelKey));
        AutomationProperties.SetAutomationId(box, auto + "Box");
        void Apply(string? v)
        {
            flyout.Hide();
            ApplyChipQuery(with(_query.Q, string.IsNullOrWhiteSpace(v) ? null : v.Trim()));
        }
        box.TextChanged += async (s, e) =>
        {
            if (e.Reason != AutoSuggestionBoxTextChangeReason.UserInput || _s.Api is not { } api) return;
            _chipSuggestCts?.Cancel();
            var cts = _chipSuggestCts = new CancellationTokenSource();
            var text = s.Text.Trim();
            if (text.Length == 0)
            {
                s.ItemsSource = null;
                return;
            }
            try
            {
                await Task.Delay(140, cts.Token);
                var found = await api.SuggestAsync(op + ":" + text, cts.Token);
                if (cts.IsCancellationRequested) return;
                var people = found.Where(x => x.Kind == "contact" && x.Insert.StartsWith(op + ":", StringComparison.OrdinalIgnoreCase)).Take(6).ToList();
                s.ItemsSource = people.Count > 0 ? people : null;
                s.IsSuggestionListOpen = people.Count > 0;
            }
            catch (OperationCanceledException)
            {
            }
            catch (PosternApiException ex)
            {
                Log.Info("search chip suggest: " + ex.Message);
            }
        };
        box.QuerySubmitted += (_, e) =>
            Apply(e.ChosenSuggestion is SearchSuggestion s ? s.Insert[(op.Length + 1)..].Trim().Trim('"') : e.QueryText);
        var buttons = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 8, HorizontalAlignment = HorizontalAlignment.Right };
        if (value is not null)
        {
            var clear = new Button { Content = Loc.Get("MailChips_Clear") };
            AutomationProperties.SetAutomationId(clear, "ChipClear");
            clear.Click += (_, _) => Apply(null);
            buttons.Children.Add(clear);
        }
        var ok = new Button { Content = Loc.Get("MailChips_Apply"), Style = (Style)Application.Current.Resources["AccentButtonStyle"] };
        AutomationProperties.SetAutomationId(ok, "ChipApply");
        ok.Click += (_, _) => Apply(box.Text);
        buttons.Children.Add(ok);
        flyout.Content = new StackPanel { Spacing = 10, Children = { box, buttons } };
        flyout.Opened += (_, _) => box.Focus(FocusState.Programmatic);
        b.Flyout = flyout;
        return b;
    }

    private static DateOnly Today => DateOnly.FromDateTime(DateTime.Now);

    private static string ShortDay(DateOnly d) => d.ToDateTime(TimeOnly.MinValue).ToString("d", CultureInfo.CurrentCulture);

    private Button DateChip(string q)
    {
        var range = QueryEdit.Date(q, Today);
        var label = range switch
        {
            DateRange.Any => Loc.Get("MailChips_DateAny"),
            DateRange.PastWeek => Loc.Get("MailChips_DateWeek"),
            DateRange.PastMonth => Loc.Get("MailChips_DateMonth"),
            DateRange.PastYear => Loc.Get("MailChips_DateYear"),
            _ => (QueryEdit.ParseDate(QueryEdit.After(q)), QueryEdit.Until(q)) switch
            {
                ({ } a, { } u) => Loc.Format("MailChips_DateFromTo", ShortDay(a), ShortDay(u)),
                ({ } a, null) => Loc.Format("MailChips_DateSince", ShortDay(a)),
                (null, { } u) => Loc.Format("MailChips_DateUntil", ShortDay(u)),
                _ => Loc.Get("MailChips_DateCustomLabel"),
            },
        };
        var b = Chip(label, range != DateRange.Any, "ChipDate");
        var f = new MenuFlyout { Placement = Microsoft.UI.Xaml.Controls.Primitives.FlyoutPlacementMode.BottomEdgeAlignedLeft };
        foreach (var (r, key) in new[] { (DateRange.Any, "MailChips_DateAny"), (DateRange.PastWeek, "MailChips_DateWeek"), (DateRange.PastMonth, "MailChips_DateMonth"), (DateRange.PastYear, "MailChips_DateYear") })
        {
            var i = new RadioMenuFlyoutItem { Text = Loc.Get(key), GroupName = "date", IsChecked = range == r };
            var choice = r;
            i.Click += (_, _) => ApplyChipQuery(QueryEdit.WithDate(_query.Q, choice, Today));
            f.Items.Add(i);
        }
        f.Items.Add(new MenuFlyoutSeparator());
        var custom = new RadioMenuFlyoutItem { Text = Loc.Get("MailChips_DateCustom"), GroupName = "date", IsChecked = range == DateRange.Custom };
        AutomationProperties.SetAutomationId(custom, "ChipDateCustom");
        custom.Click += async (_, _) => await CustomDateAsync();
        f.Items.Add(custom);
        b.Flyout = f;
        return b;
    }

    /// <summary>"Custom range…": two date pickers; either may stay empty.</summary>
    private async Task CustomDateAsync()
    {
        var q = _query.Q;
        DateTimeOffset? Day(DateOnly? d) => d is { } x ? new DateTimeOffset(x.ToDateTime(TimeOnly.MinValue)) : null;
        var start = new CalendarDatePicker { Header = Loc.Get("MailChips_DateStart"), Date = Day(QueryEdit.ParseDate(QueryEdit.After(q))), Width = 260 };
        var end = new CalendarDatePicker { Header = Loc.Get("MailChips_DateEnd"), Date = Day(QueryEdit.Until(q)), Width = 260 };
        AutomationProperties.SetAutomationId(start, "ChipDateStart");
        AutomationProperties.SetAutomationId(end, "ChipDateEnd");
        var d = new ContentDialog
        {
            XamlRoot = XamlRoot,
            Title = Loc.Get("MailChips_DateCustomTitle"),
            Content = new StackPanel { Spacing = 12, Children = { start, end } },
            PrimaryButtonText = Loc.Get("MailChips_Apply"),
            CloseButtonText = Loc.Get("MailAct_Cancel"),
            DefaultButton = ContentDialogButton.Primary,
            RequestedTheme = ActualTheme,
        };
        if (await d.ShowAsync() != ContentDialogResult.Primary) return;
        DateOnly? Pick(CalendarDatePicker p) => p.Date is { } v ? DateOnly.FromDateTime(v.Date) : null;
        var (from, until) = (Pick(start), Pick(end));
        if (from is { } a && until is { } u && u < a) (from, until) = (u, a);
        ApplyChipQuery(QueryEdit.WithDate(_query.Q, from is null && until is null ? DateRange.Any : DateRange.Custom, Today, from, until));
    }

    private static string AttachmentLabel(string kind) => kind switch
    {
        "pdf" => Loc.Get("MailChips_AttachmentPdf"),
        "document" => Loc.Get("MailChips_AttachmentDocument"),
        "spreadsheet" => Loc.Get("MailChips_AttachmentSpreadsheet"),
        "presentation" => Loc.Get("MailChips_AttachmentPresentation"),
        "image" => Loc.Get("MailChips_AttachmentImage"),
        _ => Loc.Get("MailChips_AttachmentAny"),
    };

    private Button AttachmentChip(string q)
    {
        var kind = QueryEdit.Attachment(q);
        var b = Chip(kind is null or "attachment" ? Loc.Get("MailChips_Attachment") : AttachmentLabel(kind), kind is not null, "ChipAttachment");
        var f = new MenuFlyout { Placement = Microsoft.UI.Xaml.Controls.Primitives.FlyoutPlacementMode.BottomEdgeAlignedLeft };
        if (kind is not null)
        {
            f.Items.Add(ClearItem(x => QueryEdit.WithAttachment(x, null)));
            f.Items.Add(new MenuFlyoutSeparator());
        }
        foreach (var v in QueryEdit.AttachmentValues)
        {
            var i = new RadioMenuFlyoutItem { Text = AttachmentLabel(v), GroupName = "attachment", IsChecked = kind == v };
            var value = v;
            i.Click += (_, _) => ApplyChipQuery(QueryEdit.WithAttachment(_query.Q, value));
            f.Items.Add(i);
        }
        b.Flyout = f;
        return b;
    }

    private static readonly (string Value, string Key)[] PlaceFolders =
    [
        ("inbox", "MailNav_Inbox"), ("sent", "MailNav_Sent"), ("archive", "MailNav_Archive"), ("drafts", "MailNav_Drafts"),
        ("spam", "MailNav_Spam"), ("trash", "MailNav_Trash"), ("all", "MailNav_AllMail"),
    ];

    private Button FolderChip(string q)
    {
        var value = QueryEdit.Folder(q);
        var shown = value is null ? null : PlaceFolders.FirstOrDefault(p => p.Value.Equals(value, StringComparison.OrdinalIgnoreCase)) is { Key: { } k } ? Loc.Get(k) : value;
        var b = Chip(shown is null ? Loc.Get("MailChips_Folder") : Loc.Format("MailChips_FolderValue", shown), value is not null, "ChipFolder");
        var f = new MenuFlyout { Placement = Microsoft.UI.Xaml.Controls.Primitives.FlyoutPlacementMode.BottomEdgeAlignedLeft };
        if (value is not null)
        {
            f.Items.Add(ClearItem(x => QueryEdit.WithFolder(x, null)));
            f.Items.Add(new MenuFlyoutSeparator());
        }
        void Add(string label, string v)
        {
            var i = new RadioMenuFlyoutItem { Text = label, GroupName = "folder", IsChecked = string.Equals(value, v, StringComparison.OrdinalIgnoreCase) };
            i.Click += (_, _) => ApplyChipQuery(QueryEdit.WithFolder(_query.Q, v));
            f.Items.Add(i);
        }
        foreach (var (v, key) in PlaceFolders) Add(Loc.Get(key), v);
        var custom = _s.State.AllFolders.Where(x => x.Role == FolderRoles.Custom && x.Selectable && !x.Hidden)
            .Select(x => string.IsNullOrEmpty(x.Path) ? x.Name : x.Path).Where(p => p.Length > 0)
            .Distinct(StringComparer.OrdinalIgnoreCase).Order(StringComparer.CurrentCultureIgnoreCase).Take(60).ToList();
        if (custom.Count > 0) f.Items.Add(new MenuFlyoutSeparator());
        foreach (var p in custom) Add(p, p);
        b.Flyout = f;
        return b;
    }

    private Button MailboxChip(string q)
    {
        var value = QueryEdit.Mailbox(q);
        var b = Chip(value ?? Loc.Get("MailChips_Mailbox"), value is not null, "ChipMailbox");
        var f = new MenuFlyout { Placement = Microsoft.UI.Xaml.Controls.Primitives.FlyoutPlacementMode.BottomEdgeAlignedLeft };
        if (value is not null)
        {
            f.Items.Add(ClearItem(x => QueryEdit.WithMailbox(x, null)));
            f.Items.Add(new MenuFlyoutSeparator());
        }
        foreach (var mb in _s.State.Mailboxes)
        {
            var i = new RadioMenuFlyoutItem { Text = mb.Email, GroupName = "mailbox", IsChecked = string.Equals(value, mb.Email, StringComparison.OrdinalIgnoreCase) };
            var email = mb.Email;
            i.Click += (_, _) => ApplyChipQuery(QueryEdit.WithMailbox(_query.Q, email));
            f.Items.Add(i);
        }
        b.Flyout = f;
        return b;
    }

    // ───────────────────────────────── search all mail, save search ──

    private void OnSearchAllMail()
    {
        var q = QueryEdit.Unscoped(_query.Q);
        if (q.Length == 0) q = _query.Q ?? "";
        Log.Info("search: all mail instead");
        SubmitSearch(q, allMail: true);
    }

    private async Task SaveSearchAsync()
    {
        if (_s.Api is not { } api || _query.Q is not { Length: > 0 } q) return;
        var name = new TextBox { Header = Loc.Get("MailSearch_SaveName"), Text = SearchResults.SuggestedName(q), Width = 340 };
        AutomationProperties.SetAutomationId(name, "SaveSearchName");
        var query = new TextBlock { Text = q, Style = (Style)Application.Current.Resources["CaptionTextBlockStyle"], Foreground = Settings.SettingsUi.Res("TextFillColorSecondaryBrush"), TextWrapping = TextWrapping.Wrap, IsTextSelectionEnabled = true };
        var body = new TextBlock { Text = Loc.Get("MailSearch_SaveBody"), TextWrapping = TextWrapping.Wrap, Width = 340 };
        var d = new ContentDialog
        {
            XamlRoot = XamlRoot,
            Title = Loc.Get("MailSearch_SaveTitle"),
            Content = new StackPanel { Spacing = 10, Children = { name, query, body } },
            PrimaryButtonText = Loc.Get("MailSearch_SaveButton"),
            CloseButtonText = Loc.Get("MailAct_Cancel"),
            DefaultButton = ContentDialogButton.Primary,
            RequestedTheme = ActualTheme,
        };
        d.Opened += (_, _) => name.SelectAll();
        if (await d.ShowAsync() != ContentDialogResult.Primary) return;
        var n = name.Text.Trim();
        if (n.Length == 0) n = SearchResults.SuggestedName(q);
        try
        {
            var saved = await api.CreateSavedSearchAsync(n, q);
            Log.Info("saved search: created");
            ShowNote(Loc.Format("MailSearch_Saved", saved.Name.Length > 0 ? saved.Name : n));
            await LoadSavedSearchesAsync();
            _ = LoadCountsAsync();
        }
        catch (PosternApiException e)
        {
            Log.Info("saved search: create failed: " + e.Message);
            ShowNote(Loc.Format("MailSearch_SaveFailed", SettingsText.ErrorText(e)), error: true);
        }
    }

    // ───────────────────────────────────────────── top results ──

    private async Task LoadTopAsync(ThreadListQuery query)
    {
        if (_s.Api is not { } api || query.Q is not { Length: > 0 } q) return;
        var cts = _topCts = new CancellationTokenSource();
        try
        {
            var list = await api.GetTopResultsAsync(q, query.Space, query.Mailbox, SearchResults.TopLimit, cts.Token);
            if (cts.IsCancellationRequested || _query != query) return;
            _top = SearchResults.Top(list);
            Log.Info($"search: {_top.Count} top results");
            RenderTop();
        }
        catch (OperationCanceledException)
        {
        }
        catch (PosternApiException e)
        {
            Log.Info("search top: " + e.Message);
        }
    }

    private void RenderTop()
    {
        if (_topPanel is null) return;
        _topPanel.Children.Clear();
        if (!IsSearching || _top.Count == 0)
        {
            _topPanel.Visibility = Visibility.Collapsed;
            return;
        }
        _topPanel.Children.Add(SectionLabel(Loc.Get("MailSearch_TopResults"), new Thickness(16, 6, 12, 2)));
        foreach (var t in _top) _topPanel.Children.Add(ResultRow(t, "TopResult"));
        _topPanel.Children.Add(SectionLabel(Loc.Get("MailSearch_AllResults"), new Thickness(16, 10, 12, 2)));
        _topPanel.Visibility = Visibility.Visible;
    }

    private static TextBlock SectionLabel(string text, Thickness margin) => new()
    {
        Text = text,
        Margin = margin,
        Style = (Style)Application.Current.Resources["CaptionTextBlockStyle"],
        FontWeight = Microsoft.UI.Text.FontWeights.SemiBold,
        Foreground = Settings.SettingsUi.Res("TextFillColorSecondaryBrush"),
    };

    /// <summary>A conversation outside the list (a top result or a server match): click opens it in the reading pane.</summary>
    private Button ResultRow(ThreadSummary t, string auto)
    {
        var item = Wrap(t);
        var grid = new Grid { ColumnSpacing = 10, Padding = new Thickness(8, 7, 12, 7) };
        grid.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        grid.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        grid.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        var dot = new Microsoft.UI.Xaml.Shapes.Ellipse { Width = 8, Height = 8, Fill = item.Marker, VerticalAlignment = VerticalAlignment.Top, Margin = new Thickness(0, 6, 0, 0) };
        grid.Children.Add(dot);
        var text = new StackPanel { Spacing = 1 };
        text.Children.Add(new TextBlock { Text = item.Sender, FontWeight = item.SenderWeight, TextTrimming = TextTrimming.CharacterEllipsis });
        var subject = new TextBlock { Text = item.Subject, FontWeight = item.SubjectWeight, TextTrimming = TextTrimming.CharacterEllipsis };
        MarkTerms(subject);
        text.Children.Add(subject);
        if (item.Snippet.Length > 0)
        {
            var snippet = new TextBlock { Text = item.Snippet, Style = (Style)Application.Current.Resources["CaptionTextBlockStyle"], Foreground = Settings.SettingsUi.Res("TextFillColorSecondaryBrush"), TextTrimming = TextTrimming.CharacterEllipsis, MaxLines = 1 };
            MarkTerms(snippet);
            text.Children.Add(snippet);
        }
        Grid.SetColumn(text, 1);
        grid.Children.Add(text);
        var date = new TextBlock { Text = item.Date, Style = (Style)Application.Current.Resources["CaptionTextBlockStyle"], VerticalAlignment = VerticalAlignment.Top, Margin = new Thickness(0, 2, 0, 0) };
        Grid.SetColumn(date, 2);
        grid.Children.Add(date);
        var b = new Button
        {
            Content = grid,
            HorizontalAlignment = HorizontalAlignment.Stretch,
            HorizontalContentAlignment = HorizontalAlignment.Stretch,
            Background = Ui.Transparent,
            BorderThickness = new Thickness(0),
            Padding = new Thickness(0),
            Margin = new Thickness(4, 0, 4, 0),
        };
        AutomationProperties.SetName(b, item.AutomationName);
        AutomationProperties.SetAutomationId(b, auto);
        var id = t.Id;
        b.Click += async (_, _) =>
        {
            Log.Info("search: open " + auto);
            await OpenThreadAsync(id);
        };
        return b;
    }

    /// <summary>The search words marked in a text block, like the rows (subject and snippet only).</summary>
    private void MarkTerms(TextBlock tb)
    {
        if (_terms.Count == 0) return;
        TextHighlighter? h = null;
        foreach (var (start, length) in SearchModel.HighlightRanges(tb.Text, _terms))
        {
            h ??= new TextHighlighter { Background = HighlightBrush };
            h.Ranges.Add(new TextRange { StartIndex = start, Length = length });
        }
        if (h is not null) tb.TextHighlighters.Add(h);
    }

    // ───────────────────────────────────────────── search on server ──

    /// <summary>The server row shows under a loaded search when the Hub can search providers.</summary>
    private void UpdateSearchFooter()
    {
        if (_serverPanel is null) return;
        var show = IsSearching && HasCapability(SearchCapabilities.Server) && _threads is { Loaded: true };
        if (show && _serverPanel.Children.Count == 0) RenderServer();
        _serverPanel.Visibility = show ? Visibility.Visible : Visibility.Collapsed;
    }

    /// <summary>An empty search whose server answer found something is not "Nothing matches".</summary>
    private bool ServerFoundSomething => IsSearching && _serverThreads.Count > 0;

    private void RenderServer()
    {
        if (_serverPanel is null) return;
        _serverPanel.Children.Clear();
        switch (_serverState)
        {
            case "busy":
            {
                var row = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 10, HorizontalAlignment = HorizontalAlignment.Center, Margin = new Thickness(0, 6, 0, 0) };
                row.Children.Add(new ProgressRing { IsActive = true, Width = 16, Height = 16 });
                row.Children.Add(new TextBlock { Text = Loc.Get("MailSearch_Searching"), Style = (Style)Application.Current.Resources["CaptionTextBlockStyle"], VerticalAlignment = VerticalAlignment.Center });
                AutomationProperties.SetName(row, Loc.Get("MailSearch_Searching"));
                AutomationProperties.SetLiveSetting(row, Microsoft.UI.Xaml.Automation.Peers.AutomationLiveSetting.Polite);
                _serverPanel.Children.Add(row);
                break;
            }
            case "done":
            {
                var shown = _threads?.Rows.Select(r => r.Id).ToHashSet() ?? [];
                var extra = _serverThreads.Where(t => !shown.Contains(t.Id)).ToList();
                if (extra.Count > 0)
                {
                    _serverPanel.Children.Add(SectionLabel(Loc.Plural("MailSearch_ServerSection", extra.Count), new Thickness(16, 6, 12, 2)));
                    foreach (var t in extra) _serverPanel.Children.Add(ResultRow(t, "ServerResult"));
                }
                else
                {
                    _serverPanel.Children.Add(Caption(Loc.Get("MailSearch_ServerNone"), center: true));
                }
                foreach (var n in _serverNotes) _serverPanel.Children.Add(Caption(n, center: extra.Count == 0, warn: true));
                break;
            }
            case "failed":
            {
                _serverPanel.Children.Add(Caption(Loc.Format("MailSearch_ServerError", _serverError ?? ""), center: true, warn: true));
                _serverPanel.Children.Add(ServerButton(Loc.Get("MailSearch_TryAgain")));
                break;
            }
            default:
                _serverPanel.Children.Add(ServerButton(Loc.Get("MailSearch_OnServer")));
                break;
        }
    }

    private Button ServerButton(string text)
    {
        var content = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 8 };
        content.Children.Add(new FontIcon { Glyph = "\uE753", FontSize = 14 });
        content.Children.Add(new TextBlock { Text = text });
        var b = new Button { Content = content, HorizontalAlignment = HorizontalAlignment.Center, Padding = new Thickness(14, 5, 14, 6), Margin = new Thickness(0, 4, 0, 0) };
        AutomationProperties.SetName(b, Loc.Get("MailSearch_OnServer"));
        AutomationProperties.SetAutomationId(b, "SearchOnServer");
        b.Click += async (_, _) => await SearchOnServerAsync();
        return b;
    }

    private static TextBlock Caption(string text, bool center = false, bool warn = false) => new()
    {
        Text = text,
        TextWrapping = TextWrapping.Wrap,
        TextAlignment = center ? TextAlignment.Center : TextAlignment.Left,
        HorizontalAlignment = center ? HorizontalAlignment.Center : HorizontalAlignment.Stretch,
        Margin = new Thickness(16, 2, 16, 0),
        Style = (Style)Application.Current.Resources["CaptionTextBlockStyle"],
        Foreground = Settings.SettingsUi.Res(warn ? "SystemFillColorCautionBrush" : "TextFillColorSecondaryBrush"),
    };

    private async Task SearchOnServerAsync()
    {
        if (_s.Api is not { } api || !IsSearching || _query.Q is not { Length: > 0 } q) return;
        var query = _query;
        _serverCts?.Cancel();
        var cts = _serverCts = new CancellationTokenSource();
        _serverState = "busy";
        RenderServer();
        Log.Info("search: on server");
        try
        {
            var r = await api.SearchServerAsync(new ServerSearchRequest { Q = q, Space = query.Space, Mailbox = query.Mailbox }, cts.Token);
            if (cts.IsCancellationRequested || _query != query) return;
            _serverThreads = SearchResults.NewFromServer(r.Threads, _serverThreads.Select(t => t.Id));
            _serverNotes = SearchResults.ServerNotes(r, id => _s.State.Mailbox(id)?.Email);
            _serverState = "done";
            Log.Info($"search: server found {r.Threads.Count}, {_serverNotes.Count} notes");
        }
        catch (OperationCanceledException)
        {
            return;
        }
        catch (PosternApiException e)
        {
            if (cts.IsCancellationRequested) return;
            Log.Info("search server: " + e.Message);
            _serverState = "failed";
            _serverError = SettingsText.ErrorText(e);
        }
        RenderServer();
        UpdateEmpty();
    }
}
