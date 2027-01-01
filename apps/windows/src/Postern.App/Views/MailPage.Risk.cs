using System.Globalization;
using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Documents;
using Microsoft.UI.Xaml.Media;
using Postern.App.Services;
using Postern.Core.Api;
using Postern.Core.Commands;
using Postern.Core.Display;
using Postern.Core.Localization;
using Postern.Core.Models;
using Postern.Core.Settings;

namespace Postern.App.Views;

/// <summary>
/// Fake-mail warnings in the reading pane (capability "scamCheck") and "Check with AI"
/// ("aiScreening"): the banner with the address the message really came from, "This is safe",
/// and the sender line that emphasises the part of the address that says who owns it.
/// </summary>
public sealed partial class MailPage
{
    /// <summary>Risk as set here ahead of the engine: null after "This is safe", the old level after its Undo.</summary>
    private readonly Dictionary<string, string?> _riskNow = [];
    private readonly Dictionary<string, string> _riskBefore = [];
    /// <summary>The body on screen is probably fake: every web link asks first.</summary>
    private bool _confirmLinks;

    private bool HasScamCheck => _s.Has("scamCheck");
    private bool CanCheckWithAi => _s.Has("aiScreening") && _s.SettingBool("aiEnabled", false) && _aiConfigured == true;

    private string? RiskOf(Message m) => !HasScamCheck ? null : _riskNow.TryGetValue(m.Id, out var r) ? r : m.Risk;

    private bool IsDangerous(Message m) => RiskOf(m) == RiskLevel.Dangerous;

    private void InitRisk()
    {
        Reader.SizeChanged += (_, _) => FitLowPane();
    }

    /// <summary>Below this height (a pane under the list, a small window) the parts above the text give up height.</summary>
    private const double ReaderFoldHeight = 640;
    private bool _riskOpen;

    /// <summary>The text and the reply bar always keep their room: in a low pane the box leaves its reasons to "Why?",
    /// and attachments take one row that scrolls.</summary>
    private void FitLowPane()
    {
        var height = Reader.ActualHeight;
        if (height <= 0) return;
        var low = height < ReaderFoldHeight;
        var hasReasons = RiskReasons.Children.Count > 0;
        var folded = low && hasReasons && !_riskOpen;
        RiskReasons.Visibility = hasReasons && !folded ? Visibility.Visible : Visibility.Collapsed;
        RiskSentFrom.Visibility = folded ? Visibility.Collapsed : Visibility.Visible;
        RiskWhy.Visibility = folded ? Visibility.Visible : Visibility.Collapsed;
        RiskScroll.MaxHeight = Math.Clamp(height - 330, 140, 420);
        AttachmentThumbs.MaxHeight = low ? 104 : 200;
        Attachments.MaxHeight = low ? 62 : 124;
    }

    private void OnRiskWhy(object sender, RoutedEventArgs e)
    {
        _riskOpen = true;
        FitLowPane();
        RiskSafe.Focus(FocusState.Programmatic);
    }

    /// <summary>The engine agrees now: stop overriding.</summary>
    private void SettleRisk(ThreadDetail d)
    {
        foreach (var m in d.Messages)
            if (_riskNow.TryGetValue(m.Id, out var r) && r == m.Risk) _riskNow.Remove(m.Id);
    }

    // ───────────────────────────────────────── the sender line ──

    private static void AddAddress(InlineCollection to, string email, string? senderDomain)
    {
        var parts = SenderAddress.Split(email, senderDomain);
        if (parts.Domain.Length == 0)
        {
            to.Add(new Run { Text = email });
            return;
        }
        var muted = (Brush)Application.Current.Resources["TextFillColorSecondaryBrush"];
        // A zero-width space: a long address breaks in front of the domain, not inside it.
        to.Add(new Run { Text = parts.Before + "\u200B", Foreground = muted, FontWeight = Microsoft.UI.Text.FontWeights.Normal });
        to.Add(new Run { Text = parts.Domain, FontWeight = Microsoft.UI.Text.FontWeights.Bold });
        if (parts.After.Length > 0) to.Add(new Run { Text = parts.After, Foreground = muted, FontWeight = Microsoft.UI.Text.FontWeights.Normal });
    }

    private void ShowFrom(Message m)
    {
        var domain = HasScamCheck && !IsOwnAddress(m.From.Email) ? m.SenderDomain : null;
        MsgFrom.TextWrapping = domain is null ? TextWrapping.NoWrap : TextWrapping.Wrap;
        MsgFrom.MaxLines = domain is null ? 1 : 0; // 0: no limit, so the domain is never cut off
        if (domain is null)
        {
            MsgFrom.Text = string.IsNullOrEmpty(m.From.Name) ? m.From.Email : $"{m.From.Name} <{m.From.Email}>";
            return;
        }
        MsgFrom.Inlines.Clear();
        var named = !string.IsNullOrEmpty(m.From.Name);
        if (named)
        {
            MsgFrom.Inlines.Add(new Run { Text = m.From.Name });
            // A long line: the address goes on its own, so it isn't broken inside its domain.
            var wraps = m.From.Name!.Length + m.From.Email.Length > 56;
            if (wraps) MsgFrom.Inlines.Add(new LineBreak());
            MsgFrom.Inlines.Add(new Run { Text = wraps ? "<" : " <" });
        }
        AddAddress(MsgFrom.Inlines, m.From.Email, domain);
        if (named) MsgFrom.Inlines.Add(new Run { Text = ">" });
    }

    // ───────────────────────────────────────── banner ──

    private static string AiLine(AiCheck ai) => Loc.Format("MailRisk_Ai", Math.Round(ai.Score).ToString("0", CultureInfo.CurrentCulture), ai.Reason);

    /// <summary>The banner for a risky message, today's warning bar for warnings without a risk, and the quiet AI line.</summary>
    private void ShowSafety(Message m)
    {
        var risk = RiskOf(m);
        _confirmLinks = risk == RiskLevel.Dangerous;
        var ai = _s.Has("aiScreening") || HasScamCheck ? m.AiCheck : null;
        MsgAiQuiet.Visibility = ai is { IsLegit: true } ? Visibility.Visible : Visibility.Collapsed;
        MsgAiQuiet.Text = ai is { IsLegit: true } ? Loc.Format("MailRisk_AiQuiet", Math.Round(ai.Score).ToString("0", CultureInfo.CurrentCulture)) : "";

        PinTheme(WarningBar);
        var warnings = m.DangerWarnings.ToList();
        // Not after "This is safe": the person has answered the warnings.
        var safe = HasScamCheck && (m.MarkedSafe == true || _riskNow.TryGetValue(m.Id, out var now) && now is null);
        WarningBar.IsOpen = risk is null && warnings.Count > 0 && !safe;
        if (WarningBar.IsOpen)
        {
            WarningBar.Title = Loc.Get("MailRead_WarningTitle");
            WarningBar.Message = string.Join(" ", warnings.Select(w => w.Message));
        }
        // Report phishing from the warning itself (not in Spam, where it already is).
        WarningReport.Visibility = _query.View == "spam" ? Visibility.Collapsed : Visibility.Visible;

        RiskScroll.Visibility = risk is null ? Visibility.Collapsed : Visibility.Visible;
        if (risk is null) return;
        var dangerous = risk == RiskLevel.Dangerous;
        RiskDangerFill.Visibility = dangerous ? Visibility.Visible : Visibility.Collapsed;
        RiskCautionFill.Visibility = dangerous ? Visibility.Collapsed : Visibility.Visible;
        RiskBannerMark.Level = risk;
        RiskTitle.Text = Loc.Get(dangerous ? "MailRisk_TitleDangerous" : "MailRisk_TitleSuspicious");
        RiskSentFrom.Text = Loc.Get("MailRisk_SentFrom");
        RiskAddress.Inlines.Clear();
        AddAddress(RiskAddress.Inlines, m.From.Email, m.SenderDomain);
        RiskReasons.Children.Clear();
        var reasons = warnings.Select(w => w.Message).ToList();
        // "First time sender" only adds weight to other reasons.
        if (reasons.Count > 0) reasons.AddRange(m.Warnings.Where(w => w.Kind == SecurityWarning.FirstTimeSender).Select(w => w.Message));
        foreach (var r in reasons) RiskReasons.Children.Add(Reason("•", r));
        if (ai is { IsLegit: false }) RiskReasons.Children.Add(Reason("\uE945", AiLine(ai)));
        _riskOpen = false;
        FitLowPane();
        RiskSpam.Visibility = _query.View == "spam" ? Visibility.Collapsed : Visibility.Visible;
        RiskSpam.Style = (Style)Application.Current.Resources[dangerous ? "AccentButtonStyle" : "DefaultButtonStyle"];
        RiskScroll.ChangeView(null, 0, null, true);

        static Grid Reason(string mark, string text)
        {
            var g = new Grid { ColumnSpacing = 8 };
            g.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(12) });
            g.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
            FrameworkElement dot = mark == "•" ? new TextBlock { Text = mark, HorizontalAlignment = HorizontalAlignment.Center }
                : new FontIcon { Glyph = mark, FontSize = 12, VerticalAlignment = VerticalAlignment.Top, Margin = new Thickness(0, 4, 0, 0) };
            var t = new TextBlock { Text = text, TextWrapping = TextWrapping.Wrap };
            Grid.SetColumn(t, 1);
            g.Children.Add(dot);
            g.Children.Add(t);
            return g;
        }
    }

    private void OnRiskSpam(object sender, RoutedEventArgs e)
    {
        if (_detail?.Thread.Id is { } id) _ = Spam([id], true);
    }

    private async void OnRiskSafe(object sender, RoutedEventArgs e)
    {
        if (_detail?.Thread.Id is { } id) await RunAsync(Loc.Get("MailRisk_MarkedSafe"), [MailCommand.MarkSafe([id], true)]);
    }

    /// <summary>"This is safe" (and its Undo) on the open conversation, before the engine has answered.</summary>
    private void ApplyRiskLocally(IReadOnlyList<MailCommand> cmds)
    {
        foreach (var c in cmds)
        {
            if (c.Type != "thread.markSafe" || _detail is not { } d || !c.ThreadIds.Contains(d.Thread.Id)) continue;
            foreach (var m in d.Messages)
            {
                if (c.Value != false)
                {
                    if (RiskOf(m) is not { } was) continue;
                    _riskBefore[m.Id] = was;
                    _riskNow[m.Id] = null;
                }
                else if (_riskBefore.TryGetValue(m.Id, out var before)) _riskNow[m.Id] = before;
            }
            // Pictures and links follow the new state: the body is loaded again.
            if (_shownMessage is { } shown) _ = ShowMessageAsync(shown, null);
        }
    }

    // ───────────────────────────────────────── check with AI ──

    private async Task CheckWithAiAsync(Message m)
    {
        if (_s.Api is not { } api) return;
        ShowNote(Loc.Get("MailAi_Checking"), ms: 60000);
        Log.Info("ai: check " + m.Id);
        try
        {
            using var cts = new CancellationTokenSource(TimeSpan.FromMinutes(2));
            await api.SendJsonAsync(HttpMethod.Post, "/api/v1/ai/check", new JsonObject { ["messageId"] = m.Id }, cts.Token);
            UndoBar.IsOpen = false;
            _riskNow.Remove(m.Id);
            if (_shownThreadId == m.ThreadId)
            {
                await LoadThreadAsync(m.ThreadId, keepMessage: true);
                // One message alone isn't selected again by the reload: show it with its new verdict.
                if (_detail?.Messages.FirstOrDefault(x => x.Id == _shownMessage?.Id) is { } fresh) await ShowMessageAsync(fresh, null);
            }
        }
        catch (Exception e) when (e is PosternApiException or OperationCanceledException)
        {
            ShowNote(Loc.Format("MailAi_CheckFailed", SettingsText.ErrorText(e)), error: true);
        }
    }
}
