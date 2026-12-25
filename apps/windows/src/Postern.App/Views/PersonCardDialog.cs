using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Media;
using Postern.App.Services;
using Postern.Core.Api;
using Postern.Core.Compose;
using Postern.Core.Localization;
using Postern.Core.Models;
using Windows.ApplicationModel.DataTransfer;
using Postern.Core.Settings;

namespace Postern.App.Views;

/// <summary>
/// The person card (web PersonCard, Mac/iOS person sheet): opened from a sender's or recipient's
/// name. Who they are (every address, phones, company, postal addresses, birthday, where Postern
/// knows them from), recent conversations and files, and New message / VIP / Block.
/// GET /contacts/lookup?email= (provider contacts), else the contact search and GET /contacts/{id}.
/// </summary>
internal static class PersonCardDialog
{
    /// <summary>What the card can ask of the mail window.</summary>
    internal sealed record Host(XamlRoot Root, ElementTheme Theme, Func<string, Task> OpenThread, Func<Attachment, Task> OpenFile, Action<string> Note);

    public static async Task ShowAsync(AppSession s, Address who, Host host)
    {
        if (s.Api is not { } api) return;
        PersonCard? card = null;
        string? error = null;
        try
        {
            card = await api.PersonCardForAsync(who.Email, lookup: s.Has(Caps.ProviderContacts));
        }
        catch (PosternApiException e)
        {
            Log.Info("person card: " + e.Message);
            error = SettingsText.ErrorText(e);
        }
        var d = new ContentDialog
        {
            XamlRoot = host.Root,
            RequestedTheme = host.Theme,
            CloseButtonText = Loc.Get("Person_Close"),
            DefaultButton = ContentDialogButton.None,
        };
        AutomationProperties.SetAutomationId(d, "PersonCard");
        var contact = card?.Contact ?? new Contact { Name = who.Name, Emails = [who.Email] };
        d.Content = new ScrollViewer
        {
            Content = Build(s, contact, card, error, who, host, () => d.Hide()),
            MaxHeight = 560,
            Width = 420,
            VerticalScrollBarVisibility = ScrollBarVisibility.Auto,
            Padding = new Thickness(0, 0, 12, 0),
        };
        try
        {
            await d.ShowAsync();
        }
        catch (Exception e) when (e is InvalidOperationException or System.Runtime.InteropServices.COMException)
        {
            // another dialog is open
        }
    }

    private static TextBlock Caption(string text) => new()
    {
        Text = text,
        Style = (Style)Application.Current.Resources["CaptionTextBlockStyle"],
        Foreground = (Brush)Application.Current.Resources["TextFillColorSecondaryBrush"],
        TextWrapping = TextWrapping.Wrap,
    };

    private static TextBlock Heading(string text) => new()
    {
        Text = text,
        Style = (Style)Application.Current.Resources["BodyStrongTextBlockStyle"],
        Margin = new Thickness(0, 8, 0, 0),
    };

    private static HyperlinkButton Link(string text, string auto, Action click, string? tip = null)
    {
        var b = new HyperlinkButton { Content = new TextBlock { Text = text, TextTrimming = TextTrimming.CharacterEllipsis }, Padding = new Thickness(0, 2, 0, 2) };
        AutomationProperties.SetAutomationId(b, auto);
        AutomationProperties.SetName(b, text);
        if (tip is not null) ToolTipService.SetToolTip(b, tip);
        b.Click += (_, _) => click();
        return b;
    }

    private static UIElement Build(AppSession s, Contact c, PersonCard? card, string? error, Address who, Host host, Action close)
    {
        var p = new StackPanel { Spacing = 4 };
        var name = c.Name is { Length: > 0 } n ? n : who.Name is { Length: > 0 } wn ? wn : who.Email;

        // ── avatar, name, job
        var head = new Grid { ColumnSpacing = 14 };
        head.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        head.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        var avatar = new AvatarView { Size = 56, Address = new Address { Name = name, Email = who.Email }, VerticalAlignment = VerticalAlignment.Center };
        head.Children.Add(avatar);
        var who2 = new StackPanel { VerticalAlignment = VerticalAlignment.Center };
        var title = new TextBlock { Text = name, Style = (Style)Application.Current.Resources["SubtitleTextBlockStyle"], TextWrapping = TextWrapping.Wrap, IsTextSelectionEnabled = true };
        AutomationProperties.SetAutomationId(title, "PersonName");
        who2.Children.Add(title);
        var job = string.Join(" · ", new[] { c.JobTitle, c.Company }.Where(x => !string.IsNullOrWhiteSpace(x)));
        if (job.Length > 0) who2.Children.Add(Caption(job));
        if (c.Vip) who2.Children.Add(Caption(Loc.Get("Person_IsVip")));
        Grid.SetColumn(who2, 1);
        head.Children.Add(who2);
        p.Children.Add(head);

        if (error is not null) p.Children.Add(new InfoBar { IsOpen = true, IsClosable = false, Severity = InfoBarSeverity.Warning, Message = Loc.Format("Person_LoadFailed", error) });

        // ── actions
        var actions = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 8, Margin = new Thickness(0, 10, 0, 4) };
        var write = new Button { Content = Loc.Get("Person_NewMessage"), Style = (Style)Application.Current.Resources["AccentButtonStyle"] };
        AutomationProperties.SetAutomationId(write, "PersonNewMessage");
        write.Click += (_, _) =>
        {
            close();
            NewMessage(s, new Address { Name = c.Name, Email = who.Email });
        };
        actions.Children.Add(write);
        if (card is not null && c.Id.Length > 0)
        {
            var vip = new ToggleButton(Loc.Get("Person_Vip"), c.Vip, "PersonVip");
            vip.Button.Click += async (_, _) => await PatchAsync(s, c.Id, "vip", vip.Button.IsChecked == true, host, vip.Button);
            actions.Children.Add(vip.Button);
            var block = new ToggleButton(Loc.Get("Person_Block"), c.Blocked, "PersonBlock");
            block.Button.Click += async (_, _) => await PatchAsync(s, c.Id, "blocked", block.Button.IsChecked == true, host, block.Button);
            actions.Children.Add(block.Button);
        }
        p.Children.Add(actions);

        // ── addresses
        var emails = c.AllEmails();
        if (!emails.Contains(who.Email, StringComparer.OrdinalIgnoreCase)) emails.Insert(0, who.Email);
        p.Children.Add(Heading(Loc.Get("Person_Addresses")));
        foreach (var e in emails)
        {
            var row = new Grid { ColumnSpacing = 4 };
            row.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
            row.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
            row.Children.Add(Link(e, "PersonEmail", () =>
            {
                close();
                NewMessage(s, new Address { Name = c.Name, Email = e });
            }, Loc.Format("Person_WriteTo", e)));
            var copy = new Button { Content = new FontIcon { Glyph = Glyph.Copy, FontSize = 12 }, Background = Ui.Transparent, BorderThickness = new Thickness(0), Padding = new Thickness(8, 4, 8, 4) };
            AutomationProperties.SetName(copy, Loc.Format("Person_Copy", e));
            AutomationProperties.SetAutomationId(copy, "PersonCopy");
            ToolTipService.SetToolTip(copy, Loc.Format("Person_Copy", e));
            copy.Click += (_, _) =>
            {
                var pkg = new DataPackage();
                pkg.SetText(e);
                Clipboard.SetContent(pkg);
                host.Note(Loc.Get("MailMsg_AddressCopied"));
            };
            Grid.SetColumn(copy, 1);
            row.Children.Add(copy);
            p.Children.Add(row);
        }

        // ── phones, postal addresses, birthday
        if (c.Phones is { Count: > 0 } phones)
        {
            p.Children.Add(Heading(Loc.Get("Person_Phones")));
            foreach (var ph in phones)
            {
                var label = ph.Label is { Length: > 0 } l ? $"{ph.Number}  ({l})" : ph.Number;
                var tel = "tel:" + new string(ph.Number.Where(ch => char.IsDigit(ch) || ch == '+').ToArray());
                p.Children.Add(Link(label, "PersonPhone", () => AppCaps.OpenInBrowser(tel)));
            }
        }
        if (c.Addresses is { Count: > 0 } addrs)
        {
            p.Children.Add(Heading(Loc.Get("Person_Postal")));
            foreach (var a in addrs)
                p.Children.Add(new TextBlock { Text = a.Label is { Length: > 0 } l ? $"{a.Text}  ({l})" : a.Text, TextWrapping = TextWrapping.Wrap, IsTextSelectionEnabled = true });
        }
        if (FeatureRules.Birthday(c.Birthday, Loc.Culture) is { } bd)
        {
            p.Children.Add(Heading(Loc.Get("Person_Birthday")));
            p.Children.Add(new TextBlock { Text = bd });
        }

        // ── where Postern knows them from
        if (c.Sources is { Count: > 0 } sources)
        {
            p.Children.Add(new Border { Height = 8 });
            foreach (var src in sources) p.Children.Add(Caption(FeatureRules.SourceLabel(src)));
        }
        if (c.WebUrl is { Length: > 0 } web && Uri.TryCreate(web, UriKind.Absolute, out var wu) && wu.Scheme == "https")
            p.Children.Add(Link(Loc.Get(c.Sources?.Contains("microsoft") == true && c.Sources?.Contains("google") != true ? "Person_OpenOutlook" : "Person_OpenGoogle"), "PersonWebUrl", () => AppCaps.OpenInBrowser(web)));

        // ── recent conversations and files
        if (card?.RecentThreads is { Count: > 0 } threads)
        {
            p.Children.Add(Heading(Loc.Get("Person_Recent")));
            foreach (var t in threads.Take(10))
            {
                var subject = string.IsNullOrWhiteSpace(t.Subject) ? Loc.Get("Mail_NoSubject") : t.Subject;
                p.Children.Add(Link($"{subject}  ·  {Ui.ShortDate(t.LastMessageAt)}", "PersonThread", () =>
                {
                    close();
                    _ = host.OpenThread(t.Id);
                }));
            }
        }
        if (card?.RecentFiles is { Count: > 0 } files)
        {
            p.Children.Add(Heading(Loc.Get("Person_Files")));
            foreach (var f in files.Take(12))
            {
                var label = $"{f.Attachment.Filename}  ·  {Ui.Size(f.Attachment.Size)}  ·  {Ui.ShortDate(f.Date)}";
                p.Children.Add(Link(label, "PersonFile", () => _ = host.OpenFile(f.Attachment), Loc.Get(f.FromMe ? "Person_FileFromYou" : "Person_FileFromThem")));
            }
        }
        return p;
    }

    private static void NewMessage(AppSession s, Address to) =>
        ComposeWindow.Open(s, new ComposeRequest("mailto", Mailto: new Addresses.MailtoParts([to], [], [], "", "", null)));

    /// <summary>PATCH /contacts/{id} {vip} or {blocked}; the toggle goes back when the Hub says no.</summary>
    private static async Task PatchAsync(AppSession s, string id, string field, bool on, Host host, Microsoft.UI.Xaml.Controls.Primitives.ToggleButton b)
    {
        if (s.Api is not { } api) return;
        b.IsEnabled = false;
        try
        {
            await api.SendJsonAsync(new HttpMethod("PATCH"), "/api/v1/contacts/" + Uri.EscapeDataString(id), new JsonObject { [field] = on });
        }
        catch (PosternApiException e)
        {
            b.IsChecked = !on;
            host.Note(SettingsText.ErrorText(e));
        }
        finally
        {
            b.IsEnabled = true;
        }
    }

    /// <summary>A labelled on/off button (VIP, Block).</summary>
    private sealed class ToggleButton
    {
        public ToggleButton(string text, bool on, string auto)
        {
            Button = new Microsoft.UI.Xaml.Controls.Primitives.ToggleButton { Content = text, IsChecked = on };
            AutomationProperties.SetAutomationId(Button, auto);
        }

        public Microsoft.UI.Xaml.Controls.Primitives.ToggleButton Button { get; }
    }
}
