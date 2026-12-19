using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Media.Imaging;
using Postern.App.Services;
using Postern.Core.Api;
using Postern.Core.Commands;
using Postern.Core.Localization;
using Postern.Core.Models;
using Postern.Core.Rendering;

namespace Postern.App.Views;

/// <summary>
/// Safety and trust in the reading pane (batch 2E): the sender's brand logo with its check mark,
/// the blocked-trackers line, Report phishing, and "Notify me about replies".
/// </summary>
public sealed partial class MailPage
{
    // ───────────────────────────────────────── brand logo (BIMI) ──

    /// <summary>Shows the sender's brand logo in place of the initials when the Hub sent one; falls back silently.</summary>
    private async void ShowBrand(Message m)
    {
        MsgBrand.Visibility = Visibility.Collapsed;
        MsgBrandVerified.Visibility = Visibility.Collapsed;
        MsgAvatar.Visibility = Visibility.Visible;
        MsgBrandImage.Source = null;
        if (m.Brand is not { Logo.Length: > 0 } brand || _s.Api is not { } api) return;
        var source = await BrandLogos.LoadAsync(api, brand.Logo);
        if (source is null || _shownMessage?.Id != m.Id) return;
        MsgBrandImage.Source = source;
        MsgBrand.Visibility = Visibility.Visible;
        MsgAvatar.Visibility = Visibility.Collapsed;
        var domain = m.From.Email.Contains('@') ? m.From.Email[(m.From.Email.LastIndexOf('@') + 1)..] : m.From.Email;
        AutomationProperties.SetName(MsgBrand, m.From.Display);
        if (brand.Verified)
        {
            var label = Loc.Format("MailRead_VerifiedSender", domain);
            MsgBrandVerified.Visibility = Visibility.Visible;
            AutomationProperties.SetName(MsgBrandVerified, label);
            ToolTipService.SetToolTip(MsgBrandVerified, label);
            ToolTipService.SetToolTip(MsgBrand, label);
        }
        else ToolTipService.SetToolTip(MsgBrand, null);
    }

    // ───────────────────────────────────────── blocked trackers ──

    private void ShowTrackers(MessageBody? body)
    {
        var line = body is null ? null : TrackerText.Line(body.TrackersBlocked, body.Trackers, body.LinksCleaned);
        TrackersText.Text = line ?? "";
        TrackersLine.Visibility = line is null ? Visibility.Collapsed : Visibility.Visible;
    }

    // ───────────────────────────────────────── report phishing ──

    private void OnReportPhishingFromBar(object sender, RoutedEventArgs e)
    {
        if (_detail?.Thread.Id is { } id) _ = ReportPhishing([id]);
    }

    /// <summary>
    /// Asks first, then moves the conversations to Spam and reports them (Microsoft mailboxes report
    /// to Microsoft; others forward to "Report phishing to" when set). Undo brings them back from Spam.
    /// </summary>
    public async Task ReportPhishing(IReadOnlyList<string> ids)
    {
        if (ids.Count == 0) return;
        var microsoft = ids.Select(Summary).Where(t => t is not null)
            .SelectMany(t => t!.MailboxIds).Select(_s.State.Mailbox).Any(mb => mb?.Provider == "microsoft");
        var reported = microsoft || _s.Setting("phishingReportAddress", "").Trim().Length > 0;
        var ok = await ConfirmAsync(Loc.Get("MailPhish_Title"), Loc.Get(reported ? "MailPhish_BodyReported" : "MailPhish_BodySpam"), Loc.Get("MailPhish_Button"));
        if (!ok) return;
        await RunAsync(Count(ids.Count, "MailAct_ReportedPhishing"), [MailCommand.ReportPhishing(ids)]);
    }

    // ───────────────────────────────────────── notify me about replies ──

    public Task NotifyReplies(IReadOnlyList<string> ids, bool on) => ids.Count == 0 ? Task.CompletedTask
        : RunAsync(Loc.Get(on ? "MailAct_NotifyRepliesOn" : "MailAct_NotifyRepliesOff"), [MailCommand.NotifyReplies(ids, on)]);

    /// <summary>The menu entry: offered unless every conversation is muted (muting wins).</summary>
    private MenuFlyoutItem? NotifyRepliesItem(IReadOnlyList<string> ids, List<ThreadSummary> all)
    {
        if (all.Count == 0 || all.All(t => t.Muted)) return null;
        var on = all.All(t => t.NotifyReplies == true);
        var targets = on ? ids : all.Where(t => !t.Muted).Select(t => t.Id).ToList();
        return Item(Loc.Get(on ? "MailMenu_StopNotifyReplies" : "MailMenu_NotifyReplies"), on ? Glyph.BellOff : Glyph.NotifyReplies, () => NotifyReplies(targets, !on), auto: "MenuNotifyReplies");
    }
}

/// <summary>
/// Brand logos (BIMI SVGs) fetched through the API client, so the Hub's access headers go along,
/// kept per URL for the session. A logo that fails to load or render is remembered as missing.
/// </summary>
internal static class BrandLogos
{
    private static readonly Dictionary<string, byte[]?> Cache = [];
    private static readonly Dictionary<string, Task<byte[]?>> Pending = [];

    public static async Task<SvgImageSource?> LoadAsync(PosternApiClient api, string url)
    {
        var bytes = await BytesAsync(api, url);
        if (bytes is null) return null;
        try
        {
            var source = new SvgImageSource { RasterizePixelWidth = 96, RasterizePixelHeight = 96 };
            using var ms = new MemoryStream(bytes);
            var status = await source.SetSourceAsync(ms.AsRandomAccessStream());
            if (status == SvgImageSourceLoadStatus.Success) return source;
            Log.Info("brand logo: " + status);
        }
        catch (Exception e)
        {
            Log.Info("brand logo: " + e.Message);
        }
        Cache[url] = null;
        return null;
    }

    private static Task<byte[]?> BytesAsync(PosternApiClient api, string url)
    {
        if (Cache.TryGetValue(url, out var b)) return Task.FromResult(b);
        if (Pending.TryGetValue(url, out var p)) return p;
        var t = FetchAsync(api, url);
        Pending[url] = t;
        return t;
    }

    private static async Task<byte[]?> FetchAsync(PosternApiClient api, string url)
    {
        byte[]? result = null;
        try
        {
            // A Hub-relative signed path; an absolute URL only when it points at the same server.
            var path = url;
            if (Uri.TryCreate(url, UriKind.Absolute, out var abs))
                path = abs.Host == api.BaseUrl.Host && abs.Port == api.BaseUrl.Port ? abs.PathAndQuery : "";
            if (path.StartsWith('/'))
            {
                using var ms = new MemoryStream();
                await api.DownloadAsync(path, ms);
                if (ms.Length is > 0 and < 512 * 1024) result = ms.ToArray();
            }
        }
        catch (Exception e)
        {
            Log.Info("brand logo: download: " + e.Message);
        }
        Cache[url] = result;
        Pending.Remove(url);
        return result;
    }
}
