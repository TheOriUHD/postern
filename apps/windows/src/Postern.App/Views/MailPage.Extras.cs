using System.Globalization;
using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Controls.Primitives;
using Microsoft.UI.Xaml.Input;
using Postern.App.Services;
using Postern.Core.Api;
using Postern.Core.Localization;
using Postern.Core.Models;

namespace Postern.App.Views;

/// <summary>A row of the Drafts or Scheduled list (GET /drafts, GET /outbox), shown as JSON from the API.</summary>
public sealed class SpecialRow
{
    public string Id { get; init; } = "";
    public string Kind { get; init; } = ""; // draft | outbox
    public JsonObject Json { get; init; } = new();
    public string Title { get; init; } = "";
    public string Subtitle { get; init; } = "";
    public string Meta { get; init; } = "";
    public string Glyph { get; init; } = "";
    public bool Failed { get; init; }
    public Visibility ErrorVisibility => Failed ? Visibility.Visible : Visibility.Collapsed;
    /// <summary>The third line: why it wasn't sent, where it sends from, or a draft's first words.</summary>
    public string Error { get; init; } = "";
    public Visibility DetailVisibility => string.IsNullOrWhiteSpace(Error) ? Visibility.Collapsed : Visibility.Visible;
    public string AutomationName => $"{Title}, {Subtitle}, {Meta}";
    public override string ToString() => AutomationName;
}

public sealed partial class MailPage
{
    // ─────────────────────────────────── remote images ──

    private bool ImagesShown
    {
        get => ImagesBar.Visibility == Visibility.Visible;
        set
        {
            if (value) PinTheme(ImagesBar);
            ImagesBar.Visibility = value ? Visibility.Visible : Visibility.Collapsed;
        }
    }

    private void OnHideImagesBar(object sender, RoutedEventArgs e) => ImagesShown = false;

    /// <summary>"Images from the internet are hidden · Show images · Always load from …", wrapping when narrow.</summary>
    private void BuildImagesBar(Message m)
    {
        var panel = new Compose.WrapPanel { HorizontalSpacing = 2, VerticalSpacing = 0, StretchLast = false };
        var text = new TextBlock
        {
            Text = Loc.Get("MailImages_Hidden"),
            VerticalAlignment = VerticalAlignment.Center,
            Margin = new Thickness(0, 0, 6, 0),
            TextWrapping = TextWrapping.Wrap,
        };
        panel.Children.Add(text);
        HyperlinkButton Link(string label, string auto, Func<Task> act)
        {
            var b = new HyperlinkButton { Content = label, Padding = new Thickness(6, 3, 6, 3) };
            AutomationProperties.SetAutomationId(b, auto);
            b.Click += async (_, _) => await act();
            return b;
        }
        panel.Children.Add(Link(Loc.Get("MailImages_Show"), "ImagesShow", async () => { if (_shownMessage is { } sm) await ShowMessageAsync(sm, "load"); }));
        var sender = m.From.Email;
        if (sender.Length > 0 && !IsOwnAddress(sender))
        {
            panel.Children.Add(Link(Loc.Format("MailImages_AlwaysFrom", sender), "ImagesAlwaysSender", () => AllowImages(sender)));
            // The sender's site ("news.amazon.de" → "amazon.de"), never a public mail service:
            // the same rule as web and Mac (SenderDomain).
            if (Postern.Core.Display.SenderDomain.Site(sender) is { } domain)
                panel.Children.Add(Link(Loc.Format("MailImages_AlwaysFrom", domain), "ImagesAlwaysDomain", () => AllowImages("@" + domain)));
        }
        ImagesContent.Content = panel;
    }

    /// <summary>A draft's first words, from its HTML without the quoted part.</summary>
    private static string Preview(string? html)
    {
        if (string.IsNullOrEmpty(html)) return "";
        var text = Postern.Core.Compose.DraftHtml.ToText(Postern.Core.Compose.DraftHtml.Split(html, reply: true).Body);
        text = string.Join(' ', text.Split((char[])['\r', '\n', '\t', ' '], StringSplitOptions.RemoveEmptyEntries));
        return text.Length > 160 ? text[..160] : text;
    }

    /// <summary>The empty list: an icon, a title and a sentence (web EmptyView).</summary>
    private void SetEmpty(string glyph, string title, string body = "")
    {
        ListEmptyIcon.Glyph = glyph;
        ListEmptyText.Text = title;
        ListEmptyBody.Text = body;
        ListEmptyBody.Visibility = body.Length > 0 ? Visibility.Visible : Visibility.Collapsed;
    }

    /// <summary>The web's empty-list copy per view; {key} becomes the bound shortcut.</summary>
    private void SetEmptyFor(ThreadListQuery q)
    {
        string Key(string id, string with, string without) => KeyHint(id) is { Length: > 0 } k ? Loc.Format(with, k) : Loc.Get(without);
        var view = q.View;
        if (Postern.Core.Search.SearchResults.SavedId(view) is not null) { SetEmpty("\uE721", Loc.Get("MailEmpty_SavedTitle"), Loc.Get("MailEmpty_SavedBody")); return; }
        if (view.StartsWith("folder:", StringComparison.Ordinal)) { SetEmpty("\uE8B7", Loc.Get("MailEmpty_FolderTitle"), Loc.Get("MailEmpty_FolderBody")); return; }
        if (view.StartsWith("tag:", StringComparison.Ordinal)) { SetEmpty("\uE8EC", Loc.Get("MailEmpty_TagTitle"), Key("thread.tag", "MailEmpty_TagBodyKey", "MailEmpty_TagBody")); return; }
        switch (view)
        {
            case "inbox": SetEmpty("\uE73E", Loc.Get("MailList_EmptyZeroTitle"), _s.State.Mailboxes.Count > 1 ? Loc.Format("MailList_EmptyZeroBodyMany", _s.State.Mailboxes.Count) : Loc.Get("MailList_EmptyZeroBodyOne")); break;
            case "starred": SetEmpty("\uE734", Loc.Get("MailEmpty_StarredTitle"), Key("thread.star", "MailEmpty_StarredBodyKey", "MailEmpty_StarredBody")); break;
            case "snoozed": SetEmpty("\uE823", Loc.Get("MailEmpty_SnoozedTitle"), Key("thread.snooze", "MailEmpty_SnoozedBodyKey", "MailEmpty_SnoozedBody")); break;
            case "followups": SetEmpty("\uEA8F", Loc.Get("MailEmpty_FollowupsTitle"), Loc.Get("MailEmpty_FollowupsBody")); break;
            case "screener": SetEmpty("\uE8FA", Loc.Get("MailEmpty_ScreenerTitle"), Loc.Get("MailEmpty_ScreenerBody")); break;
            case "sent": SetEmpty("\uE724", Loc.Get("MailEmpty_SentTitle"), Loc.Get("MailEmpty_SentBody")); break;
            case "archive": SetEmpty("\uE7B8", Loc.Get("MailEmpty_ArchiveTitle"), Loc.Get("MailEmpty_ArchiveBody")); break;
            case "all": SetEmpty("\uE8F1", Loc.Get("MailEmpty_AllTitle"), Loc.Get("MailEmpty_AllBody")); break;
            case "spam": SetEmpty("\uE7BA", Loc.Get("MailEmpty_SpamTitle"), Loc.Get("MailEmpty_SpamBody")); break;
            case "trash": SetEmpty("\uE74D", Loc.Get("MailEmpty_TrashTitle"), Loc.Get("MailEmpty_TrashBody")); break;
            case "search":
                SetEmpty("\uE721", Loc.Get("MailEmpty_SearchTitle"), (_searchText is { Length: > 0 } st ? Loc.Format("MailEmpty_SearchNothingMatches", st) + " " : "") + Loc.Get("MailEmpty_SearchHint"));
                break;
            default: SetEmpty("\uE715", Loc.Get("MailList_EmptyFilteredTitle"), Loc.Get("MailList_EmptyFilteredBody")); break;
        }
    }

    // ─────────────────────────────────── calendar invites ──

    private void ShowInvite(Message m)
    {
        if (m.Invite is not { } inv)
        {
            InviteCard.Visibility = Visibility.Collapsed;
            return;
        }
        var canceled = inv.Method.Equals("CANCEL", StringComparison.OrdinalIgnoreCase);
        var start = inv.Start.ToLocalTime();
        var when = inv.AllDay
            ? start.ToString("D", CultureInfo.CurrentCulture)
            : start.ToString("f", CultureInfo.CurrentCulture) + (inv.End is { } end ? " – " + end.ToLocalTime().ToString(end.ToLocalTime().Date == start.Date ? "t" : "f", CultureInfo.CurrentCulture) : "");
        var tile = new Border
        {
            Width = 52, Height = 56, CornerRadius = new CornerRadius(6), Background = (Microsoft.UI.Xaml.Media.Brush)Application.Current.Resources["PosternAccentBrush"],
            Child = new StackPanel
            {
                VerticalAlignment = VerticalAlignment.Center,
                Children =
                {
                    new TextBlock { Text = start.ToString("MMM", CultureInfo.CurrentCulture).ToUpper(CultureInfo.CurrentCulture), FontSize = 11, Foreground = Ui.Brush("#ffffff"), HorizontalAlignment = HorizontalAlignment.Center },
                    new TextBlock { Text = start.Day.ToString(CultureInfo.CurrentCulture), FontSize = 22, FontWeight = Microsoft.UI.Text.FontWeights.SemiBold, Foreground = Ui.Brush("#ffffff"), HorizontalAlignment = HorizontalAlignment.Center },
                },
            },
        };
        var info = new StackPanel { Spacing = 2 };
        var title = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 8 };
        title.Children.Add(new TextBlock { Text = string.IsNullOrEmpty(inv.Summary) ? Loc.Get("MailInvite_Title") : inv.Summary, Style = (Style)Application.Current.Resources["BodyStrongTextBlockStyle"], TextWrapping = TextWrapping.Wrap });
        if (canceled) title.Children.Add(new Border { CornerRadius = new CornerRadius(8), Padding = new Thickness(6, 1, 6, 2), Background = Ui.Brush("#c42b1c"), Child = new TextBlock { Text = Loc.Get("MailInvite_Canceled"), FontSize = 11, Foreground = Ui.Brush("#ffffff") } });
        info.Children.Add(title);
        info.Children.Add(new TextBlock { Text = when, Style = (Style)Application.Current.Resources["CaptionTextBlockStyle"] });
        if (!string.IsNullOrEmpty(inv.Location)) info.Children.Add(new TextBlock { Text = inv.Location, Style = (Style)Application.Current.Resources["CaptionTextBlockStyle"], TextWrapping = TextWrapping.Wrap });
        var going = inv.Attendees.Count(a => a.Status == "accepted");
        var parts = new List<string>();
        if (inv.Attendees.Count > 0) parts.Add(Loc.Plural("MailInvite_Invited", inv.Attendees.Count));
        if (going > 0) parts.Add(Loc.Plural("MailInvite_Going", going));
        if (inv.Organizer is { } org) parts.Add(Loc.Format("MailInvite_OrganizedBy", string.IsNullOrEmpty(org.Name) ? org.Email : org.Name));
        if (parts.Count > 0) info.Children.Add(new TextBlock { Text = string.Join(" · ", parts), Style = (Style)Application.Current.Resources["CaptionTextBlockStyle"], Foreground = Settings.SettingsUi.Res("TextFillColorSecondaryBrush") });
        if (inv.Method.Equals("REQUEST", StringComparison.OrdinalIgnoreCase) && !canceled)
        {
            var rsvp = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 6, Margin = new Thickness(0, 8, 0, 0) };
            foreach (var (label, value) in new[] { (Loc.Get("MailInvite_Going"), "accepted"), (Loc.Get("MailInvite_Maybe"), "tentative"), (Loc.Get("MailInvite_CantGo"), "declined") })
            {
                var b = new ToggleButton { Content = label, IsChecked = inv.MyStatus == value };
                AutomationProperties.SetAutomationId(b, "Rsvp-" + value);
                var v = value;
                b.Click += async (_, _) => await RespondToInvite(m, v);
                rsvp.Children.Add(b);
            }
            info.Children.Add(rsvp);
        }
        var grid = new Grid { ColumnSpacing = 14 };
        grid.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        grid.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        grid.Children.Add(tile);
        Grid.SetColumn(info, 1);
        grid.Children.Add(info);
        InviteCard.Child = grid;
        PinTheme(InviteCard);
        InviteCard.Visibility = Visibility.Visible;
    }

    // ───────────────────────────────── drafts and scheduled ──

    private bool IsSpecialView => _query.View is "drafts" or "scheduled";

    /// <summary>Drafts (GET /drafts) or Scheduled (GET /outbox: failed first, then by send time).</summary>
    private async Task LoadSpecialAsync()
    {
        var api = _s.Api;
        if (api is null) return;
        ThreadList.Visibility = Visibility.Collapsed;
        SpecialList.Visibility = Visibility.Visible;
        ShowReaderEmpty();
        ListBusy.IsActive = true;
        try
        {
            var rows = new List<SpecialRow>();
            if (_query.View == "drafts")
            {
                var res = await api.GetJsonAsync("/api/v1/drafts");
                foreach (var d in (res?["drafts"] as JsonArray ?? []).OfType<JsonObject>().OrderByDescending(d => (string?)d["updatedAt"]))
                {
                    var to = Addresses(d["to"]);
                    rows.Add(new SpecialRow
                    {
                        Id = (string?)d["id"] ?? "", Kind = "draft", Json = d, Glyph = "",
                        Title = to.Length > 0 ? to : Loc.Get("MailSpecial_NoRecipients"),
                        Subtitle = (string?)d["subject"] is { Length: > 0 } subj ? subj : Loc.Get("Mail_NoSubject"),
                        Error = Preview((string?)d["html"]),
                        Meta = DateTimeOffset.TryParse((string?)d["updatedAt"], CultureInfo.InvariantCulture, DateTimeStyles.None, out var u) ? Ui.ShortDate(u) : "",
                    });
                }
                SetEmpty("\uE70F", Loc.Get("MailSpecial_NoDraftsTitle"), Loc.Get("MailSpecial_NoDraftsBody"));
            }
            else
            {
                var res = await api.GetJsonAsync("/api/v1/outbox");
                var items = (res?["items"] as JsonArray ?? []).OfType<JsonObject>()
                    .Where(o => (string?)o["status"] is "scheduled" or "failed" or "sending")
                    .OrderBy(o => (string?)o["status"] == "failed" ? 0 : 1).ThenBy(o => (string?)o["sendAt"]);
                foreach (var o in items)
                {
                    var failed = (string?)o["status"] == "failed";
                    var device = (string?)o["owner"] == "device";
                    var at = DateTimeOffset.TryParse((string?)o["sendAt"], CultureInfo.InvariantCulture, DateTimeStyles.None, out var sa) ? sa : DateTimeOffset.Now;
                    rows.Add(new SpecialRow
                    {
                        Id = (string?)o["id"] ?? "", Kind = "outbox", Json = o, Glyph = failed ? "" : "", Failed = failed,
                        Title = Addresses(o["to"]) is { Length: > 0 } to ? to : Loc.Get("MailSpecial_NoRecipients"),
                        Subtitle = (string?)o["subject"] is { Length: > 0 } subj ? subj : Loc.Get("Mail_NoSubject"),
                        Meta = failed ? Loc.Get("MailSpecial_NotSent") : (string?)o["status"] == "sending" ? Loc.Get("MailSpecial_Sending") : Loc.Format("MailSpecial_Sends", Core.Commands.Presets.Describe(at.LocalDateTime, DateTime.Now)),
                        Error = failed ? ((string?)o["error"] ?? Loc.Get("MailSpecial_CouldntSend")) : device ? Loc.Get("MailSpecial_FromDevice") : "",
                    });
                }
                SetEmpty("\uE916", Loc.Get("MailSpecial_NothingScheduledTitle"), Loc.Get("MailSpecial_NothingScheduledBody"));
            }
            SpecialList.ItemsSource = rows;
            ListEmpty.Visibility = rows.Count == 0 ? Visibility.Visible : Visibility.Collapsed;
        }
        catch (PosternApiException e)
        {
            SpecialList.ItemsSource = null;
            SetEmpty("\uE783", Loc.Get("MailList_LoadFailed"), e.Message);
            ListEmpty.Visibility = Visibility.Visible;
        }
        finally
        {
            ListBusy.IsActive = false;
        }
    }

    private static string Addresses(JsonNode? list) => string.Join(", ", (list as JsonArray ?? []).OfType<JsonObject>()
        .Select(a => (string?)a["name"] is { Length: > 0 } n ? n : (string?)a["email"] ?? ""));

    private void OnSpecialItemClick(object sender, ItemClickEventArgs e)
    {
        if (e.ClickedItem is not SpecialRow row) return;
        if (row.Kind == "draft") ComposeWindow.Open(_s, new ComposeRequest("draft", DraftId: row.Id));
        else SpecialMenu(row).ShowAt(SpecialList.ContainerFromItem(row) as FrameworkElement ?? SpecialList);
    }

    private void OnSpecialContextRequested(UIElement sender, Microsoft.UI.Xaml.Input.ContextRequestedEventArgs e)
    {
        if ((e.OriginalSource as FrameworkElement)?.DataContext is not SpecialRow row) return;
        e.Handled = true;
        var menu = SpecialMenu(row);
        if (e.TryGetPosition(SpecialList, out var p)) menu.ShowAt(SpecialList, new FlyoutShowOptions { Position = p });
        else menu.ShowAt(SpecialList);
    }

    private MenuFlyout SpecialMenu(SpecialRow row)
    {
        var f = new MenuFlyout();
        if (row.Kind == "draft")
        {
            f.Items.Add(Item(Loc.Get("MailSpecial_Open"), Glyph.Compose, () => { ComposeWindow.Open(_s, new ComposeRequest("draft", DraftId: row.Id)); return Task.CompletedTask; }, auto: "DraftOpen"));
            f.Items.Add(Item(Loc.Get("MailSpecial_DeleteDraft"), Glyph.Delete, () => DeleteDraftAsync(row), auto: "DraftDelete"));
        }
        else
        {
            f.Items.Add(Item(row.Failed ? Loc.Get("MailSpecial_TryAgain") : Loc.Get("MailSpecial_SendNow"), "", () => OutboxAsync(row, "send-now"), auto: "OutboxSendNow"));
            f.Items.Add(Item(row.Failed ? Loc.Get("MailSpecial_Edit") : Loc.Get("MailSpecial_StopAndEdit"), "", () => OutboxAsync(row, "cancel"), auto: "OutboxEdit"));
        }
        return f;
    }

    /// <summary>Deleting a draft waits out the 6 s undo before it is really deleted (web DraftsList).</summary>
    private async Task DeleteDraftAsync(SpecialRow row)
    {
        if (SpecialList.ItemsSource is not List<SpecialRow> rows) return;
        var left = rows.Where(r => r != row).ToList();
        SpecialList.ItemsSource = left;
        ListEmpty.Visibility = left.Count == 0 ? Visibility.Visible : Visibility.Collapsed;
        var undone = false;
        ShowNote(Loc.Get("MailSpecial_DraftDeleted"), actionLabel: Loc.Get("MailAct_Undo"), action: () =>
        {
            undone = true;
            _ = LoadSpecialAsync();
            return Task.CompletedTask;
        });
        await Task.Delay(UndoMs);
        if (undone) return;
        try
        {
            await _s.Api!.SendJsonAsync(HttpMethod.Delete, $"/api/v1/drafts/{Uri.EscapeDataString(row.Id)}");
            await LoadDraftCountsAsync();
        }
        catch (PosternApiException e)
        {
            ShowNote(Loc.Format("MailSpecial_DeleteDraftFailed", e.Message), error: true);
            _ = LoadSpecialAsync();
        }
    }

    private async Task OutboxAsync(SpecialRow row, string action)
    {
        if (action == "cancel" && !row.Failed && !await ConfirmAsync(Loc.Get("MailSpecial_StopTitle"), Loc.Get("MailSpecial_StopBody"), Loc.Get("MailSpecial_StopAndEdit")))
            return;
        try
        {
            var res = await _s.Api!.SendJsonAsync(HttpMethod.Post, $"/api/v1/outbox/{Uri.EscapeDataString(row.Id)}/{action}");
            if (action == "cancel" && (string?)res?["id"] is { } draftId) ComposeWindow.Open(_s, new ComposeRequest("draft", DraftId: draftId));
            else ShowNote(row.Failed ? Loc.Get("MailSpecial_TryingAgain") : Loc.Get("MailSpecial_SendingNow"));
        }
        catch (PosternApiException e)
        {
            ShowNote(Loc.Format(action == "cancel" ? "MailSpecial_StopFailed" : "MailSpecial_SendFailed", e.Message), error: true);
        }
        await LoadDraftCountsAsync();
        await LoadSpecialAsync();
    }

    /// <summary>Counts for the Drafts and Scheduled entries in the navigation.</summary>
    private async Task LoadDraftCountsAsync()
    {
        var api = _s.Api;
        if (api is null) return;
        try
        {
            var drafts = await api.GetJsonAsync("/api/v1/drafts");
            _draftCount = (drafts?["drafts"] as JsonArray)?.Count ?? 0;
            var outbox = await api.GetJsonAsync("/api/v1/outbox");
            var items = (outbox?["items"] as JsonArray ?? []).OfType<JsonObject>().ToList();
            _outboxFailed = items.Count(i => (string?)i["status"] == "failed");
            _outboxCount = items.Count(i => (string?)i["status"] == "scheduled" && (bool?)i["isUndoWindow"] != true);
            SetDraftsAndOutbox(drafts?["drafts"] as JsonArray, items);
            BuildNav();
            FailedBanner.IsOpen = _outboxFailed > 0 && _query.View != "scheduled";
            FailedBanner.Title = Loc.Plural("MailSpecial_FailedBanner", _outboxFailed);
        }
        catch (PosternApiException e)
        {
            Log.Info("drafts/outbox: " + e.Message);
        }
    }

    private void OnReviewFailed(object sender, RoutedEventArgs e) => SelectNav("view:scheduled");

    // ─────────────────────────────────── palette and help ──

    /// <summary>Ctrl+K: every command by name, with its shortcut (web CommandPalette).</summary>
    private static string GroupName(string group) => group switch
    {
        "Conversation" => Loc.Get("MailPalette_GroupConversation"),
        "Compose" => Loc.Get("MailPalette_GroupCompose"),
        "Navigation" => Loc.Get("MailPalette_GroupNavigation"),
        "Go to" => Loc.Get("MailPalette_GroupGoTo"),
        "Folders" => Loc.Get("MailPalette_GroupFolders"),
        "Tags" => Loc.Get("MailPalette_GroupTags"),
        "Spaces" => Loc.Get("MailPalette_GroupSpaces"),
        "App" => Loc.Get("MailPalette_GroupApp"),
        "Search" => Loc.Get("MailPalette_GroupSearch"),
        _ => group,
    };

    private async Task ShowPaletteAsync()
    {
        // The web's palette (features/palette/commands.ts): conversation commands only when there is
        // something to act on, reply and forward only with a conversation open; groups in its order.
        var hasTarget = SelectedThreads.Count > 0 || _shownThreadId is not null || FocusedThread(FocusManager.GetFocusedElement(XamlRoot)) is not null;
        var commands = new List<(string Label, string Group, string Keys, Func<Task> Run)>();
        void Add(string label, string group, Func<Task> run, string keys = "") => commands.Add((label, group, keys, run));
        Func<Task> Do(Action a) => () => { a(); return Task.CompletedTask; };
        foreach (var sc in Postern.Core.Settings.ShortcutModel.All)
        {
            if (sc.Id is "app.palette" or "compose.send") continue;
            if (sc.Group == "Conversation" && sc.Id != "app.undo" && !hasTarget) continue;
            if (sc.Id is "thread.reply" or "thread.replyAll" or "thread.forward" && _shownThreadId is null) continue;
            var id = sc.Id;
            Add(sc.Label, sc.Group == "Conversation" && id == "app.undo" ? "App" : sc.Group, () => RunShortcutAsync(id), KeyHint(id));
            if (id == "select.all") Add(Loc.Get("MailPalette_ClearSelection"), "Navigation", Do(ClearSelection));
        }
        try
        {
            // "New message from {email}" for each sender address (identities live on the Hub).
            if (_s.Api is { } api && await api.GetJsonAsync("/api/v1/identities") is { } ids)
                foreach (var i in (ids["identities"] as System.Text.Json.Nodes.JsonArray ?? []).OfType<System.Text.Json.Nodes.JsonObject>())
                    if ((string?)i["id"] is { } iid && (string?)i["email"] is { Length: > 0 } email)
                        Add(Loc.Format("MailPalette_NewFrom", email), "Compose", Do(() => ComposeWindow.Open(_s, new ComposeRequest("new", IdentityId: iid))));
        }
        catch (PosternApiException)
        {
            // offline: the plain "New message" is still there
        }
        foreach (var n in _nav.Where(n => n.Query is not null))
        {
            var key = n.Key;
            var (label, group) = n.Kind switch
            {
                NavKind.Mailbox => (Loc.Format("MailPalette_InboxOf", n.Label), "Go to"),
                NavKind.Folder => ($"{n.Title}", "Folders"),
                NavKind.Tag => ($"{n.Label}", "Tags"),
                NavKind.Space => (Loc.Format("MailPalette_SwitchTo", n.Label), "Spaces"),
                _ => (Loc.Format("MailPalette_GoTo", n.Title), "Go to"),
            };
            // The g-shortcuts already offer "Go to Sent" etc. with their keys; one entry each.
            if (commands.Any(c => c.Label.Equals(label, StringComparison.CurrentCultureIgnoreCase))) continue;
            Add(label, group, Do(() => SelectNav(key)));
        }
        if (_nav.Any(n => n.Kind == NavKind.Space)) Add(Loc.Get("MailList_ShowAllMailboxes"), "Spaces", Do(() => SelectNav("view:inbox")));
        var admin = _s.State.User?.Role == "admin";
        foreach (var sec in Postern.Core.Settings.SettingsSections.Visible(admin))
        {
            var id = sec.Id;
            Add(Loc.Format("MailPalette_Settings", sec.Label), "App", Do(() => Settings.SettingsWindow.Open(_s, id)));
        }
        Add(Loc.Get("MailPalette_AddMailbox"), "App", Do(() => Settings.SettingsWindow.Open(_s, "mailboxes/add")));
        Add(Loc.Get("MailPalette_ConnectDevice"), "App", Do(() => Settings.SettingsWindow.Open(_s, "devices/pair")));
        foreach (var (label, value) in new[] { (Loc.Get("MailPalette_ThemeDark"), "dark"), (Loc.Get("MailPalette_ThemeLight"), "light"), (Loc.Get("MailPalette_ThemeSystem"), "system") })
            if (_s.Setting("theme", "system") != value) Add(label, "App", () => SetAccountSettingAsync("theme", value));
        var compact = _s.Setting("density", "comfortable") == "compact";
        Add(Loc.Get(compact ? "MailPalette_DensityComfortable" : "MailPalette_DensityCompact"), "App", () => SetAccountSettingAsync("density", compact ? "comfortable" : "compact"));
        foreach (var (label, value) in new[] { (Loc.Get("MailPalette_PaneRight"), "right"), (Loc.Get("MailPalette_PaneBottom"), "bottom"), (Loc.Get("MailPalette_PaneOff"), "off") })
            if (_s.Setting("readingPane", "right") != value) Add(label, "App", () => SetAccountSettingAsync("readingPane", value));
        Add(Loc.Get("MailPalette_CheckMail"), "App", CheckMailAsync, "F5");
        Add(Loc.Get("MailPalette_OpenHub"), "App", Do(OpenHub));
        if (HostWindow is MainWindow { CanLock: true } main) Add(Loc.Get("MailPalette_Lock"), "App", Do(() => main.LockNow()));
        Add(Loc.Get("MailPalette_SignOut"), "App", Do(() => OnSignOut(this, new RoutedEventArgs())));
        string[] order = ["Conversation", "Compose", "Navigation", "Go to", "Folders", "Tags", "Spaces", "App"];
        commands = [.. commands.Select((c, i) => (c, i)).OrderBy(x => Array.IndexOf(order, x.c.Group) is var g && g < 0 ? order.Length : g).ThenBy(x => x.i).Select(x => x.c)];

        var box = new AutoSuggestBox { PlaceholderText = Loc.Get("MailPalette_Placeholder"), QueryIcon = new SymbolIcon(Symbol.Find) };
        AutomationProperties.SetAutomationId(box, "PaletteBox");
        var list = new ListView { Height = 360, SelectionMode = ListViewSelectionMode.Single, IsItemClickEnabled = true };
        AutomationProperties.SetAutomationId(list, "PaletteList");
        ContentDialog? dialog = null;
        Func<Task>? chosen = null;
        void Fill(string q)
        {
            list.Items.Clear();
            var shown = commands.Where(c => q.Length == 0 || WordPrefixMatch(q, c.Label + " " + GroupName(c.Group))).ToList();
            // Typed text can always be searched for (web: the "Search mail" group).
            if (q.Length > 0) shown.Add((Loc.Format("MailPalette_SearchFor", q), "Search", "", Do(() => SubmitSearch(q))));
            foreach (var c in shown)
            {
                var row = new Grid { ColumnSpacing = 12, Tag = c.Run };
                row.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
                row.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
                row.Children.Add(new TextBlock { Text = c.Label, VerticalAlignment = VerticalAlignment.Center });
                var k = Keycaps(c.Keys);
                Grid.SetColumn(k, 1);
                row.Children.Add(k);
                AutomationProperties.SetName(row, c.Label);
                list.Items.Add(row);
            }
            if (list.Items.Count > 0) list.SelectedIndex = 0;
        }
        Fill("");
        box.TextChanged += (_, _) => Fill(box.Text.Trim());
        // PreviewKeyDown: the AutoSuggestBox's own TextBox eats Enter (QuerySubmitted) and the arrows.
        box.PreviewKeyDown += (_, e) =>
        {
            if (e.Key == Windows.System.VirtualKey.Down && list.Items.Count > 0) { list.SelectedIndex = Math.Min(list.SelectedIndex + 1, list.Items.Count - 1); list.ScrollIntoView(list.SelectedItem); e.Handled = true; }
            else if (e.Key == Windows.System.VirtualKey.Up && list.Items.Count > 0) { list.SelectedIndex = Math.Max(list.SelectedIndex - 1, 0); list.ScrollIntoView(list.SelectedItem); e.Handled = true; }
            else if (e.Key == Windows.System.VirtualKey.Enter && list.SelectedItem is Grid g) { chosen = g.Tag as Func<Task>; dialog?.Hide(); e.Handled = true; }
            else if (e.Key == Windows.System.VirtualKey.Escape) { dialog?.Hide(); e.Handled = true; }
        };
        box.QuerySubmitted += (_, _) =>
        {
            if (chosen is null && list.SelectedItem is Grid g) { chosen = g.Tag as Func<Task>; dialog?.Hide(); }
        };
        list.ItemClick += (_, e) =>
        {
            chosen = (e.ClickedItem as Grid)?.Tag as Func<Task>;
            dialog?.Hide();
        };
        dialog = new ContentDialog
        {
            XamlRoot = XamlRoot,
            Content = new StackPanel { Spacing = 8, Width = 520, Children = { box, list } },
            CloseButtonText = Loc.Get("MailAct_Close"),
            RequestedTheme = ActualTheme,
        };
        Roomy(dialog);
        dialog.Opened += (_, _) => box.Focus(FocusState.Programmatic);
        await dialog.ShowAsync();
        if (chosen is not null) await chosen();
    }

    /// <summary>?: the shortcuts by group, with the fixed keys (web ShortcutsHelp).</summary>
    private async Task ShowShortcutHelpAsync()
    {
        // Right padding keeps the keys clear of the scroll bar.
        var panel = new StackPanel { Spacing = 14, Width = 520, Padding = new Thickness(0, 0, 18, 0) };
        foreach (var group in Postern.Core.Settings.ShortcutModel.Groups)
        {
            var g = new StackPanel { Spacing = 4 };
            g.Children.Add(new TextBlock { Text = GroupName(group), Style = (Style)Application.Current.Resources["BodyStrongTextBlockStyle"] });
            var rows = Postern.Core.Settings.ShortcutModel.All.Where(s => s.Group == group).Select(s => (s.Label, KeyHint(s.Id)))
                .Concat(Postern.Core.Settings.ShortcutModel.Fixed.Where(f => f.Group == group).Select(f => (f.Label, Postern.Core.Settings.ShortcutModel.Display(f.Keys))))
                .Concat(group == "Conversation" && !_keys.SingleKeysOff ? new[] { (Loc.Get("Shortcuts_TagDigits"), "1 … 9") } : Array.Empty<(string, string)>());
            foreach (var (label, keys) in rows)
            {
                var row = new Grid { MinHeight = 28, ColumnSpacing = 12 };
                row.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
                row.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
                row.Children.Add(new TextBlock { Text = label, VerticalAlignment = VerticalAlignment.Center });
                var k = Keycaps(keys);
                Grid.SetColumn(k, 1);
                row.Children.Add(k);
                g.Children.Add(row);
            }
            panel.Children.Add(g);
        }
        var settings = new HyperlinkButton { Content = Loc.Get("MailHelp_ChangeInSettings") };
        settings.Click += (_, _) => Settings.SettingsWindow.Open(_s, "shortcuts");
        panel.Children.Add(settings);
        var help = new ContentDialog
        {
            XamlRoot = XamlRoot,
            Title = Loc.Get("MailHelp_Title"),
            Content = new ScrollViewer { Content = panel, MaxHeight = 520 },
            CloseButtonText = Loc.Get("MailAct_Close"),
            RequestedTheme = ActualTheme,
        };
        Roomy(help);
        await help.ShowAsync();
    }

    /// <summary>Every typed word starts a word of the text (web palette filtering): "go sp" finds "Go to Spam".</summary>
    private static bool WordPrefixMatch(string query, string text)
    {
        var words = text.Split((char[])[' ', ':', '·', '(', ')', '…', '“', '”', '-', '@', '.'], StringSplitOptions.RemoveEmptyEntries);
        return query.Split(' ', StringSplitOptions.RemoveEmptyEntries)
            .All(q => words.Any(w => w.StartsWith(q, StringComparison.CurrentCultureIgnoreCase)));
    }

    /// <summary>A palette setting (theme, density, reading pane): applied at once, put back if the Hub refuses.</summary>
    private async Task SetAccountSettingAsync(string key, string value)
    {
        var before = _s.AccountSettings.DeepClone().AsObject();
        var next = _s.AccountSettings.DeepClone().AsObject();
        next[key] = value;
        _s.SetSettings(next, _s.DeviceSettings);
        if (key == "theme" && !AppSession.ThemeForced) AppTheme.Set(AppTheme.Parse(value));
        try
        {
            if (_s.Api is not { } api) throw new PosternApiException(null, "network", "Not connected.");
            await api.SendJsonAsync(HttpMethod.Patch, "/api/v1/settings", new System.Text.Json.Nodes.JsonObject { ["account"] = new System.Text.Json.Nodes.JsonObject { [key] = value } });
        }
        catch (PosternApiException e)
        {
            _s.SetSettings(before, _s.DeviceSettings);
            if (key == "theme" && !AppSession.ThemeForced) AppTheme.Set(AppTheme.Parse(_s.Setting("theme", "system")));
            ShowNote(Loc.Format("MailPalette_SettingNotSaved", e.Message), error: true);
        }
    }

    /// <summary>"Shift+H", "G then I": each key in a small keycap, "then" between chords.</summary>
    private static FrameworkElement Keycaps(string keys)
    {
        var row = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 4, VerticalAlignment = VerticalAlignment.Center };
        if (keys.Length == 0)
        {
            row.Children.Add(new TextBlock { Text = "—", Foreground = Settings.SettingsUi.Res("TextFillColorTertiaryBrush") });
            return row;
        }
        var chords = keys.Split(" then ", StringSplitOptions.RemoveEmptyEntries);
        for (var i = 0; i < chords.Length; i++)
        {
            if (i > 0) row.Children.Add(new TextBlock { Text = Loc.Get("MailKeys_Then"), FontSize = 12, VerticalAlignment = VerticalAlignment.Center, Foreground = Settings.SettingsUi.Res("TextFillColorSecondaryBrush") });
            // "Ctrl++" keeps its plus key.
            var parts = chords[i].EndsWith("++", StringComparison.Ordinal) ? [.. chords[i][..^2].Split('+'), "+"] : chords[i].Split('+');
            foreach (var key in parts.Where(p => p.Length > 0))
                row.Children.Add(new Border
                {
                    MinWidth = 22, Padding = new Thickness(6, 1, 6, 2), CornerRadius = new CornerRadius(4), BorderThickness = new Thickness(1, 1, 1, 2),
                    Background = Settings.SettingsUi.Res("ControlFillColorDefaultBrush"),
                    BorderBrush = Settings.SettingsUi.Res("ControlStrokeColorDefaultBrush"),
                    Child = new TextBlock { Text = key switch { "Ctrl" => Loc.Get("MailKeys_Ctrl"), "Shift" => Loc.Get("MailKeys_Shift"), _ => key }, FontSize = 12, HorizontalAlignment = HorizontalAlignment.Center, Foreground = Settings.SettingsUi.Res("TextFillColorSecondaryBrush") },
                });
        }
        return row;
    }

    /// <summary>ContentDialog caps itself at 548 px including its 24 px padding, which clips 520 px content.</summary>
    private static void Roomy(ContentDialog dialog) => dialog.Resources["ContentDialogMaxWidth"] = 640.0;
}
