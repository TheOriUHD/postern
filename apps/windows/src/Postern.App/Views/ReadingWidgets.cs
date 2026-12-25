using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Documents;
using Microsoft.UI.Xaml.Media;
using Postern.App.Services;
using Postern.Core.Api;
using Postern.Core.Localization;
using Postern.Core.Models;
using Postern.Core.Rendering;
using Windows.ApplicationModel.DataTransfer;
using Windows.Storage;

namespace Postern.App.Views;

/// <summary>
/// Reading-pane pieces the mail window and the message windows share (batch 2D): the signature
/// badge, the "where it came from" details (mailed-by, signed-by, SPF/DKIM/DMARC, TLS), the link
/// hover bubble and the check before a link whose text shows another domain, and messages as
/// .eml files for saving and dragging.
/// </summary>
internal static class ReadingWidgets
{
    private static FontIcon Icon(string glyph, double size = 13, Brush? brush = null)
    {
        var i = new FontIcon { Glyph = glyph, FontSize = size };
        if (brush is not null) i.Foreground = brush;
        return i;
    }

    // ───────────────────────────────────────────── signature ──

    /// <summary>The badge's look: valid green, invalid red, untrusted orange, key unknown grey.</summary>
    public static (string Text, string Glyph, string Color) SignatureLook(MessageSignature s) => s.Status switch
    {
        "valid" => (Loc.Get("MailSig_Valid"), "\uE73E", "#107c41"),
        "invalid" => (Loc.Get("MailSig_Invalid"), "\uE711", "#c42b1c"),
        "untrusted" => (Loc.Get("MailSig_Untrusted"), "\uE7BA", "#b35900"),
        _ => (Loc.Get("MailSig_UnknownKey"), "\uE72E", "#6b6b6b"),
    };

    /// <summary>A compact badge next to the date; clicking it shows kind, signer, key and detail.</summary>
    public static Button SignatureBadge(MessageSignature sig)
    {
        var (text, glyph, color) = SignatureLook(sig);
        var brush = Ui.Brush(color);
        var b = new Button
        {
            Padding = new Thickness(6, 1, 8, 2),
            MinHeight = 0,
            Background = Ui.Brush(color, 0.12),
            BorderThickness = new Thickness(1),
            BorderBrush = Ui.Brush(color, 0.45),
            CornerRadius = new CornerRadius(10),
            VerticalAlignment = VerticalAlignment.Center,
            Content = new StackPanel
            {
                Orientation = Orientation.Horizontal,
                Spacing = 4,
                Children = { Icon(glyph, 10, brush), new TextBlock { Text = text, FontSize = 12, Foreground = brush, VerticalAlignment = VerticalAlignment.Center } },
            },
        };
        AutomationProperties.SetAutomationId(b, "SignatureBadge");
        AutomationProperties.SetName(b, text);
        ToolTipService.SetToolTip(b, Loc.Get("MailSig_DetailsTip"));
        var grid = DetailGrid();
        AddRow(grid, Loc.Get("MailSig_Kind"), sig.Kind == "smime" ? "S/MIME" : "PGP");
        AddRow(grid, Loc.Get("MailSig_Status"), text);
        if (!string.IsNullOrEmpty(sig.Signer)) AddRow(grid, Loc.Get("MailSig_Signer"), sig.Signer!);
        else if (!string.IsNullOrEmpty(sig.Email)) AddRow(grid, Loc.Get("MailSig_Signer"), sig.Email!);
        if (!string.IsNullOrEmpty(sig.KeyId)) AddRow(grid, sig.Kind == "smime" ? Loc.Get("MailSig_Certificate") : Loc.Get("MailSig_Key"), Group(sig.KeyId!), mono: true);
        if (!string.IsNullOrEmpty(sig.Detail)) AddRow(grid, Loc.Get("MailSig_Detail"), sig.Detail!);
        var panel = new StackPanel { Spacing = 8, MaxWidth = 420, Children = { new TextBlock { Text = Loc.Get("MailSig_Title"), Style = (Style)Application.Current.Resources["BodyStrongTextBlockStyle"] }, grid, Caption(Loc.Get(SignatureExplain(sig.Status))) } };
        AutomationProperties.SetAutomationId(panel, "SignatureDetails");
        b.Flyout = new Flyout { Content = panel };
        return b;
    }

    private static string SignatureExplain(string status) => status switch
    {
        "valid" => "MailSig_ExplainValid",
        "invalid" => "MailSig_ExplainInvalid",
        "untrusted" => "MailSig_ExplainUntrusted",
        _ => "MailSig_ExplainUnknownKey",
    };

    /// <summary>"AB12CD34EF…" in groups of four, easier to compare.</summary>
    private static string Group(string hex)
    {
        var s = hex.Replace(" ", "").Replace(":", "");
        if (s.Length < 12 || !s.All(Uri.IsHexDigit)) return hex;
        return string.Join(' ', Enumerable.Range(0, (s.Length + 3) / 4).Select(i => s.Substring(i * 4, Math.Min(4, s.Length - i * 4))));
    }

    // ───────────────────────────────────────────── message details ──

    private static Grid DetailGrid()
    {
        var g = new Grid { ColumnSpacing = 12, RowSpacing = 6 };
        g.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        g.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        return g;
    }

    private static TextBlock Caption(string text) => new()
    {
        Text = text,
        TextWrapping = TextWrapping.Wrap,
        Style = (Style)Application.Current.Resources["CaptionTextBlockStyle"],
        Foreground = (Brush)Application.Current.Resources["TextFillColorSecondaryBrush"],
    };

    private static void AddRow(Grid g, string label, object value, bool mono = false)
    {
        var row = g.RowDefinitions.Count;
        g.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
        var l = new TextBlock { Text = label, Foreground = (Brush)Application.Current.Resources["TextFillColorSecondaryBrush"], HorizontalAlignment = HorizontalAlignment.Right };
        Grid.SetRow(l, row);
        g.Children.Add(l);
        var v = value as FrameworkElement ?? new TextBlock { Text = value.ToString(), TextWrapping = TextWrapping.Wrap, IsTextSelectionEnabled = true };
        if (mono && v is TextBlock t) t.FontFamily = new FontFamily("Cascadia Mono, Consolas");
        Grid.SetRow(v, row);
        Grid.SetColumn(v, 1);
        g.Children.Add(v);
    }

    private static FrameworkElement Check(string name, string? result)
    {
        var r = string.IsNullOrEmpty(result) ? "none" : result!.ToLowerInvariant();
        var pass = r == "pass";
        var fail = r is "fail" or "softfail" or "permerror" or "temperror";
        var color = pass ? "#107c41" : fail ? "#c42b1c" : "#6b6b6b";
        var sp = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 4 };
        sp.Children.Add(Icon(pass ? "\uE73E" : fail ? "\uE711" : "\uE9CE", 11, Ui.Brush(color)));
        sp.Children.Add(new TextBlock { Text = name, FontWeight = FontWeights.SemiBold });
        sp.Children.Add(new TextBlock { Text = r, Foreground = Ui.Brush(color) });
        AutomationProperties.SetName(sp, $"{name} {r}");
        return sp;
    }

    /// <summary>
    /// "This message": where it came from by the receiving server's own checks (Mac person card,
    /// Gmail "Show details"), loaded from GET /messages/{id}/headers, with all headers to copy.
    /// </summary>
    public static async Task<FrameworkElement> DetailsAsync(PosternApiClient api, Message m)
    {
        var panel = new StackPanel { Spacing = 10, MinWidth = 320, MaxWidth = 520 };
        AutomationProperties.SetAutomationId(panel, "MessageDetails");
        var title = new TextBlock { Text = Loc.Get("MailDetails_Title"), Style = (Style)Application.Current.Resources["BodyStrongTextBlockStyle"] };
        AutomationProperties.SetAutomationId(title, "MessageDetailsTitle");
        panel.Children.Add(title);
        MessageHeaders h;
        try
        {
            h = await api.GetMessageHeadersAsync(m.Id);
        }
        catch (PosternApiException e)
        {
            Log.Info("details: " + e.Message);
            panel.Children.Add(Caption(Loc.Get("MailDetails_Unavailable")));
            return panel;
        }
        var o = h.Origin;
        var g = DetailGrid();
        AddRow(g, Loc.Get("MailDetails_From"), string.IsNullOrEmpty(m.From.Name) ? m.From.Email : $"{m.From.Name} <{m.From.Email}>");
        if (!string.IsNullOrEmpty(o.MailedBy)) AddRow(g, Loc.Get("MailDetails_MailedBy"), o.MailedBy!);
        if (!string.IsNullOrEmpty(o.SignedBy)) AddRow(g, Loc.Get("MailDetails_SignedBy"), o.SignedBy!);
        if (o.Encrypted is { } enc)
        {
            var sp = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 6 };
            sp.Children.Add(Icon(enc ? "\uE72E" : "\uE785", 12, enc ? null : Ui.Brush("#b35900")));
            sp.Children.Add(new TextBlock { Text = Loc.Get(enc ? "MailDetails_Tls" : "MailDetails_NoTls"), Foreground = enc ? null : Ui.Brush("#b35900") });
            AddRow(g, Loc.Get("MailDetails_Security"), sp);
        }
        if (o.Spf is not null || o.Dkim is not null || o.Dmarc is not null)
        {
            var checks = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 12 };
            checks.Children.Add(Check("SPF", o.Spf));
            checks.Children.Add(Check("DKIM", o.Dkim));
            checks.Children.Add(Check("DMARC", o.Dmarc));
            AutomationProperties.SetAutomationId(checks, "MessageDetailsChecks");
            AddRow(g, Loc.Get("MailDetails_Checks"), checks);
        }
        if (m.ReplyTo.FirstOrDefault() is { } reply && !string.Equals(reply.Email, m.From.Email, StringComparison.OrdinalIgnoreCase))
            AddRow(g, Loc.Get("MailDetails_ReplyTo"), reply.Email);
        if (!string.IsNullOrEmpty(o.ListId)) AddRow(g, Loc.Get("MailDetails_List"), o.ListId!);
        if (!string.IsNullOrEmpty(o.Mailer)) AddRow(g, Loc.Get("MailDetails_Mailer"), o.Mailer!);
        AddRow(g, Loc.Get("MailDetails_Date"), m.Date.ToLocalTime().ToString("F", System.Globalization.CultureInfo.CurrentCulture));
        panel.Children.Add(g);
        if (o.Spf is not null || o.Dkim is not null || o.Dmarc is not null) panel.Children.Add(Caption(Loc.Get("MailDetails_ChecksExplain")));
        if (h.Headers.Count > 0)
        {
            var all = string.Join("\n", h.Headers.Select(x => $"{x.Name}: {x.Value}"));
            var box = new TextBox
            {
                Text = all,
                IsReadOnly = true,
                AcceptsReturn = true,
                TextWrapping = TextWrapping.NoWrap,
                FontFamily = new FontFamily("Cascadia Mono, Consolas"),
                FontSize = 11,
                Height = 180,
            };
            ScrollViewer.SetHorizontalScrollBarVisibility(box, ScrollBarVisibility.Auto);
            AutomationProperties.SetAutomationId(box, "MessageDetailsHeaders");
            var copy = new HyperlinkButton { Content = Loc.Get("MailDetails_CopyHeaders"), Padding = new Thickness(0), HorizontalAlignment = HorizontalAlignment.Right };
            copy.Click += (_, _) =>
            {
                var p = new DataPackage();
                p.SetText(all);
                Clipboard.SetContent(p);
            };
            var expander = new Expander
            {
                Header = Loc.Get("MailDetails_AllHeaders"),
                HorizontalAlignment = HorizontalAlignment.Stretch,
                HorizontalContentAlignment = HorizontalAlignment.Stretch,
                Content = new StackPanel { Spacing = 6, Children = { box, copy } },
            };
            AutomationProperties.SetAutomationId(expander, "MessageDetailsAll");
            panel.Children.Add(expander);
        }
        return panel;
    }

    // ───────────────────────────────────────────── links ──

    /// <summary>The bubble at the bottom of a message that shows where the link under the pointer goes.</summary>
    public static (Border Bubble, TextBlock Text) HoverBubble()
    {
        var text = new TextBlock { FontSize = 12, TextTrimming = TextTrimming.CharacterEllipsis, TextWrapping = TextWrapping.NoWrap, MaxWidth = 640 };
        var bubble = new Border
        {
            Child = text,
            Padding = new Thickness(8, 3, 8, 4),
            CornerRadius = new CornerRadius(4),
            BorderThickness = new Thickness(1),
            Background = (Brush)Application.Current.Resources["SolidBackgroundFillColorBaseBrush"],
            BorderBrush = (Brush)Application.Current.Resources["SurfaceStrokeColorDefaultBrush"],
            HorizontalAlignment = HorizontalAlignment.Left,
            VerticalAlignment = VerticalAlignment.Bottom,
            Margin = new Thickness(4),
            IsHitTestVisible = false,
            Visibility = Visibility.Collapsed,
        };
        AutomationProperties.SetAutomationId(text, "LinkHover");
        return (bubble, text);
    }

    /// <summary>Shows <paramref name="url"/> in the bubble (empty hides it), the registrable domain bold.</summary>
    public static void ShowHover(Border bubble, TextBlock text, string url, IReadOnlyDictionary<string, LinkInfo> links)
    {
        if (string.IsNullOrWhiteSpace(url))
        {
            bubble.Visibility = Visibility.Collapsed;
            return;
        }
        var info = LinkSafety.Find(links, url);
        var parts = LinkSafety.HoverParts(url, info?.Host);
        text.Inlines.Clear();
        var dim = (Brush)Application.Current.Resources["TextFillColorSecondaryBrush"];
        foreach (var p in parts)
        {
            var r = new Run { Text = p.Text };
            if (p.Strong) r.FontWeight = FontWeights.Bold;
            if (p.Dim) r.Foreground = dim;
            text.Inlines.Add(r);
        }
        if (info?.Mismatch is { } shown)
        {
            text.Inlines.Add(new Run { Text = "  ·  " + Loc.Format("MailLink_HoverMismatch", shown), Foreground = Ui.Brush("#c42b1c") });
        }
        AutomationProperties.SetName(text, string.Concat(parts.Select(p => p.Text)));
        bubble.Visibility = Visibility.Visible;
    }

    /// <summary>
    /// Opens a link clicked in a message. When the Hub marked it (the text shows another domain
    /// than the address), asks first: "The link text shows paypal.com but it opens evil.example."
    /// </summary>
    public static async Task OpenLinkAsync(AppSession s, string uri, IReadOnlyDictionary<string, LinkInfo> links, XamlRoot? root, ElementTheme theme, bool confirm = false)
    {
        var found = LinkSafety.Find(links, uri);
        var shown = found?.Mismatch;
        // In a message that is probably fake every web link is asked about, naming the real host.
        var host = found?.Host ?? (confirm ? LinkSafety.HostOf(uri) : null);
        if ((shown is not null || confirm) && host is not null)
        {
            // Never a silent open: without a window to ask in, nothing happens.
            if (root is null) return;
            var d = new ContentDialog
            {
                XamlRoot = root,
                RequestedTheme = theme,
                Title = Loc.Get("MailLink_CheckTitle"),
                Content = new TextBlock { Text = shown is not null ? Loc.Format("MailLink_CheckBody", shown, host) : Loc.Format("MailRisk_LinkBody", host), TextWrapping = TextWrapping.Wrap },
                PrimaryButtonText = Loc.Format("MailLink_Open", host),
                CloseButtonText = Loc.Get("MailLink_Cancel"),
                DefaultButton = ContentDialogButton.Close,
            };
            AutomationProperties.SetAutomationId(d, "LinkCheckDialog");
            Log.Info("link: mismatch confirmation");
            try
            {
                if (await d.ShowAsync() != ContentDialogResult.Primary) return;
            }
            catch (Exception e) when (e is InvalidOperationException or System.Runtime.InteropServices.COMException)
            {
                // Another dialog is open: don't open the link unasked.
                Log.Info("link: dialog: " + e.Message);
                return;
            }
        }
        MailLinks.Open(s, uri);
    }

    // ───────────────────────────────────────────── .eml files ──

    public static string SafeName(string s, string fallback = "message")
    {
        var name = string.Concat((string.IsNullOrWhiteSpace(s) ? fallback : s).Select(c => Path.GetInvalidFileNameChars().Contains(c) ? '_' : c)).Trim().TrimEnd('.');
        if (name.Length == 0) name = fallback;
        return name.Length > 80 ? name[..80] : name;
    }

    /// <summary>A message's original as "{subject}.eml" in the app's attachment folder (for dragging out).</summary>
    public static async Task<StorageFile> EmlFileAsync(PosternApiClient api, string messageId, string subject)
    {
        var dir = Path.Combine(AppPaths.AttachmentCache, "eml-" + string.Concat(messageId.Select(c => char.IsLetterOrDigit(c) ? c : '_')));
        var path = Path.Combine(dir, SafeName(subject) + ".eml");
        if (!File.Exists(path))
        {
            Directory.CreateDirectory(dir);
            var tmp = path + ".part";
            await using (var fs = File.Create(tmp))
                await api.DownloadAsync(PosternApiClient.RawPath(messageId), fs);
            File.Move(tmp, path, true);
        }
        Postern.Core.Desktop.MarkOfTheWeb.Apply(path);
        return await StorageFile.GetFileFromPathAsync(path);
    }
}
