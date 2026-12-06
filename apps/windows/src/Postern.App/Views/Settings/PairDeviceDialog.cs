using System.Text.Json.Nodes;
using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Postern.Core.Settings;

namespace Postern.App.Views.Settings;

/// <summary>
/// "Connect a device" (web: PairDeviceDialog): a one-time code and QR code for signing in on a phone
/// or another computer, with a countdown, "Copy link" and "New code". The approval prompt then
/// arrives on this device (<see cref="PairingApprovalDialog"/>), which closes this dialog first.
/// </summary>
public static class PairDeviceDialog
{
    /// <summary>Where people get the apps (web: lib/appLinks.ts).</summary>
    private const string DownloadsPage = "https://github.com/TheOriUHD/postern/releases/latest";
    private static readonly (string Id, string Label)[] AppLinks = [("ios", "iPhone"), ("android", "Android"), ("mac", "Mac"), ("windows", "Windows"), ("linux", "Linux")];

    private static ContentDialog? _open;
    private static Task _closed = Task.CompletedTask;

    /// <summary>Closes the dialog if it is open and waits until it is gone (so another dialog can take its place).</summary>
    public static async Task CloseAsync()
    {
        _open?.Hide();
        await _closed;
    }

    public static async Task ShowAsync(SettingsContext ctx)
    {
        if (_open is not null) return;

        var qrHost = new Border { Width = 200, Height = 200, CornerRadius = new CornerRadius(8) };
        AutomationProperties.SetAutomationId(qrHost, "pair-qr");
        var codeText = new TextBlock
        {
            Text = "····-····",
            FontFamily = new Microsoft.UI.Xaml.Media.FontFamily("Cascadia Mono, Consolas"),
            FontSize = 26,
            FontWeight = FontWeights.SemiBold,
            IsTextSelectionEnabled = true,
        };
        SettingsUi.WithId(codeText, "pair-code", "Code");
        var hint = SettingsUi.Caption("Getting a code…");
        AutomationProperties.SetAutomationId(hint, "pair-countdown");
        JsonNode? code = null;
        var copy = SettingsUi.Button("Copy link", () =>
        {
            if (AccountKit.Str(code, "url") is { } url) ctx.Copy(url, "Link copied");
        }, glyph: Glyphs.Copy, id: "pair-copy-link");
        Action newCode = () => { };
        var fresh = SettingsUi.Button("New code", () => newCode(), glyph: Glyphs.Refresh, id: "pair-new-code");
        var side = SettingsUi.VStack(8, SettingsUi.Caption("Code"), codeText, hint, copy, fresh);
        side.VerticalAlignment = VerticalAlignment.Center;
        side.MinWidth = 190;
        var box = new Grid { ColumnSpacing = 24 };
        box.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        box.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        box.Children.Add(qrHost);
        Grid.SetColumn(side, 1);
        box.Children.Add(side);

        var retry = new Button { Content = "Try again" };
        AutomationProperties.SetAutomationId(retry, "pair-retry");
        var error = SettingsUi.Info("Couldn't create a code.", "", InfoBarSeverity.Error, id: "pair-error", action: retry);
        error.IsOpen = false;
        error.Visibility = Visibility.Collapsed;

        var content = SettingsUi.VStack(16,
            SettingsUi.Text("Scan this with the Postern app on your phone, or open the link on another computer. Then approve the sign-in here."),
            error,
            box,
            GetTheApp(ctx));

        var d = SettingsUi.Dialog("Connect a device", content, "Done", close: "", width: 520);
        SettingsUi.WithId(d, "pair-dialog");

        var timer = new DispatcherTimer { Interval = TimeSpan.FromSeconds(1) };
        var attempt = 0;
        DateTimeOffset? expires = null;

        void Placeholder(UIElement child)
        {
            qrHost.Background = SettingsUi.Res("CardBackgroundFillColorSecondaryBrush");
            qrHost.BorderBrush = SettingsUi.Res("CardStrokeColorDefaultBrush");
            qrHost.BorderThickness = new Thickness(1);
            qrHost.Child = child;
        }

        void Tick()
        {
            if (code is null || expires is null)
            {
                hint.Text = "Getting a code…";
                copy.Visibility = Visibility.Collapsed;
                fresh.Style = SettingsUi.StyleRes("DefaultButtonStyle");
                return;
            }
            var left = (int)Math.Max(0, Math.Round((expires.Value - DateTimeOffset.UtcNow).TotalSeconds));
            if (left > 0)
            {
                hint.Text = $"Works for another {left / 60}:{left % 60:00}";
                copy.Visibility = Visibility.Visible;
                return;
            }
            // Expired: the QR code goes, and "New code" becomes the thing to press.
            timer.Stop();
            var t = SettingsUi.Text("This code has expired");
            t.HorizontalAlignment = HorizontalAlignment.Center;
            t.VerticalAlignment = VerticalAlignment.Center;
            t.TextAlignment = TextAlignment.Center;
            t.Foreground = SettingsUi.Res("TextFillColorSecondaryBrush");
            Placeholder(t);
            hint.Text = "Get a new code to continue.";
            copy.Visibility = Visibility.Collapsed;
            fresh.Style = SettingsUi.StyleRes("AccentButtonStyle");
        }

        async Task Load()
        {
            var mine = ++attempt;
            code = null;
            expires = null;
            timer.Stop();
            error.IsOpen = false;
            error.Visibility = Visibility.Collapsed;
            box.Visibility = Visibility.Visible;
            codeText.Text = "····-····";
            var ring = new ProgressRing { IsActive = true, Width = 32, Height = 32, HorizontalAlignment = HorizontalAlignment.Center, VerticalAlignment = VerticalAlignment.Center };
            Placeholder(ring);
            Tick();
            try
            {
                var c = await ctx.Api.SendJsonAsync(HttpMethod.Post, "/api/v1/pairing");
                if (mine != attempt) return;
                code = c;
                expires = SettingsText.Date(c?["expiresAt"]);
                codeText.Text = AccountKit.Str(c, "code") ?? "";
                var qr = AccountKit.Str(c, "qr") ?? AccountKit.Str(c, "url") ?? "";
                try
                {
                    qrHost.Background = null;
                    qrHost.BorderThickness = new Thickness(0);
                    qrHost.Child = SettingsUi.Qr(qr, 200);
                }
                catch
                {
                    Placeholder(SettingsUi.Caption("The QR code couldn't be drawn. Use the code or the link instead."));
                }
                Tick();
                if (_open is not null) timer.Start();
            }
            catch (Exception e)
            {
                if (mine != attempt) return;
                error.Message = SettingsText.ErrorText(e);
                error.IsOpen = true;
                error.Visibility = Visibility.Visible;
                box.Visibility = Visibility.Collapsed;
            }
        }

        timer.Tick += (s, e) => Tick();
        newCode = () => _ = Load();
        retry.Click += (s, e) => _ = Load();

        var closed = new TaskCompletionSource();
        _open = d;
        _closed = closed.Task;
        d.Closed += (s, e) => timer.Stop();
        try
        {
            _ = Load();
            await ctx.ShowDialogAsync(d);
        }
        finally
        {
            timer.Stop();
            attempt++; // a late answer changes nothing
            _open = null;
            closed.TrySetResult();
        }
    }

    /// <summary>"No app yet?" and where to get it: a QR code is no use without the app to scan it with.</summary>
    private static UIElement GetTheApp(SettingsContext ctx)
    {
        var icon = SettingsUi.Icon(Glyphs.Download, 14);
        icon.Foreground = SettingsUi.Res("TextFillColorSecondaryBrush");
        var sp = SettingsUi.HStack(12, icon, SettingsUi.Caption("No app yet?"));
        foreach (var (id, label) in AppLinks)
        {
            var link = SettingsUi.Link(label, () => ctx.OpenUrl(DownloadsPage), $"pair-get-app-{id}");
            link.FontSize = 12;
            sp.Children.Add(link);
        }
        AutomationProperties.SetAutomationId(sp, "pair-get-app");
        return sp;
    }
}
