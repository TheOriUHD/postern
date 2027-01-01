using System.Text.Json.Nodes;
using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Postern.Core.Localization;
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
        "waiting" => Loc.Get("RuleQueue_StWaiting"),
        "sending" => Loc.Get("RuleQueue_StSending"),
        "paused" => Loc.Get("RuleQueue_StPaused"),
        "needs_attention" => Loc.Get("RuleQueue_NeedsYou"),
        "sent" => Loc.Get("RuleQueue_StSent"),
        "restored" => Loc.Get("RuleQueue_StRestored"),
        _ => s,
    };

    private static string StageLabel(string s) => s switch
    {
        "pending" => Loc.Get("RuleQueue_SgPending"),
        "custody_saved" => Loc.Get("RuleQueue_SgCustody"),
        "source_removed" => Loc.Get("RuleQueue_SgRemoved"),
        "queued" => Loc.Get("RuleQueue_SgQueued"),
        "sent" => Loc.Get("RuleQueue_StSent"),
        "done" => Loc.Get("RuleQueue_SgDone"),
        _ => s,
    };

    private static string? ErrorLabel(string c) => c switch
    {
        "temporary" => Loc.Get("RuleQueue_ErTemporary"),
        "auth" => Loc.Get("RuleQueue_ErAuth"),
        "rejected" => Loc.Get("RuleQueue_ErRejected"),
        "limit" => Loc.Get("RuleQueue_ErLimit"),
        "breaker" => Loc.Get("RuleQueue_ErBreaker"),
        "unconfirmed" => Loc.Get("RuleQueue_ErUnconfirmed"),
        _ => null,
    };

    private static string KindWord(string k) => k switch
    {
        "redirect" => Loc.Get("RuleQueue_KRedirect"),
        "forward" => Loc.Get("RuleQueue_KForward"),
        "reply" => Loc.Get("RuleQueue_KReply"),
        "capture" => Loc.Get("RuleQueue_KCapture"),
        "delete" => Loc.Get("RuleQueue_KDelete"),
        "copy" => Loc.Get("RuleQueue_KCopy"),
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
        var p = NewPage(Loc.Get("RuleQueue_Title"), Loc.Get("RuleQueue_Subtitle"));
        var section = SettingsUi.Section(p.Body, null, id: "queue-list");
        _filter = _attention > 0 ? "attention" : "all";
        _tools = RulePagesKit.Segmented(
            [("attention", AttentionLabel()), ("open", Loc.Get("RuleQueue_NotSent")), ("all", Loc.Get("RuleQueue_All"))],
            _filter, v =>
            {
                _filter = v;
                _gen++;
                _load!.Reload();
            }, Loc.Get("RuleKit_Show"), "queue-filter", out var items);
        _attentionItem = items["attention"];
        _tools.Margin = new Thickness(-8, 0, 0, 8);
        section.Children.Add(_tools);
        _load = new Loader<PagedList>(ctx, Loc.Get("RuleQueue_LoadWhat"), () => FetchAsync(null), Render, notAvailable: Loc.Get("RuleQueue_LoadWhat"));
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

    private static string AttentionLabel() => _attention > 0 ? Loc.Format("RuleQueue_NeedsYouCount", SettingsText.Count(_attention)) : Loc.Get("RuleQueue_NeedsYou");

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
                "attention" => Loc.Get("RuleQueue_EmptyAttention"),
                "open" => Loc.Get("RuleQueue_EmptyOpen"),
                _ => Loc.Get("RuleQueue_EmptyAll"),
            }, Glyphs.Send);
        var list = new StackPanel { Spacing = 4 };
        AutomationProperties.SetName(list, Loc.Get("RuleQueue_Title"));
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
        lines.Children.Add(SettingsUi.Caption(to.Count > 0 ? Loc.Format("RuleQueue_KindTo", KindWord(kind), string.Join(", ", to)) : KindWord(kind)));
        lines.Children.Add(SettingsUi.Caption(mailbox + (rule.Length > 0 ? $" · {rule}" : "")));
        lines.Children.Add(StagesView(stage));

        var errorClass = RuleModel.Str(o, "errorClass");
        var error = RuleModel.Str(o, "error");
        if ((errorClass.Length > 0 || error.Length > 0) && open)
        {
            var label = ErrorLabel(errorClass);
            var parts = new List<string>();
            if (label is not null) parts.Add(label);
            // For an unconfirmed send the Hub's sentence says the same as ours.
            if (error.Length > 0 && errorClass != "unconfirmed" && error != (label ?? "")) parts.Add(error);
            lines.Children.Add(RulePagesKit.Detail(string.Join(" ", parts), status == "needs_attention"));
        }
        if (errorClass == "auth" && open)
            lines.Children.Add(SettingsUi.Link(Loc.Format("RuleQueue_SignIn", mailbox), () => Ctx.Navigate("mailboxes"), $"queue-signin-{id}"));
        if (o["bounce"] is JsonObject bounce)
            lines.Children.Add(RulePagesKit.Detail(Loc.Format("RuleQueue_Bounced", SettingsText.InSentence(RulePagesKit.ListDate(bounce["at"])), RuleModel.Str(bounce, "reason")), true));

        var attempts = (long)(RuleModel.Num(o["attempts"]) ?? 0);
        var tries = Loc.Plural("RuleQueue_Tries", attempts);
        if (SettingsText.Date(o["nextAttemptAt"]) is { } next && open && status != "needs_attention")
            tries += " · " + Loc.Format("RuleQueue_NextTry", SettingsText.InSentence(SettingsText.FutureDate(next)));
        // "0 attempts" under a sent message says nothing.
        if (attempts > 0 || tries.Contains(" · ", StringComparison.Ordinal)) lines.Children.Add(SettingsUi.Caption(tries));

        var actions = SettingsUi.HStack(8);
        actions.Margin = new Thickness(0, 6, 0, 0);
        if (open)
        {
            var retry = SettingsUi.AsyncButton(Loc.Get("RuleQueue_Retry"), () => RetryAsync(o), glyph: Glyphs.Refresh, id: $"queue-retry-{id}");
            if (sending) retry.IsEnabled = false;
            actions.Children.Add(retry);
            if (kind is "redirect" or "forward")
            {
                var rec = SettingsUi.Button(Loc.Get("RuleQueue_ChangeRecipient"), () => _ = RecipientsAsync(o), id: $"queue-recipients-{id}");
                if (sending) rec.IsEnabled = false;
                actions.Children.Add(rec);
            }
            var restore = SettingsUi.Button(kind == "copy" ? Loc.Get("RuleQueue_CancelCopy") : Loc.Get("RuleQueue_Restore"), () => _ = RestoreAsync(o, mailbox), id: $"queue-restore-{id}");
            if (sending) restore.IsEnabled = false;
            actions.Children.Add(restore);
        }
        actions.Children.Add(SettingsUi.AsyncButton(Loc.Get("RuleQueue_Download"),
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
        AutomationProperties.SetName(sp, Loc.Format("RuleQueue_Progress", StageLabel(stage)));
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
                AutomationProperties.SetName(t, Loc.Format("RuleQueue_CurrentStep", t.Text));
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
            Ctx.Toast(Loc.Get("RuleQueue_RetryToast"));
        }
        catch (Exception e)
        {
            Ctx.Toast(Loc.Format("RuleQueue_RetryFailed", SettingsText.ErrorText(e)), error: true);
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
            ? RulePagesKit.ConfirmRunAsync(Ctx, Loc.Get("RuleQueue_CancelCopyTitle"), Loc.Get("RuleQueue_CancelCopyBody"), Loc.Get("RuleQueue_CancelCopy"), false, Loc.Get("RuleQueue_Cancelled"), Run)
            : RulePagesKit.ConfirmRunAsync(Ctx, Loc.Get("RuleQueue_RestoreTitle"),
                IsSendingKind(kind) ? Loc.Format("RuleQueue_RestoreBodySend", mailbox) : Loc.Format("RuleQueue_RestoreBody", mailbox),
                Loc.Get("RuleQueue_RestoreButton"), false, Loc.Format("RuleQueue_PutBack", mailbox), Run);
    }

    /// <summary>"Change recipient" (web: RecipientsDialog).</summary>
    private async Task RecipientsAsync(JsonObject o)
    {
        var id = RuleModel.Str(o, "id");
        var box = new TextBox
        {
            Header = Loc.Get("RuleQueue_SendTo"),
            Text = string.Join(", ", RuleModel.StrList(o["to"])),
            IsSpellCheckEnabled = false,
            InputScope = new Microsoft.UI.Xaml.Input.InputScope { Names = { new Microsoft.UI.Xaml.Input.InputScopeName(Microsoft.UI.Xaml.Input.InputScopeNameValue.EmailSmtpAddress) } },
        };
        AutomationProperties.SetAutomationId(box, "queue-recipients-to");
        var hint = SettingsUi.Hint(Loc.Get("RuleQueue_SeparateHint"));
        var err = SettingsUi.FieldError(null, "queue-recipients-error");
        void ShowError(string? text)
        {
            SettingsUi.SetError(err, text);
            hint.Visibility = text is null ? Visibility.Visible : Visibility.Collapsed;
        }
        box.TextChanged += (s, e) => ShowError(null);
        var body = SettingsUi.VStack(8, SettingsUi.Text(Loc.Get("RuleQueue_RecipientBody")), box, hint, err);
        var d = SettingsUi.Dialog(Loc.Get("RuleQueue_ChangeRecipient"), body, Loc.Get("RuleQueue_SendToThis"), width: 440);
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
                Ctx.Toast(Loc.Get("RuleQueue_RecipientChanged"));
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
