using System.Text.Json.Nodes;
using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Postern.Core.Settings;

namespace Postern.App.Views.Settings;

/// <summary>
/// Settings → Sending queue (web: RulePages.tsx QueueSettings): mail the rules send and where each
/// message is, stage by stage. Retry, change the recipient, put it back, or download it.
/// </summary>
public sealed class RuleQueuePage : SettingsPage
{
    private static readonly string[] Stages = ["custody_saved", "source_removed", "queued", "sent", "done"];

    private static string StatusLabel(string s) => s switch
    {
        "waiting" => "Waiting",
        "sending" => "Sending",
        "paused" => "Paused",
        "needs_attention" => "Needs you",
        "sent" => "Sent",
        "restored" => "Put back",
        _ => s,
    };

    private static string StageLabel(string s) => s switch
    {
        "pending" => "Not started",
        "custody_saved" => "Copy saved",
        "source_removed" => "Taken out of the mailbox",
        "queued" => "Ready to send",
        "sent" => "Sent",
        "done" => "Done",
        _ => s,
    };

    private static string? ErrorLabel(string c) => c switch
    {
        "temporary" => "The mail server had a problem. It is tried again.",
        "auth" => "The mailbox needs you to sign in again.",
        "rejected" => "The mail was refused.",
        "limit" => "A daily limit was reached.",
        "breaker" => "Sending is paused because many messages went out in a short time.",
        "unconfirmed" => "We could not confirm whether this was sent. Check your Sent folder or ask a recipient; Retry sends it again.",
        _ => null,
    };

    private static string KindWord(string k) => k switch
    {
        "redirect" => "Redirect",
        "forward" => "Forward",
        "reply" => "Automatic reply",
        "capture" => "Capture",
        "delete" => "Permanent delete",
        "copy" => "Copy",
        _ => k,
    };

    /// <summary>Jobs that send mail (they have recipients); the other kinds keep or copy a message.</summary>
    private static bool IsSendingKind(string k) => k is "redirect" or "forward" or "reply";

    private static string? StatusFilter(string f) => f switch
    {
        "attention" => "needs_attention",
        "open" => "waiting,sending,paused,needs_attention",
        _ => null,
    };

    // ───────────────────────────── the count (navigation badge) ──

    private static int _attention;
    private static bool _unsupported;
    private static object? _unsupportedFor;

    /// <summary>
    /// How many queued messages need the person (the badge on the navigation item; web:
    /// ruleQueueCount.ts). A Hub without the queue (501) counts 0 and is not asked again; other
    /// failures keep the last count.
    /// </summary>
    public static Task<int> AttentionCountAsync(SettingsContext ctx) => AttentionCountAsync(ctx.Api);

    /// <summary>The same count for the mail window's "Rule mail needs you" link.</summary>
    public static async Task<int> AttentionCountAsync(Postern.Core.Api.PosternApiClient api)
    {
        if (!ReferenceEquals(_unsupportedFor, api))
        {
            _unsupportedFor = api;
            _unsupported = false;
        }
        if (_unsupported) return 0;
        try
        {
            var r = await api.GetJsonAsync("/api/v1/rules/queue" + RulePagesKit.Query(("status", "needs_attention"), ("limit", "1")));
            _attention = (int)(RuleModel.Num(r?["attention"]) ?? 0);
        }
        catch (Exception e)
        {
            if (SettingsText.IsNotImplemented(e))
            {
                _unsupported = true;
                _attention = 0;
            }
        }
        return _attention;
    }

    // ───────────────────────────── the page ──

    private readonly Loader<PagedList> _load;
    private readonly SelectorBar _tools;
    private readonly SelectorBarItem _attentionItem;
    private string _filter;
    private int _gen;
    private bool _shownOnce;

    public RuleQueuePage(SettingsContext ctx) : base(ctx)
    {
        var p = NewPage("Sending queue", "Mail your rules send, like redirects and forwards, and where each message is. Nothing here is lost: a message that can't be sent waits for you.");
        var section = SettingsUi.Section(p.Body, null, id: "queue-list");
        _filter = _attention > 0 ? "attention" : "all";
        _tools = RulePagesKit.Segmented(
            [("attention", AttentionLabel()), ("open", "Not sent yet"), ("all", "All")],
            _filter, v =>
            {
                _filter = v;
                _gen++;
                _load!.Reload();
            }, "Show", "queue-filter", out var items);
        _attentionItem = items["attention"];
        _tools.Margin = new Thickness(-8, 0, 0, 8);
        section.Children.Add(_tools);
        _load = new Loader<PagedList>(ctx, "the sending queue", () => FetchAsync(null), Render, notAvailable: "the sending queue");
        section.Children.Add(_load.View);
        _load.Reload();
    }

    public override void OnShown()
    {
        if (!_shownOnce)
        {
            _shownOnce = true;
            return;
        }
        _load.Reload();
    }

    private static string AttentionLabel() => _attention > 0 ? $"Needs you {SettingsText.Count(_attention)}" : "Needs you";

    private void SetAttention(int n)
    {
        var changed = n != _attention;
        _attention = n;
        _attentionItem.Text = AttentionLabel();
        if (changed) Ctx.QueueChanged();
    }

    private async Task<PagedList> FetchAsync(string? cursor)
    {
        try
        {
            var q = RulePagesKit.Query(("status", StatusFilter(_filter)), ("cursor", cursor), ("limit", "50"));
            var r = await Ctx.Api.GetJsonAsync("/api/v1/rules/queue" + q);
            if (RuleModel.Num(r?["attention"]) is { } n) SetAttention((int)n);
            if (cursor is null) _tools.Visibility = Visibility.Visible;
            return RulePagesKit.ToPage(r);
        }
        catch (Exception e) when (cursor is null && SettingsText.IsNotImplemented(e))
        {
            _tools.Visibility = Visibility.Collapsed;
            throw;
        }
    }

    /// <summary>After a row changed: show it, and recount the badge (web: pollQueueAttention).</summary>
    private async void Changed(JsonObject o)
    {
        _load.Update(d => d.Replace(o));
        await AttentionCountAsync(Ctx);
        _attentionItem.Text = AttentionLabel();
        Ctx.QueueChanged();
    }

    private UIElement Render(PagedList d)
    {
        if (d.Items.Count == 0)
            return SettingsUi.Empty(_filter switch
            {
                "attention" => "Nothing needs you. Rule mail is on its way.",
                "open" => "Everything was sent.",
                _ => "Nothing yet. When a rule redirects, forwards or replies, the message shows up here.",
            }, Glyphs.Send);
        var list = new StackPanel { Spacing = 4 };
        AutomationProperties.SetName(list, "Sending queue");
        foreach (var o in d.Items) list.Children.Add(Row(o));
        var gen = _gen;
        if (RulePagesKit.ShowOlder(d, () => RulePagesKit.LoadMoreAsync(Ctx, _load, FetchAsync, () => gen == _gen), "queue-more") is { } more)
            list.Children.Add(more);
        return list;
    }

    private UIElement Row(JsonObject o)
    {
        var id = RuleModel.Str(o, "id");
        var status = RuleModel.Str(o, "status");
        var kind = RuleModel.Str(o, "kind");
        var stage = RuleModel.Str(o, "stage");
        var subject = RulePagesKit.Subject(o);
        var mailboxId = RuleModel.Str(o, "mailboxId");
        var mailbox = RulePagesKit.MailboxEmail(Ctx, mailboxId);
        var rule = RuleModel.Str(o, "ruleName");
        var to = RuleModel.StrList(o["to"]);
        var open = status is not ("sent" or "restored");
        var sending = status == "sending";
        var tone = status switch
        {
            "needs_attention" => Tone.Danger,
            "paused" or "waiting" => Tone.Accent,
            "sent" => Tone.Success,
            _ => Tone.Neutral,
        };
        var header = RulePagesKit.HeaderLine(subject, SettingsUi.Badge(StatusLabel(status), tone));

        var lines = new StackPanel { Spacing = 3 };
        lines.Children.Add(SettingsUi.Caption(KindWord(kind) + (to.Count > 0 ? $" to {string.Join(", ", to)}" : "")));
        lines.Children.Add(SettingsUi.Caption(mailbox + (rule.Length > 0 ? $" · {rule}" : "")));
        lines.Children.Add(StagesView(stage));

        var errorClass = RuleModel.Str(o, "errorClass");
        var error = RuleModel.Str(o, "error");
        if ((errorClass.Length > 0 || error.Length > 0) && open)
        {
            var label = ErrorLabel(errorClass);
            var parts = new List<string>();
            if (label is not null) parts.Add(label);
            if (error.Length > 0 && error != (label ?? "")) parts.Add(error);
            lines.Children.Add(RulePagesKit.Detail(string.Join(" ", parts), status == "needs_attention"));
        }
        if (errorClass == "auth" && open)
            lines.Children.Add(SettingsUi.Link($"Sign in to {mailbox} again", () => Ctx.Navigate("mailboxes"), $"queue-signin-{id}"));
        if (o["bounce"] is JsonObject bounce)
            lines.Children.Add(RulePagesKit.Detail($"Bounced {SettingsText.InSentence(RulePagesKit.ListDate(bounce["at"]))}: {RuleModel.Str(bounce, "reason")}", true));

        var attempts = (long)(RuleModel.Num(o["attempts"]) ?? 0);
        var tries = SettingsText.Plural(attempts, "{n} try", "{n} tries");
        if (SettingsText.Date(o["nextAttemptAt"]) is { } next && open && status != "needs_attention")
            tries += $" · next try {SettingsText.InSentence(SettingsText.FutureDate(next))}";
        lines.Children.Add(SettingsUi.Caption(tries));

        var actions = SettingsUi.HStack(8);
        actions.Margin = new Thickness(0, 6, 0, 0);
        if (open)
        {
            var retry = SettingsUi.AsyncButton("Retry", () => RetryAsync(o), glyph: Glyphs.Refresh, id: $"queue-retry-{id}");
            if (sending) retry.IsEnabled = false;
            actions.Children.Add(retry);
            if (kind is "redirect" or "forward")
            {
                var rec = SettingsUi.Button("Change recipient", () => _ = RecipientsAsync(o), id: $"queue-recipients-{id}");
                if (sending) rec.IsEnabled = false;
                actions.Children.Add(rec);
            }
            var restore = SettingsUi.Button(kind == "copy" ? "Cancel copy" : "Restore to mailbox", () => _ = RestoreAsync(o, mailbox), id: $"queue-restore-{id}");
            if (sending) restore.IsEnabled = false;
            actions.Children.Add(restore);
        }
        actions.Children.Add(SettingsUi.AsyncButton("Download .eml",
            () => RulePagesKit.DownloadEmlAsync(Ctx, $"/api/v1/rules/queue/{RulePagesKit.Enc(id)}/eml", RuleModel.Str(o, "subject"), id),
            ButtonKind.Subtle, Glyphs.Download, $"queue-download-{id}"));
        lines.Children.Add(actions);

        return RulePagesKit.Row(header, lines, RulePagesKit.Time(o["createdAt"]), $"queue-row-{id}", subject);
    }

    /// <summary>The five stages, the done ones checked and the current one strong (web: rp-stages).</summary>
    private static UIElement StagesView(string stage)
    {
        var idx = Array.IndexOf(Stages, stage);
        var sp = SettingsUi.HStack(6);
        sp.Margin = new Thickness(0, 4, 0, 2);
        AutomationProperties.SetName(sp, $"Progress: {StageLabel(stage)}");
        for (var i = 0; i < Stages.Length; i++)
        {
            if (i > 0)
            {
                var chev = SettingsUi.Icon(Glyphs.ChevronRight, 8);
                chev.Foreground = SettingsUi.Res("TextFillColorTertiaryBrush");
                sp.Children.Add(chev);
            }
            var t = new TextBlock { Text = StageLabel(Stages[i]), FontSize = 12, TextWrapping = TextWrapping.NoWrap };
            if (i < idx)
            {
                t.Foreground = SettingsUi.Res("TextFillColorSecondaryBrush");
                var check = SettingsUi.Icon(Glyphs.Check, 10);
                check.Foreground = SettingsUi.Res("SystemFillColorSuccessBrush");
                sp.Children.Add(SettingsUi.HStack(4, check, t));
            }
            else if (i == idx)
            {
                t.FontWeight = FontWeights.SemiBold;
                t.Foreground = SettingsUi.Res("AccentTextFillColorPrimaryBrush");
                AutomationProperties.SetName(t, $"{t.Text} (current step)");
                sp.Children.Add(t);
            }
            else
            {
                t.Foreground = SettingsUi.Res("TextFillColorTertiaryBrush");
                sp.Children.Add(t);
            }
        }
        var sv = new ScrollViewer { Content = sp, HorizontalScrollMode = ScrollMode.Auto, HorizontalScrollBarVisibility = ScrollBarVisibility.Hidden, VerticalScrollMode = ScrollMode.Disabled, VerticalScrollBarVisibility = ScrollBarVisibility.Disabled };
        return sv;
    }

    private async Task RetryAsync(JsonObject o)
    {
        try
        {
            var r = await Ctx.Api.SendJsonAsync(HttpMethod.Post, $"/api/v1/rules/queue/{RulePagesKit.Enc(RuleModel.Str(o, "id"))}/retry");
            if (r is JsonObject n) Changed(n);
            Ctx.Toast("Trying again shortly.");
        }
        catch (Exception e)
        {
            Ctx.Toast($"It wasn't retried. {SettingsText.ErrorText(e)}", error: true);
        }
    }

    private Task RestoreAsync(JsonObject o, string mailbox)
    {
        var kind = RuleModel.Str(o, "kind");
        var path = $"/api/v1/rules/queue/{RulePagesKit.Enc(RuleModel.Str(o, "id"))}/restore";
        async Task Run()
        {
            var r = await Ctx.Api.SendJsonAsync(HttpMethod.Post, path);
            if (r is JsonObject n) Changed(n);
        }
        return kind == "copy"
            ? RulePagesKit.ConfirmRunAsync(Ctx, "Cancel this copy?", "The message is not copied. It stays where it is.", "Cancel copy", false, "Cancelled.", Run)
            : RulePagesKit.ConfirmRunAsync(Ctx, "Restore to mailbox?",
                IsSendingKind(kind) ? $"The message goes back into {mailbox} and is not sent." : $"The message goes back into {mailbox}.",
                "Restore", false, $"Put back in {mailbox}.", Run);
    }

    /// <summary>"Change recipient" (web: RecipientsDialog).</summary>
    private async Task RecipientsAsync(JsonObject o)
    {
        var id = RuleModel.Str(o, "id");
        var box = new TextBox
        {
            Header = "Send to",
            Text = string.Join(", ", RuleModel.StrList(o["to"])),
            IsSpellCheckEnabled = false,
            InputScope = new Microsoft.UI.Xaml.Input.InputScope { Names = { new Microsoft.UI.Xaml.Input.InputScopeName(Microsoft.UI.Xaml.Input.InputScopeNameValue.EmailSmtpAddress) } },
        };
        AutomationProperties.SetAutomationId(box, "queue-recipients-to");
        var hint = SettingsUi.Hint("Separate several addresses with commas.");
        var err = SettingsUi.FieldError(null, "queue-recipients-error");
        void ShowError(string? text)
        {
            SettingsUi.SetError(err, text);
            hint.Visibility = text is null ? Visibility.Visible : Visibility.Collapsed;
        }
        box.TextChanged += (s, e) => ShowError(null);
        var body = SettingsUi.VStack(8, SettingsUi.Text("The message is sent to the new address. The rule itself stays as it is."), box, hint, err);
        var d = SettingsUi.Dialog("Change recipient", body, "Send to this address", width: 440);
        AutomationProperties.SetAutomationId(d, "queue-recipients-dialog");
        SettingsUi.OnPrimary(d, async () =>
        {
            var to = SettingsValidation.SplitAddresses(box.Text);
            if (SettingsValidation.RecipientsProblem(to) is { } problem)
            {
                ShowError(problem);
                return false;
            }
            try
            {
                var r = await Ctx.Api.SendJsonAsync(HttpMethod.Post, $"/api/v1/rules/queue/{RulePagesKit.Enc(id)}/recipients",
                    new JsonObject { ["to"] = new JsonArray(to.Select(x => (JsonNode?)x).ToArray()) });
                if (r is JsonObject n) Changed(n);
                Ctx.Toast("Recipient changed. It is sent again shortly.");
                return true;
            }
            catch (Exception e)
            {
                ShowError(SettingsText.ParseFieldError(e) is { } fe ? fe.Message : SettingsText.ErrorText(e));
                return false;
            }
        });
        d.Opened += (s, e) => box.Focus(FocusState.Programmatic);
        await Ctx.ShowDialogAsync(d);
    }
}
