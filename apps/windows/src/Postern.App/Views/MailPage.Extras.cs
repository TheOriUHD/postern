using System.Globalization;
using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Controls.Primitives;
using Microsoft.UI.Xaml.Input;
using Postern.App.Services;
using Postern.Core.Api;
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

    private static readonly HashSet<string> FreeMail = new(StringComparer.OrdinalIgnoreCase)
    {
        "gmail.com", "googlemail.com", "outlook.com", "hotmail.com", "live.com", "msn.com", "yahoo.com", "icloud.com", "me.com", "mac.com",
        "gmx.de", "gmx.net", "web.de", "t-online.de", "aol.com", "proton.me", "protonmail.com", "mail.com", "yandex.com", "zoho.com",
    };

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
            Text = "Images from the internet are hidden, so the sender can't tell you opened this.",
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
        panel.Children.Add(Link("Show images", "ImagesShow", async () => { if (_shownMessage is { } sm) await ShowMessageAsync(sm, "load"); }));
        var sender = m.From.Email;
        if (sender.Length > 0 && !IsOwnAddress(sender))
        {
            panel.Children.Add(Link($"Always from {sender}", "ImagesAlwaysSender", () => AllowImages(sender)));
            var domain = sender.Contains('@') ? sender[(sender.IndexOf('@') + 1)..] : "";
            if (domain.Length > 0 && !FreeMail.Contains(domain))
                panel.Children.Add(Link($"Always from {domain}", "ImagesAlwaysDomain", () => AllowImages("@" + domain)));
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
        string Key(string id, string with, string without) => KeyHint(id) is { Length: > 0 } k ? with.Replace("{key}", k, StringComparison.Ordinal) : without;
        var view = q.View;
        if (q.Mailbox is not null && view == "inbox") { SetEmpty("\uE715", "Nothing here", "No conversations from this mailbox in this list."); return; }
        if (view.StartsWith("folder:", StringComparison.Ordinal)) { SetEmpty("\uE8B7", "This folder is empty", "Conversations you move here show up in this list."); return; }
        if (view.StartsWith("tag:", StringComparison.Ordinal)) { SetEmpty("\uE8EC", "Nothing tagged yet", Key("thread.tag", "Press {key} on a conversation to tag it.", "Tag a conversation to find it here.")); return; }
        switch (view)
        {
            case "inbox": SetEmpty("\uE73E", "Nothing left to sort", _s.State.Mailboxes.Count > 1 ? $"Every inbox is clear, all {_s.State.Mailboxes.Count} of them." : "Your inbox is clear."); break;
            case "starred": SetEmpty("\uE734", "No starred conversations", Key("thread.star", "Press {key} on a conversation to keep it close.", "Star a conversation to keep it close.")); break;
            case "snoozed": SetEmpty("\uE823", "Nothing snoozed", Key("thread.snooze", "Press {key} to hide a conversation until you need it.", "Snooze a conversation to hide it until you need it.")); break;
            case "followups": SetEmpty("\uEA8F", "No follow-ups", "Set a follow-up when you send, and you'll be reminded if nobody replies."); break;
            case "screener": SetEmpty("\uE8FA", "No new senders waiting", "People who write to you for the first time wait here until you let them in."); break;
            case "sent": SetEmpty("\uE724", "Nothing sent yet", "Messages you send from any mailbox show up here."); break;
            case "archive": SetEmpty("\uE7B8", "Archive is empty", "Archived conversations stay here and can be searched."); break;
            case "all": SetEmpty("\uE8F1", "No mail yet", "Mail from every mailbox you connect shows up here."); break;
            case "spam": SetEmpty("\uE7BA", "No spam", "Nothing in your spam folders."); break;
            case "trash": SetEmpty("\uE74D", "Trash is empty", "Deleted conversations stay here until your mail provider clears them."); break;
            case "search":
                SetEmpty("\uE721", "No results", (_searchText is { Length: > 0 } st ? $"Nothing matches “{st}”. " : "") + "Try fewer words, or narrow it down with from:, has:attachment or older_than:30d.");
                break;
            default: SetEmpty("\uE715", "Nothing here", "No conversations in this list."); break;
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
        title.Children.Add(new TextBlock { Text = string.IsNullOrEmpty(inv.Summary) ? "Invitation" : inv.Summary, Style = (Style)Application.Current.Resources["BodyStrongTextBlockStyle"], TextWrapping = TextWrapping.Wrap });
        if (canceled) title.Children.Add(new Border { CornerRadius = new CornerRadius(8), Padding = new Thickness(6, 1, 6, 2), Background = Ui.Brush("#c42b1c"), Child = new TextBlock { Text = "Canceled", FontSize = 11, Foreground = Ui.Brush("#ffffff") } });
        info.Children.Add(title);
        info.Children.Add(new TextBlock { Text = when, Style = (Style)Application.Current.Resources["CaptionTextBlockStyle"] });
        if (!string.IsNullOrEmpty(inv.Location)) info.Children.Add(new TextBlock { Text = inv.Location, Style = (Style)Application.Current.Resources["CaptionTextBlockStyle"], TextWrapping = TextWrapping.Wrap });
        var going = inv.Attendees.Count(a => a.Status == "accepted");
        var parts = new List<string>();
        if (inv.Attendees.Count > 0) parts.Add($"{inv.Attendees.Count} invited");
        if (going > 0) parts.Add($"{going} going");
        if (inv.Organizer is { } org) parts.Add("organized by " + (string.IsNullOrEmpty(org.Name) ? org.Email : org.Name));
        if (parts.Count > 0) info.Children.Add(new TextBlock { Text = string.Join(" · ", parts), Style = (Style)Application.Current.Resources["CaptionTextBlockStyle"], Foreground = Settings.SettingsUi.Res("TextFillColorSecondaryBrush") });
        if (inv.Method.Equals("REQUEST", StringComparison.OrdinalIgnoreCase) && !canceled)
        {
            var rsvp = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 6, Margin = new Thickness(0, 8, 0, 0) };
            foreach (var (label, value) in new[] { ("Going", "accepted"), ("Maybe", "tentative"), ("Can't go", "declined") })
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
                        Title = to.Length > 0 ? to : "(no recipients)",
                        Subtitle = (string?)d["subject"] is { Length: > 0 } subj ? subj : "(no subject)",
                        Error = Preview((string?)d["html"]),
                        Meta = DateTimeOffset.TryParse((string?)d["updatedAt"], CultureInfo.InvariantCulture, DateTimeStyles.None, out var u) ? Ui.ShortDate(u) : "",
                    });
                }
                SetEmpty("\uE70F", "No drafts", "Messages you start and don't send are kept here.");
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
                        Title = Addresses(o["to"]) is { Length: > 0 } to ? to : "(no recipients)",
                        Subtitle = (string?)o["subject"] is { Length: > 0 } subj ? subj : "(no subject)",
                        Meta = failed ? "Not sent" : (string?)o["status"] == "sending" ? "Sending…" : "Sends " + Core.Commands.Presets.Describe(at.LocalDateTime, DateTime.Now),
                        Error = failed ? ((string?)o["error"] ?? "It couldn't be sent.") : device ? "Sends from this device · Will be handed to your Hub when it's reachable" : "",
                    });
                }
                SetEmpty("\uE916", "Nothing scheduled", "Messages you send later wait here until it's time.");
            }
            SpecialList.ItemsSource = rows;
            ListEmpty.Visibility = rows.Count == 0 ? Visibility.Visible : Visibility.Collapsed;
        }
        catch (PosternApiException e)
        {
            SpecialList.ItemsSource = null;
            SetEmpty("\uE783", "Couldn't load this list", e.Message);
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
            f.Items.Add(Item("Open", Glyph.Compose, () => { ComposeWindow.Open(_s, new ComposeRequest("draft", DraftId: row.Id)); return Task.CompletedTask; }, auto: "DraftOpen"));
            f.Items.Add(Item("Delete draft", Glyph.Delete, () => DeleteDraftAsync(row), auto: "DraftDelete"));
        }
        else
        {
            f.Items.Add(Item(row.Failed ? "Try again" : "Send now", "", () => OutboxAsync(row, "send-now"), auto: "OutboxSendNow"));
            f.Items.Add(Item(row.Failed ? "Edit" : "Stop and edit", "", () => OutboxAsync(row, "cancel"), auto: "OutboxEdit"));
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
        ShowNote("Draft deleted", actionLabel: "Undo", action: () =>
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
            ShowNote("Couldn't delete the draft. " + e.Message, error: true);
            _ = LoadSpecialAsync();
        }
    }

    private async Task OutboxAsync(SpecialRow row, string action)
    {
        if (action == "cancel" && !row.Failed && !await ConfirmAsync("Stop sending this message?", "It goes back to your drafts, where you can change it and send it again.", "Stop and edit"))
            return;
        try
        {
            var res = await _s.Api!.SendJsonAsync(HttpMethod.Post, $"/api/v1/outbox/{Uri.EscapeDataString(row.Id)}/{action}");
            if (action == "cancel" && (string?)res?["id"] is { } draftId) ComposeWindow.Open(_s, new ComposeRequest("draft", DraftId: draftId));
            else ShowNote(row.Failed ? "Trying again" : "Sending now");
        }
        catch (PosternApiException e)
        {
            ShowNote((action == "cancel" ? "Couldn't stop it. " : "Couldn't send it. ") + e.Message, error: true);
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
            BuildNav();
            FailedBanner.IsOpen = _outboxFailed > 0 && _query.View != "scheduled";
            FailedBanner.Title = _outboxFailed == 1 ? "1 message couldn't be sent." : $"{_outboxFailed} messages couldn't be sent.";
        }
        catch (PosternApiException e)
        {
            Log.Info("drafts/outbox: " + e.Message);
        }
    }

    private void OnReviewFailed(object sender, RoutedEventArgs e) => SelectNav("view:scheduled");

    // ─────────────────────────────────── palette and help ──

    /// <summary>Ctrl+K: every command by name, with its shortcut (web CommandPalette).</summary>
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
            if (id == "select.all") Add("Clear selection", "Navigation", Do(ClearSelection));
        }
        try
        {
            // "New message from {email}" for each sender address (identities live on the Hub).
            if (_s.Api is { } api && await api.GetJsonAsync("/api/v1/identities") is { } ids)
                foreach (var i in (ids["identities"] as System.Text.Json.Nodes.JsonArray ?? []).OfType<System.Text.Json.Nodes.JsonObject>())
                    if ((string?)i["id"] is { } iid && (string?)i["email"] is { Length: > 0 } email)
                        Add($"New message from {email}", "Compose", Do(() => ComposeWindow.Open(_s, new ComposeRequest("new", IdentityId: iid))));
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
                NavKind.Mailbox => ($"Inbox of {n.Label}", "Go to"),
                NavKind.Folder => ($"{n.Title}", "Folders"),
                NavKind.Tag => ($"{n.Label}", "Tags"),
                NavKind.Space => ($"Switch to {n.Label}", "Spaces"),
                _ => ($"Go to {n.Title}", "Go to"),
            };
            // The g-shortcuts already offer "Go to Sent" etc. with their keys; one entry each.
            if (commands.Any(c => c.Label.Equals(label, StringComparison.CurrentCultureIgnoreCase))) continue;
            Add(label, group, Do(() => SelectNav(key)));
        }
        if (_nav.Any(n => n.Kind == NavKind.Space)) Add("Show all mailboxes", "Spaces", Do(() => SelectNav("view:inbox")));
        var admin = _s.State.User?.Role == "admin";
        foreach (var sec in Postern.Core.Settings.SettingsSections.Visible(admin))
        {
            var id = sec.Id;
            Add($"Settings: {sec.Label}", "App", Do(() => Settings.SettingsWindow.Open(_s, id)));
        }
        Add("Add a mailbox…", "App", Do(() => Settings.SettingsWindow.Open(_s, "mailboxes/add")));
        Add("Connect a device…", "App", Do(() => Settings.SettingsWindow.Open(_s, "devices/pair")));
        foreach (var (label, value) in new[] { ("Theme: dark", "dark"), ("Theme: light", "light"), ("Theme: match system", "system") })
            if (_s.Setting("theme", "system") != value) Add(label, "App", () => SetAccountSettingAsync("theme", value));
        var compact = _s.Setting("density", "comfortable") == "compact";
        Add(compact ? "Density: comfortable" : "Density: compact", "App", () => SetAccountSettingAsync("density", compact ? "comfortable" : "compact"));
        foreach (var (label, value) in new[] { ("Reading pane: right", "right"), ("Reading pane: bottom", "bottom"), ("Reading pane: off", "off") })
            if (_s.Setting("readingPane", "right") != value) Add(label, "App", () => SetAccountSettingAsync("readingPane", value));
        Add("Check for new mail", "App", CheckMailAsync, "F5");
        Add("Open the Hub in your browser", "App", Do(OpenHub));
        Add("Sign out", "App", Do(() => OnSignOut(this, new RoutedEventArgs())));
        string[] order = ["Conversation", "Compose", "Navigation", "Go to", "Folders", "Tags", "Spaces", "App"];
        commands = [.. commands.Select((c, i) => (c, i)).OrderBy(x => Array.IndexOf(order, x.c.Group) is var g && g < 0 ? order.Length : g).ThenBy(x => x.i).Select(x => x.c)];

        var box = new AutoSuggestBox { PlaceholderText = "Type a command or search…", QueryIcon = new SymbolIcon(Symbol.Find) };
        AutomationProperties.SetAutomationId(box, "PaletteBox");
        var list = new ListView { Height = 360, SelectionMode = ListViewSelectionMode.Single, IsItemClickEnabled = true };
        AutomationProperties.SetAutomationId(list, "PaletteList");
        ContentDialog? dialog = null;
        Func<Task>? chosen = null;
        void Fill(string q)
        {
            list.Items.Clear();
            var shown = commands.Where(c => q.Length == 0 || WordPrefixMatch(q, c.Label + " " + c.Group)).ToList();
            // Typed text can always be searched for (web: the "Search mail" group).
            if (q.Length > 0) shown.Add(($"Search mail for “{q}”", "Search", "", Do(() => SubmitSearch(q))));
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
            CloseButtonText = "Close",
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
            g.Children.Add(new TextBlock { Text = group, Style = (Style)Application.Current.Resources["BodyStrongTextBlockStyle"] });
            var rows = Postern.Core.Settings.ShortcutModel.All.Where(s => s.Group == group).Select(s => (s.Label, KeyHint(s.Id)))
                .Concat(Postern.Core.Settings.ShortcutModel.Fixed.Where(f => f.Group == group).Select(f => (f.Label, Postern.Core.Settings.ShortcutModel.Display(f.Keys))));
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
        var settings = new HyperlinkButton { Content = "Change them in Settings" };
        settings.Click += (_, _) => Settings.SettingsWindow.Open(_s, "shortcuts");
        panel.Children.Add(settings);
        var help = new ContentDialog
        {
            XamlRoot = XamlRoot,
            Title = "Keyboard shortcuts",
            Content = new ScrollViewer { Content = panel, MaxHeight = 520 },
            CloseButtonText = "Close",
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
            ShowNote("That setting wasn't saved. " + e.Message, error: true);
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
            if (i > 0) row.Children.Add(new TextBlock { Text = "then", FontSize = 12, VerticalAlignment = VerticalAlignment.Center, Foreground = Settings.SettingsUi.Res("TextFillColorSecondaryBrush") });
            // "Ctrl++" keeps its plus key.
            var parts = chords[i].EndsWith("++", StringComparison.Ordinal) ? [.. chords[i][..^2].Split('+'), "+"] : chords[i].Split('+');
            foreach (var key in parts.Where(p => p.Length > 0))
                row.Children.Add(new Border
                {
                    MinWidth = 22, Padding = new Thickness(6, 1, 6, 2), CornerRadius = new CornerRadius(4), BorderThickness = new Thickness(1, 1, 1, 2),
                    Background = Settings.SettingsUi.Res("ControlFillColorDefaultBrush"),
                    BorderBrush = Settings.SettingsUi.Res("ControlStrokeColorDefaultBrush"),
                    Child = new TextBlock { Text = key, FontSize = 12, HorizontalAlignment = HorizontalAlignment.Center, Foreground = Settings.SettingsUi.Res("TextFillColorSecondaryBrush") },
                });
        }
        return row;
    }

    /// <summary>ContentDialog caps itself at 548 px including its 24 px padding, which clips 520 px content.</summary>
    private static void Roomy(ContentDialog dialog) => dialog.Resources["ContentDialogMaxWidth"] = 640.0;
}
