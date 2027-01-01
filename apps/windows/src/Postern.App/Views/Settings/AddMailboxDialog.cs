using System.Text.Json;
using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Input;
using Postern.Core.Api;
using Postern.Core.Json;
using Postern.Core.Models;
using Postern.Core.Settings;
using Windows.System;
using Postern.Core.Localization;

namespace Postern.App.Views.Settings;

/// <summary>An IMAP or SMTP server as typed in the form.</summary>
internal sealed class ServerCfg(string host, int port, string security)
{
    public string Host { get; set; } = host;
    public int Port { get; set; } = port;
    public string Security { get; set; } = security;

    public ServerCfg Copy() => new(Host, Port, Security);

    public JsonObject ToJson() => new() { ["host"] = Host.Trim(), ["port"] = Port, ["security"] = Security };

    public static ServerCfg? From(JsonNode? n) =>
        n is JsonObject o ? new ServerCfg(Str(o, "host") ?? "", o["port"] is JsonValue v && v.TryGetValue<int>(out var p) ? p : 0, Str(o, "security") ?? "tls") : null;

    internal static string? Str(JsonObject? o, string key) => o?[key] is JsonValue v && v.TryGetValue<string>(out var s) ? s : null;
}

/// <summary>What POST /mailboxes/discover found out about an address (protocol DiscoverResult).</summary>
internal sealed record Discover(string Email, string Provider, string ProviderLabel, List<string> AuthMethods, ServerCfg? Imap, ServerCfg? Smtp,
    string? JmapSessionUrl, string? AppPasswordUrl, string? UsernameHint, string? Help, string? GuideUrl = null)
{
    public static Discover Parse(JsonNode? n, string email)
    {
        var o = n as JsonObject;
        var methods = (o?["authMethods"] as JsonArray)?.Select(x => x is JsonValue v && v.TryGetValue<string>(out var s) ? s : null).OfType<string>().ToList() ?? [];
        return new Discover(
            ServerCfg.Str(o, "email") ?? email,
            ServerCfg.Str(o, "provider") ?? "imap",
            ServerCfg.Str(o, "providerLabel") ?? "",
            methods,
            ServerCfg.From(o?["imap"]),
            ServerCfg.From(o?["smtp"]),
            ServerCfg.Str(o, "jmapSessionUrl"),
            ServerCfg.Str(o, "appPasswordUrl"),
            ServerCfg.Str(o, "usernameHint"),
            ServerCfg.Str(o, "help"),
            ServerCfg.Str(o, "guideUrl"));
    }
}

/// <summary>
/// Add a mailbox (web: AddMailbox.tsx): provider tiles, the address, then the sign-in the provider
/// offers. Google (and Microsoft when the Hub offers it) signs in in the system browser and the new
/// mailbox is picked up from the change feed and by asking GET /mailboxes; Microsoft can also sign in
/// with a code (device flow, polled); IMAP/JMAP providers take a password or token with the server
/// settings looked up automatically. Ends with the download progress of the new mailbox.
/// </summary>
internal sealed class AddMailboxDialog
{
    public static string GoogleNeedsHub => Loc.Get("AddMailbox_GoogleNeedsHub");

    private enum Step { Email, Method, Password, Token, Device, Browser, Done }

    private readonly SettingsContext _ctx;
    private readonly ContentDialog _d;
    private readonly ScrollViewer _host;
    private Step _step = Step.Email;
    private Discover? _disc;
    private string? _provider;
    private string _email = "";
    private bool _busy;
    private (string Title, string Body, bool Admin)? _err;
    private string _password = "", _token = "", _displayName = "", _username = "", _sessionUrl = "";
    private bool _advanced;
    private ServerCfg _imap = new("", 993, "tls"), _smtp = new("", 587, "starttls");
    private string? _deviceStatus;
    private (string FlowId, string UserCode, string VerificationUri, int Interval)? _flow;
    private HashSet<string> _known = [];
    private string? _doneId;
    private Mailbox? _doneMailbox;
    private int _gen;
    private bool _closed;
    private Control? _focus;

    private AddMailboxDialog(SettingsContext ctx)
    {
        _ctx = ctx;
        _d = SettingsUi.Dialog(Loc.Get("AddMailbox_Title"), new StackPanel(), "", width: 460);
        _host = (ScrollViewer)_d.Content;
        AutomationProperties.SetAutomationId(_d, "add-mailbox-dialog");
        _d.PrimaryButtonClick += (s, a) =>
        {
            if (_step == Step.Done) return;
            a.Cancel = true;
            Primary();
        };
        _d.SecondaryButtonClick += (s, a) =>
        {
            a.Cancel = true;
            Secondary();
        };
    }

    /// <summary>
    /// Opens the dialog. <paramref name="email"/>: start with this address (reconnecting Microsoft
    /// with a code: goes straight to the <paramref name="prefer"/> methods); <paramref name="provider"/>:
    /// a provider already picked.
    /// </summary>
    public static async Task ShowAsync(SettingsContext ctx, string? email = null, string? provider = null, string[]? prefer = null)
    {
        var dlg = new AddMailboxDialog(ctx);
        if (provider is not null) dlg._provider = provider;
        if (email is not null)
        {
            dlg._email = email;
            dlg._provider ??= "microsoft";
        }
        dlg.Render();
        void Nav() => dlg.OnNavigation();
        ctx.Session.NavigationChanged += Nav;
        dlg._d.Opened += (s, e) =>
        {
            if (email is not null) _ = dlg.DiscoverAsync(email, prefer ?? []);
        };
        try
        {
            await ctx.ShowDialogAsync(dlg._d);
        }
        finally
        {
            ctx.Session.NavigationChanged -= Nav;
            dlg._closed = true;
            dlg._gen++;
        }
    }

    private bool HubOffline => _ctx.IsEngine && !_ctx.Session.HubOnline;
    private bool IsAdmin => _ctx.IsAdmin;

    // ───────────────────────────── steps ──

    private void GoTo(Step step, Discover? d)
    {
        _step = step;
        _disc = d;
        _gen++;
        Render();
        if (step == Step.Browser) _ = PollBrowserAsync(_gen);
        if (step == Step.Device && _flow is { } f) _ = PollDeviceAsync(_gen, f.FlowId, f.Interval);
    }

    /// <summary>Back to the address (keeps what was typed so it can be corrected).</summary>
    private void Reset()
    {
        _step = Step.Email;
        _err = null;
        _password = "";
        _token = "";
        _busy = false;
        _advanced = false;
        _deviceStatus = null;
        _gen++;
        Render();
    }

    /// <summary>Like Reset, but also forgets the address ("Add another").</summary>
    private void StartOver()
    {
        _provider = null;
        _email = "";
        _displayName = "";
        _username = "";
        Reset();
    }

    private void Primary()
    {
        switch (_step)
        {
            case Step.Email when _provider is not null:
                _ = DiscoverAsync(_email, ProviderMarks.Info(_provider).Prefer);
                break;
            case Step.Password when _disc is not null:
                _ = SubmitPasswordAsync(_disc);
                break;
            case Step.Token when _disc is not null:
                _ = SubmitTokenAsync(_disc);
                break;
            case Step.Browser when _disc is not null:
                _ = ChooseAsync(_disc, "oauth");
                break;
        }
    }

    private void Secondary()
    {
        switch (_step)
        {
            case Step.Email:
                _err = null;
                _provider = null;
                Render();
                break;
            case Step.Method:
                Reset();
                break;
            case Step.Done:
                StartOver();
                break;
            default:
                if (_disc is { AuthMethods.Count: > 1 } d)
                {
                    _err = null;
                    _busy = false;
                    GoTo(Step.Method, d);
                }
                else Reset();
                break;
        }
    }

    /// <summary>Looks the address up. <paramref name="prefer"/> goes straight to the first of those sign-in methods the provider offers.</summary>
    private async Task DiscoverAsync(string address, string[] prefer)
    {
        if (_busy) return;
        var addr = address.Trim();
        if (!SettingsValidation.IsValidEmail(addr))
        {
            _err = (Loc.Get("AddMailbox_EnterEmailTitle"), Loc.Get("AddMailbox_EnterEmailBody"), false);
            Render();
            return;
        }
        _busy = true;
        _err = null;
        Render();
        try
        {
            var n = await _ctx.Api.SendJsonAsync(HttpMethod.Post, "/api/v1/mailboxes/discover", new JsonObject { ["email"] = addr });
            if (_closed) return;
            var d = Discover.Parse(n, addr);
            if (d.Imap is not null) _imap = d.Imap.Copy();
            if (d.Smtp is not null) _smtp = d.Smtp.Copy();
            _username = d.UsernameHint ?? d.Email;
            _sessionUrl = d.JmapSessionUrl ?? "";
            _busy = false;
            var preferred = prefer.FirstOrDefault(m => d.AuthMethods.Contains(m));
            if (preferred is not null) await ChooseAsync(d, preferred);
            else if (d.AuthMethods.Count == 1) await ChooseAsync(d, d.AuthMethods[0]);
            else GoTo(Step.Method, d);
        }
        catch (Exception e)
        {
            if (_closed) return;
            _busy = false;
            if (_ctx.IsEngine && SettingsText.IsHubUnreachable(e)) OfflineManual(addr);
            else
            {
                _err = ErrText(e);
                Render();
            }
        }
    }

    /// <summary>
    /// This device gets mail itself and the Hub is away: the server lookup needs the Hub, but a
    /// password mailbox can still be added here (the engine checks it and passes it on later).
    /// </summary>
    private void OfflineManual(string address)
    {
        var domain = address[(address.LastIndexOf('@') + 1)..].ToLowerInvariant();
        if (domain is "gmail.com" or "googlemail.com")
        {
            _err = (Loc.Get("AddMailbox_HubUnreachableTitle"), GoogleNeedsHub + ".", false);
            Render();
            return;
        }
        _imap = new ServerCfg($"imap.{domain}", 993, "tls");
        _smtp = new ServerCfg($"smtp.{domain}", 587, "starttls");
        _username = address;
        _advanced = true;
        GoTo(Step.Password, new Discover(address, "imap", domain, ["password"], null, null, null, null, null,
            Loc.Get("AddMailbox_OfflineHelp")));
    }

    private async Task ChooseAsync(Discover d, string m)
    {
        _err = null;
        if (m == "password")
        {
            GoTo(Step.Password, d);
            return;
        }
        if (m == "token")
        {
            GoTo(Step.Token, d);
            return;
        }
        if (m == "oauth" && HubOffline)
        {
            _err = (Loc.Get("AddMailbox_HubUnreachableTitle"), GoogleNeedsHub + ".", false);
            Render();
            return;
        }
        if (_busy) return;
        _busy = true;
        Render();
        try
        {
            if (m == "oauth")
            {
                // This app can't go to Google's page itself: the sign-in runs in the system browser and
                // returns to the Hub's own web app there; the new mailbox then arrives here.
                var r = await _ctx.Api.SendJsonAsync(HttpMethod.Post, "/api/v1/mailboxes/oauth/start", new JsonObject
                {
                    ["provider"] = d.Provider == "microsoft" ? "microsoft" : "gmail",
                    ["loginHint"] = d.Email,
                    ["returnTo"] = "/settings/mailboxes",
                });
                if (_closed) return;
                _known = [.. _ctx.State.Mailboxes.Select(x => x.Id)];
                _busy = false;
                GoTo(Step.Browser, d);
                if (ServerCfg.Str(r as JsonObject, "authUrl") is { Length: > 0 } url) _ctx.OpenUrl(url);
            }
            else if (m == "oauth_device")
            {
                var f = await _ctx.Api.SendJsonAsync(HttpMethod.Post, "/api/v1/mailboxes/oauth/device/start", new JsonObject { ["provider"] = "microsoft", ["loginHint"] = d.Email }) as JsonObject;
                if (_closed) return;
                _flow = (ServerCfg.Str(f, "flowId") ?? "", ServerCfg.Str(f, "userCode") ?? "", ServerCfg.Str(f, "verificationUri") ?? "https://microsoft.com/devicelogin",
                    f?["interval"] is JsonValue iv && iv.TryGetValue<int>(out var i) ? i : 5);
                _deviceStatus = null;
                _busy = false;
                GoTo(Step.Device, d);
            }
            else
            {
                _busy = false;
                Render();
            }
        }
        catch (Exception e)
        {
            if (_closed) return;
            _busy = false;
            _err = ErrText(e);
            Render();
        }
    }

    private Mailbox? FindAdded(IEnumerable<Mailbox> list, string email, HashSet<string> known) =>
        list.FirstOrDefault(mb => !known.Contains(mb.Id) && string.Equals(mb.Email, email, StringComparison.OrdinalIgnoreCase));

    /// <summary>Google in the system browser: watch for the new mailbox (the change feed, and GET /mailboxes every few seconds).</summary>
    private async Task PollBrowserAsync(int gen)
    {
        while (!_closed && gen == _gen)
        {
            await Task.Delay(3000);
            if (_closed || gen != _gen || _disc is null) return;
            try
            {
                var list = await _ctx.Api.GetMailboxesAsync();
                if (_closed || gen != _gen) return;
                if (FindAdded(list, _disc.Email, _known) is { } added)
                {
                    Done(added);
                    return;
                }
            }
            catch (Exception)
            {
                // keep waiting
            }
        }
    }

    private async Task PollDeviceAsync(int gen, string flowId, int interval)
    {
        var wait = Math.Max(2, interval) * 1000;
        while (true)
        {
            await Task.Delay(wait);
            if (_closed || gen != _gen) return;
            try
            {
                var s = await _ctx.Api.GetJsonAsync($"/api/v1/mailboxes/oauth/device/{Uri.EscapeDataString(flowId)}") as JsonObject;
                if (_closed || gen != _gen) return;
                var status = ServerCfg.Str(s, "status");
                if (status == "complete" && s?["mailbox"] is JsonObject mbj && mbj.Deserialize(PosternJsonContext.Default.Mailbox) is { } mb)
                {
                    Done(mb);
                    return;
                }
                if (status == "expired")
                {
                    _deviceStatus = Loc.Get("AddMailbox_CodeExpired");
                    Render();
                    return;
                }
                if (status == "error")
                {
                    _deviceStatus = SettingsText.Readable(ServerCfg.Str(s, "message")) ?? Loc.Get("AddMailbox_MicrosoftDenied");
                    Render();
                    return;
                }
            }
            catch (Exception)
            {
                // keep polling
            }
        }
    }

    private void OnNavigation()
    {
        if (_closed) return;
        if (_step == Step.Browser && _disc is not null && FindAdded(_ctx.State.Mailboxes, _disc.Email, _known) is { } added) Done(added);
        else if (_step == Step.Done) Render();
    }

    private void Done(Mailbox mb)
    {
        _doneId = mb.Id;
        _doneMailbox = mb;
        _busy = false;
        _err = null;
        _password = "";
        _token = "";
        _step = Step.Done;
        _gen++;
        Render();
    }

    private Task SubmitPasswordAsync(Discover d)
    {
        var body = new JsonObject
        {
            ["kind"] = "password",
            ["email"] = d.Email,
            ["password"] = _password,
            ["imap"] = _imap.ToJson(),
            ["smtp"] = _smtp.ToJson(),
        };
        if (_displayName.Trim().Length > 0) body["displayName"] = _displayName.Trim();
        if (_username.Trim().Length > 0) body["username"] = _username.Trim();
        return AddAsync(body, d.Email, e =>
        {
            if (e is PosternApiException { Code: "provider_error" }) _advanced = true;
        });
    }

    private Task SubmitTokenAsync(Discover d)
    {
        var body = new JsonObject
        {
            ["kind"] = "jmap",
            ["email"] = d.Email,
            ["sessionUrl"] = _sessionUrl.Trim(),
            ["token"] = _token.Trim(),
        };
        if (_displayName.Trim().Length > 0) body["displayName"] = _displayName.Trim();
        return AddAsync(body, d.Email, null);
    }

    /// <summary>
    /// POST /mailboxes. The Hub checks the connection first, which can take up to ~90 s, longer than
    /// this app waits for an answer: after a timeout it keeps looking for the new mailbox for a while.
    /// </summary>
    private async Task AddAsync(JsonObject body, string email, Action<Exception>? onError)
    {
        if (_busy) return;
        _busy = true;
        _err = null;
        Render();
        var known = _ctx.State.Mailboxes.Select(m => m.Id).ToHashSet();
        try
        {
            var n = await _ctx.Api.SendJsonAsync(HttpMethod.Post, "/api/v1/mailboxes", body);
            if (_closed) return;
            var mb = n is JsonObject o ? o.Deserialize(PosternJsonContext.Default.Mailbox) : null;
            if (mb is not null) Done(mb);
            else if (await WaitForMailboxAsync(email, known, TimeSpan.FromSeconds(20)) is { } found) Done(found);
            else
            {
                _busy = false;
                Render();
            }
        }
        catch (Exception e)
        {
            if (_closed) return;
            if (SettingsKit.IsTimeout(e) && await WaitForMailboxAsync(email, known, TimeSpan.FromSeconds(60)) is { } found)
            {
                Done(found);
                return;
            }
            if (_closed) return;
            _busy = false;
            _err = SettingsKit.IsTimeout(e) ? (Loc.Get("AddMailbox_DidntWorkTitle"), Loc.Get("AddMailbox_TookTooLong"), false) : ErrText(e);
            onError?.Invoke(e);
            Render();
        }
    }

    private async Task<Mailbox?> WaitForMailboxAsync(string email, HashSet<string> known, TimeSpan howLong)
    {
        var until = DateTime.UtcNow + howLong;
        while (!_closed && DateTime.UtcNow < until)
        {
            if (FindAdded(_ctx.State.Mailboxes, email, known) is { } inState) return inState;
            try
            {
                if (FindAdded(await _ctx.Api.GetMailboxesAsync(), email, known) is { } added) return added;
            }
            catch (Exception)
            {
                // keep looking
            }
            await Task.Delay(3000);
        }
        return null;
    }

    private (string Title, string Body, bool Admin) ErrText(Exception e)
    {
        if (SettingsText.IsHubUnreachable(e)) return (Loc.Get("AddMailbox_HubUnreachableTitle"), Loc.Get("AddMailbox_NeedsHubBody"), false);
        if (e is PosternApiException a)
        {
            if (a.Code == "auth_failed") return (Loc.Get("AddMailbox_AuthFailedTitle"), SettingsText.Shown(a) ?? Loc.Get("AddMailbox_AuthFailedBody"), false);
            if (a.Code == "provider_error") return (Loc.Get("AddMailbox_ProviderErrorTitle"), SettingsText.Shown(a) ?? Loc.Get("AddMailbox_ProviderErrorBody"), false);
            if (a.Code == "not_configured")
                return (Loc.Get("AddMailbox_NotConfiguredTitle"),
                    IsAdmin ? Loc.Get("AddMailbox_NotConfiguredAdmin") : Loc.Get("AddMailbox_NotConfiguredUser"), IsAdmin);
        }
        return (Loc.Get("AddMailbox_DidntWorkTitle"), SettingsText.ErrorText(e), false);
    }

    private static string MethodLabel(Discover d, string m)
    {
        if (d.Provider == "microsoft")
        {
            if (m == "oauth") return Loc.Get("AddMailbox_SignInMicrosoft");
            if (m == "oauth_device" && d.AuthMethods.Contains("oauth")) return Loc.Get("AddMailbox_SignInMicrosoftCode");
        }
        return m switch
        {
            "oauth" => Loc.Get("AddMailbox_SignInGoogle"),
            "oauth_device" => Loc.Get("AddMailbox_SignInMicrosoft"),
            "password" => Loc.Get("AddMailbox_UsePassword"),
            "token" => Loc.Get("AddMailbox_UseToken"),
            _ => m,
        };
    }

    // ───────────────────────────── drawing ──

    private void Render()
    {
        if (_closed) return;
        var info = _provider is null ? null : ProviderMarks.Info(_provider);
        _d.Title = _step switch
        {
            Step.Email => info is not null && _provider != "other" ? Loc.Format("AddMailbox_ConnectProvider", info.Name) : Loc.Get("AddMailbox_Title"),
            Step.Done => Loc.Get("AddMailbox_Added"),
            _ => Loc.Format("AddMailbox_ConnectProvider", _disc?.ProviderLabel ?? ""),
        };
        _focus = null;
        var root = new StackPanel { Spacing = 14 };
        if (_step == Step.Email && _provider is null) root.Children.Add(SettingsUi.Text(Loc.Get("AddMailbox_WhereLives")));
        if (_err is { } err)
        {
            Button? admin = null;
            if (err.Admin)
            {
                admin = new Button { Content = Loc.Get("AddMailbox_OpenProviderSettings") };
                AutomationProperties.SetAutomationId(admin, "add-mailbox-open-admin");
                admin.Click += (_, _) =>
                {
                    _d.Hide();
                    _ctx.Navigate("admin");
                };
            }
            root.Children.Add(SettingsUi.Info(err.Title + ".", err.Body, InfoBarSeverity.Error, id: "add-mailbox-error", action: admin));
        }
        switch (_step)
        {
            case Step.Email when _provider is null:
                root.Children.Add(ProviderMarks.Tiles(p =>
                {
                    _err = null;
                    _provider = p;
                    Render();
                }));
                break;
            case Step.Email:
                RenderEmail(root, info!);
                break;
            case Step.Method:
                RenderMethods(root, _disc!);
                break;
            case Step.Device:
                RenderDevice(root);
                break;
            case Step.Browser:
                RenderBrowser(root, _disc!);
                break;
            case Step.Password:
                RenderPassword(root, _disc!);
                break;
            case Step.Token:
                RenderToken(root, _disc!);
                break;
            case Step.Done:
                RenderDone(root);
                break;
        }
        _host.Content = root;
        UpdateButtons();
        if (_focus is { } f) f.Loaded += (_, _) => f.Focus(FocusState.Programmatic);
    }

    private void UpdateButtons()
    {
        string primary = "", secondary = Loc.Get("AddMailbox_Back"), close = Loc.Get("AddMailbox_Cancel");
        var enabled = !_busy;
        switch (_step)
        {
            case Step.Email when _provider is null:
                secondary = "";
                break;
            case Step.Email when _provider is "google" or "microsoft":
                break;
            case Step.Email:
                primary = Loc.Get("AddMailbox_Continue");
                enabled = !_busy && _email.Trim().Length > 0;
                break;
            case Step.Method:
            case Step.Device:
                break;
            case Step.Browser:
                primary = Loc.Get("AddMailbox_OpenSignInAgain");
                enabled = !_busy && !HubOffline;
                break;
            case Step.Password:
                primary = _busy ? Loc.Get("AddMailbox_Checking") : Loc.Get("AddMailbox_Connect");
                enabled = !_busy && _password.Length > 0;
                break;
            case Step.Token:
                primary = Loc.Get("AddMailbox_Connect");
                enabled = !_busy && _token.Trim().Length > 0;
                break;
            case Step.Done:
                primary = Loc.Get("AddMailbox_Done");
                secondary = Loc.Get("AddMailbox_AddAnother");
                close = "";
                break;
        }
        _d.PrimaryButtonText = primary;
        _d.SecondaryButtonText = secondary;
        _d.CloseButtonText = close;
        _d.IsPrimaryButtonEnabled = enabled;
        _d.IsSecondaryButtonEnabled = !_busy || _step is Step.Browser or Step.Device;
        _d.DefaultButton = primary.Length > 0 ? ContentDialogButton.Primary : ContentDialogButton.None;
    }

    private T Enter<T>(T box, Action onEnter) where T : UIElement
    {
        box.KeyDown += (_, e) =>
        {
            if (e.Key != VirtualKey.Enter) return;
            e.Handled = true;
            onEnter();
        };
        return box;
    }

    private void RenderEmail(StackPanel root, ProviderInfo info)
    {
        var label = SettingsUi.HStack(8, ProviderMarks.Mark(info.Id, 16), SettingsUi.Text(info.Field, "BodyStrongTextBlockStyle"));
        var box = new TextBox { Text = _email, PlaceholderText = info.Placeholder, InputScope = Scope(InputScopeNameValue.EmailSmtpAddress), IsSpellCheckEnabled = false };
        AutomationProperties.SetName(box, info.Field);
        AutomationProperties.SetAutomationId(box, "add-mailbox-email");
        root.Children.Add(SettingsUi.VStack(6, label, box));
        _focus = box;
        if (info.Id is "google" or "microsoft")
        {
            var text = info.Id == "google" ? Loc.Get("AddMailbox_SignInGoogle") : Loc.Get("AddMailbox_SignInMicrosoft");
            var b = ProviderMarks.BrandButton(info.Id, text, out _, out var ring, "add-mailbox-signin");
            ring.Visibility = _busy ? Visibility.Visible : Visibility.Collapsed;
            b.IsEnabled = !_busy && _email.Trim().Length > 0;
            b.Click += (s, e) => _ = DiscoverAsync(_email, info.Prefer);
            box.TextChanged += (_, _) =>
            {
                _email = box.Text;
                b.IsEnabled = !_busy && _email.Trim().Length > 0;
            };
            Enter(box, () =>
            {
                if (!_busy && _email.Trim().Length > 0) _ = DiscoverAsync(_email, info.Prefer);
            });
            root.Children.Add(b);
        }
        else
        {
            box.TextChanged += (_, _) =>
            {
                _email = box.Text;
                UpdateButtons();
            };
            Enter(box, () =>
            {
                if (!_busy && _email.Trim().Length > 0) _ = DiscoverAsync(_email, info.Prefer);
            });
            if (_busy) root.Children.Add(SettingsUi.Spinner(18));
        }
    }

    private static InputScope Scope(InputScopeNameValue v)
    {
        var s = new InputScope();
        s.Names.Add(new InputScopeName(v));
        return s;
    }

    private void RenderMethods(StackPanel root, Discover d)
    {
        if (!string.IsNullOrEmpty(d.Help)) root.Children.Add(SettingsUi.Caption(d.Help));
        var list = new StackPanel { Spacing = 4 };
        AutomationProperties.SetName(list, Loc.Get("AddMailbox_WaysToSignIn"));
        for (var i = 0; i < d.AuthMethods.Count; i++)
        {
            var m = d.AuthMethods[i];
            // Google's sign-in comes back to the Hub, so it can't finish while the Hub is away.
            var needsHub = m == "oauth" && HubOffline;
            var mark = ProviderMarks.MethodMark(d.Provider, m);
            mark.VerticalAlignment = VerticalAlignment.Center;
            var name = SettingsUi.Text(MethodLabel(d, m), "BodyStrongTextBlockStyle");
            TextBlock? note = null;
            if (needsHub) note = SettingsUi.Caption(GoogleNeedsHub);
            else if (i == 0)
            {
                note = SettingsUi.Caption(Loc.Get("AddMailbox_Recommended"));
                note.Foreground = SettingsUi.Res("AccentTextFillColorPrimaryBrush");
            }
            var texts = SettingsUi.VStack(0, name, note);
            texts.VerticalAlignment = VerticalAlignment.Center;
            var chevron = SettingsUi.Icon(Glyphs.ChevronRight, 12);
            chevron.VerticalAlignment = VerticalAlignment.Center;
            var g = new Grid { ColumnSpacing = 14 };
            g.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(28) });
            g.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
            g.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
            g.Children.Add(mark);
            Grid.SetColumn(texts, 1);
            g.Children.Add(texts);
            Grid.SetColumn(chevron, 2);
            g.Children.Add(chevron);
            var b = new Button
            {
                Content = g,
                HorizontalAlignment = HorizontalAlignment.Stretch,
                HorizontalContentAlignment = HorizontalAlignment.Stretch,
                Padding = new Thickness(12, 10, 14, 10),
                MinHeight = 56,
                IsEnabled = !_busy && !needsHub,
                Background = SettingsUi.Res("CardBackgroundFillColorDefaultBrush"),
                BorderBrush = i == 0 && !needsHub ? SettingsUi.Res("AccentFillColorDefaultBrush") : SettingsUi.Res("CardStrokeColorDefaultBrush"),
            };
            AutomationProperties.SetName(b, MethodLabel(d, m));
            AutomationProperties.SetAutomationId(b, "add-mailbox-method-" + m);
            b.Click += (s, e) => _ = ChooseAsync(d, m);
            list.Children.Add(b);
            if (i == 0 && !needsHub) _focus = b;
        }
        root.Children.Add(list);
        if (_busy) root.Children.Add(SettingsUi.Spinner(18));
    }

    private void RenderDevice(StackPanel root)
    {
        if (_flow is not { } f) return;
        root.Children.Add(SettingsUi.Text(Loc.Get("AddMailbox_DeviceInstruction")));
        var code = new TextBlock
        {
            Text = f.UserCode,
            FontFamily = new Microsoft.UI.Xaml.Media.FontFamily("Cascadia Mono, Consolas"),
            FontSize = 30,
            FontWeight = Microsoft.UI.Text.FontWeights.SemiBold,
            CharacterSpacing = 120,
            IsTextSelectionEnabled = true,
            HorizontalAlignment = HorizontalAlignment.Center,
        };
        AutomationProperties.SetName(code, Loc.Get("AddMailbox_Code"));
        AutomationProperties.SetAutomationId(code, "add-mailbox-device-code");
        root.Children.Add(SettingsUi.CardBorder(code, new Thickness(16, 14, 16, 14)));
        var copy = SettingsUi.Button(Loc.Get("AddMailbox_CopyCode"), () => _ctx.Copy(f.UserCode, Loc.Get("AddMailbox_CodeCopied")), glyph: Glyphs.Copy, id: "add-mailbox-copy-code");
        var open = SettingsUi.Button(Loc.Get("AddMailbox_OpenDeviceLogin"), () => _ctx.OpenUrl(f.VerificationUri), ButtonKind.Accent, Glyphs.OpenInNew, "add-mailbox-open-devicelogin");
        var row = SettingsUi.HStack(8, copy, open);
        row.HorizontalAlignment = HorizontalAlignment.Center;
        root.Children.Add(row);
        _focus = open;
        UIElement wait;
        if (_deviceStatus is { } s)
        {
            var t = SettingsUi.Text(s);
            t.Foreground = SettingsUi.Res("SystemFillColorCriticalBrush");
            wait = t;
        }
        else wait = SettingsUi.HStack(8, new ProgressRing { Width = 16, Height = 16, IsActive = true }, SettingsUi.Caption(Loc.Get("AddMailbox_WaitingMicrosoft")));
        if (wait is FrameworkElement fw) fw.HorizontalAlignment = HorizontalAlignment.Center;
        AutomationProperties.SetLiveSetting(wait, Microsoft.UI.Xaml.Automation.Peers.AutomationLiveSetting.Polite);
        AutomationProperties.SetAutomationId(wait, "add-mailbox-device-status");
        root.Children.Add(wait);
    }

    private void RenderBrowser(StackPanel root, Discover d)
    {
        var icon = SettingsUi.Icon(Glyphs.Globe, 36);
        icon.Foreground = SettingsUi.Res("AccentTextFillColorPrimaryBrush");
        icon.HorizontalAlignment = HorizontalAlignment.Center;
        root.Children.Add(icon);
        var t = SettingsUi.Text(Loc.Format("AddMailbox_FinishInBrowser", d.ProviderLabel), "BodyStrongTextBlockStyle");
        t.TextAlignment = TextAlignment.Center;
        t.HorizontalAlignment = HorizontalAlignment.Center;
        root.Children.Add(t);
        var h = SettingsUi.Caption(Loc.Format("AddMailbox_HubKeepsSignIn", d.Email));
        h.TextAlignment = TextAlignment.Center;
        h.HorizontalAlignment = HorizontalAlignment.Center;
        root.Children.Add(h);
        var wait = SettingsUi.HStack(8, new ProgressRing { Width = 16, Height = 16, IsActive = true }, SettingsUi.Caption(Loc.Get("AddMailbox_WaitingBrowser")));
        wait.HorizontalAlignment = HorizontalAlignment.Center;
        AutomationProperties.SetAutomationId(wait, "add-mailbox-browser-wait");
        root.Children.Add(wait);
        if (HubOffline) root.Children.Add(SettingsUi.Caption(GoogleNeedsHub));
    }

    private void RenderPassword(StackPanel root, Discover d)
    {
        if (!string.IsNullOrEmpty(d.Help))
        {
            Button? create = null;
            if (d.AppPasswordUrl is { Length: > 0 } url)
            {
                create = SettingsUi.Button(Loc.Get("AddMailbox_CreateAppPassword"), () => _ctx.OpenUrl(url), glyph: Glyphs.OpenInNew, id: "add-mailbox-app-password");
            }
            var bar = SettingsUi.Info(null, d.Help, InfoBarSeverity.Informational, id: "add-mailbox-help", action: create);
            bar.IconSource = new FontIconSource { Glyph = Glyphs.Key };
            root.Children.Add(bar);
            // Hubs before 0.11.2 name no guide, not even for iCloud.
            if ((d.GuideUrl ?? (d.ProviderLabel == "iCloud" ? "https://docs.posternmail.app/providers/icloud/" : null)) is { Length: > 0 } guide)
                root.Children.Add(SettingsUi.Button(Loc.Get("AddMailbox_Guide"), () => _ctx.OpenUrl(guide), glyph: Glyphs.OpenInNew, id: "add-mailbox-guide"));
        }
        var label = d.AppPasswordUrl is { Length: > 0 } ? Loc.Get("AddMailbox_AppPassword") : Loc.Get("AddMailbox_Password");
        var pw = new PasswordBox { Password = _password };
        AutomationProperties.SetName(pw, label);
        AutomationProperties.SetAutomationId(pw, "add-mailbox-password");
        pw.PasswordChanged += (_, _) =>
        {
            _password = pw.Password;
            UpdateButtons();
        };
        Enter(pw, () =>
        {
            if (!_busy && _password.Length > 0) _ = SubmitPasswordAsync(d);
        });
        root.Children.Add(SettingsKit.Field(label, pw));
        _focus = pw;

        var name = new TextBox { Text = _displayName, PlaceholderText = _ctx.State.User?.Name ?? "" };
        AutomationProperties.SetName(name, Loc.Get("AddMailbox_YourName"));
        AutomationProperties.SetAutomationId(name, "add-mailbox-name");
        name.TextChanged += (_, _) => _displayName = name.Text;
        Enter(name, () =>
        {
            if (!_busy && _password.Length > 0) _ = SubmitPasswordAsync(d);
        });
        root.Children.Add(SettingsKit.Field(Loc.Get("AddMailbox_YourName"), name));

        var user = new TextBox { Text = _username, IsSpellCheckEnabled = false };
        AutomationProperties.SetName(user, Loc.Get("AddMailbox_Username"));
        AutomationProperties.SetAutomationId(user, "add-mailbox-username");
        user.TextChanged += (_, _) => _username = user.Text;
        var adv = SettingsUi.VStack(14,
            SettingsKit.Field(Loc.Get("AddMailbox_Username"), user),
            ServerFields(Loc.Get("AddMailbox_Incoming"), _imap, "add-mailbox-imap", "imap.example.com"),
            ServerFields(Loc.Get("AddMailbox_Outgoing"), _smtp, "add-mailbox-smtp", "smtp.example.com"));
        root.Children.Add(Advanced(Loc.Get("AddMailbox_ServerSettings"), adv, "add-mailbox-server-settings"));
    }

    private Expander Advanced(string header, UIElement content, string id)
    {
        var x = new Expander
        {
            Header = header,
            Content = content,
            IsExpanded = _advanced,
            HorizontalAlignment = HorizontalAlignment.Stretch,
            HorizontalContentAlignment = HorizontalAlignment.Stretch,
        };
        AutomationProperties.SetAutomationId(x, id);
        x.Expanding += (_, _) => _advanced = true;
        x.Collapsed += (_, _) => _advanced = false;
        return x;
    }

    private static StackPanel ServerFields(string label, ServerCfg cfg, string id, string placeholder)
    {
        var host = new TextBox { Text = cfg.Host, PlaceholderText = placeholder, IsSpellCheckEnabled = false, MinWidth = 180 };
        AutomationProperties.SetName(host, Loc.Format("AddMailbox_ServerHost", label));
        AutomationProperties.SetAutomationId(host, id + "-host");
        host.TextChanged += (_, _) => cfg.Host = host.Text;
        var port = new NumberBox { Value = cfg.Port, Minimum = 1, Maximum = 65535, Width = 96, SpinButtonPlacementMode = NumberBoxSpinButtonPlacementMode.Hidden };
        AutomationProperties.SetName(port, Loc.Format("AddMailbox_ServerPort", label));
        AutomationProperties.SetAutomationId(port, id + "-port");
        port.ValueChanged += (_, e) =>
        {
            if (!double.IsNaN(e.NewValue)) cfg.Port = (int)e.NewValue;
        };
        var security = SettingsUi.Choice([("tls", "TLS"), ("starttls", "STARTTLS"), ("none", Loc.Get("AddMailbox_SecurityNone"))], cfg.Security, v => cfg.Security = v, Loc.Format("AddMailbox_ServerSecurity", label), id + "-security", 120);
        var g = new Grid { ColumnSpacing = 8 };
        g.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        g.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        g.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        g.Children.Add(host);
        Grid.SetColumn(port, 1);
        g.Children.Add(port);
        Grid.SetColumn(security, 2);
        g.Children.Add(security);
        return SettingsKit.Field(label, g);
    }

    private void RenderToken(StackPanel root, Discover d)
    {
        if (!string.IsNullOrEmpty(d.Help)) root.Children.Add(SettingsUi.Caption(d.Help));
        if (d.AppPasswordUrl is { Length: > 0 } url)
        {
            var b = SettingsUi.Button(Loc.Get("AddMailbox_CreateToken"), () => _ctx.OpenUrl(url), glyph: Glyphs.OpenInNew, id: "add-mailbox-create-token");
            b.HorizontalAlignment = HorizontalAlignment.Left;
            root.Children.Add(b);
        }
        var token = new TextBox { Text = _token, FontFamily = new Microsoft.UI.Xaml.Media.FontFamily("Cascadia Mono, Consolas"), IsSpellCheckEnabled = false };
        AutomationProperties.SetName(token, Loc.Get("AddMailbox_ApiToken"));
        AutomationProperties.SetAutomationId(token, "add-mailbox-token");
        token.TextChanged += (_, _) =>
        {
            _token = token.Text;
            UpdateButtons();
        };
        Enter(token, () =>
        {
            if (!_busy && _token.Trim().Length > 0) _ = SubmitTokenAsync(d);
        });
        root.Children.Add(SettingsKit.Field(Loc.Get("AddMailbox_ApiToken"), token));
        _focus = token;
        var session = new TextBox { Text = _sessionUrl, IsSpellCheckEnabled = false };
        AutomationProperties.SetName(session, Loc.Get("AddMailbox_ServerAddressJmap"));
        AutomationProperties.SetAutomationId(session, "add-mailbox-session-url");
        session.TextChanged += (_, _) => _sessionUrl = session.Text;
        root.Children.Add(Advanced(Loc.Get("AddMailbox_ServerAddress"), SettingsKit.Field(Loc.Get("AddMailbox_ServerAddressJmap"), session), "add-mailbox-server-address"));
        if (_busy) root.Children.Add(SettingsUi.Spinner(18));
    }

    /// <summary>The new mailbox and how far its download is (web: SyncProgress); follows the change feed.</summary>
    private void RenderDone(StackPanel root)
    {
        var mb = (_doneId is null ? null : _ctx.State.Mailbox(_doneId)) ?? _doneMailbox;
        var pct = (int)Math.Round((mb?.Backfill.Progress ?? 0) * 100);
        var done = mb is not null && (mb.Backfill.Done || mb.Status == "live");
        var check = SettingsUi.Icon(Glyphs.Check, 22);
        check.Foreground = SettingsUi.Res("SystemFillColorSuccessBrush");
        check.HorizontalAlignment = HorizontalAlignment.Center;
        check.VerticalAlignment = VerticalAlignment.Center;
        var circle = new Border
        {
            Width = 52,
            Height = 52,
            CornerRadius = new CornerRadius(26),
            Background = SettingsUi.Res("SystemFillColorSuccessBackgroundBrush"),
            HorizontalAlignment = HorizontalAlignment.Center,
            Child = check,
        };
        root.Children.Add(circle);
        var title = SettingsUi.Text(Loc.Format("AddMailbox_IsConnected", mb?.Email ?? ""), "SubtitleTextBlockStyle");
        title.TextAlignment = TextAlignment.Center;
        title.HorizontalAlignment = HorizontalAlignment.Center;
        root.Children.Add(title);
        var hint = SettingsUi.Caption(done ? Loc.Get("AddMailbox_AllCaughtUp") : Loc.Get("AddMailbox_Downloading"));
        hint.TextAlignment = TextAlignment.Center;
        hint.HorizontalAlignment = HorizontalAlignment.Center;
        root.Children.Add(hint);
        var bar = new ProgressBar { Minimum = 0, Maximum = 100, Value = done ? 100 : pct, Height = 6 };
        if (SettingsValidation.HexColor(mb?.Color) is not null) bar.Foreground = SettingsUi.BrushOf(mb!.Color);
        AutomationProperties.SetName(bar, Loc.Get("AddMailbox_DownloadProgress"));
        AutomationProperties.SetAutomationId(bar, "add-mailbox-progress");
        root.Children.Add(bar);
        var status = SettingsUi.Caption(done ? Loc.Get("AddMailbox_UpToDate") : Loc.Format("AddMailbox_PercentDownloaded", pct));
        status.HorizontalAlignment = HorizontalAlignment.Center;
        AutomationProperties.SetLiveSetting(status, Microsoft.UI.Xaml.Automation.Peers.AutomationLiveSetting.Polite);
        root.Children.Add(status);
    }
}
