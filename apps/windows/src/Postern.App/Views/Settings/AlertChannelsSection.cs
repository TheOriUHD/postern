using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Postern.Core.Settings;
using Postern.Core.Localization;

namespace Postern.App.Views.Settings;

/// <summary>
/// Notifications → Alerts about rules: ntfy, Discord, Gotify (web: RulePages.tsx AlertChannelSettings
/// and ChannelCard). Secrets are write-only: the Hub only says whether one is saved.
/// </summary>
public sealed class AlertChannelsSection : StackPanel
{
    public AlertChannelsSection(SettingsContext ctx)
    {
        Spacing = 28;
        var cards = SettingsUi.Section(this, Loc.Get("Alerts_Title"),
            Loc.Get("Alerts_Description"),
            id: "alerts-channels");
        var load = new Loader<JsonObject>(ctx, Loc.Get("Alerts_LoadSettings"),
            async () => await ctx.Api.GetJsonAsync("/api/v1/alerts/channels") as JsonObject ?? throw new InvalidOperationException(Loc.Get("Alerts_Unexpected")),
            channels =>
            {
                var holder = new ChannelsHolder(channels);
                var sp = new StackPanel { Spacing = 4 };
                foreach (var k in AlertChannelModel.Kinds) sp.Children.Add(new ChannelEditor(ctx, k, holder));
                return sp;
            }, notAvailable: Loc.Get("Alerts_NotAvailable"));
        cards.Children.Add(load.View);
        load.Reload();
    }

    /// <summary>The channels as last saved; each card keeps its own draft (web: ChannelCard's useState).</summary>
    private sealed class ChannelsHolder(JsonObject channels)
    {
        public JsonObject Channels { get; set; } = channels;
    }

    /// <summary>One channel: the switch, and when on, its fields with Send test and Save.</summary>
    private sealed class ChannelEditor : StackPanel
    {
        private readonly SettingsContext _ctx;
        private readonly string _kind;
        private readonly ChannelsHolder _holder;
        private readonly ToggleSwitch _toggle;
        private readonly Border _fields;
        private readonly TextBox? _server;
        private readonly TextBox? _topic;
        private readonly PasswordBox _secret;
        private readonly HyperlinkButton _clear;
        private readonly InfoBar _error;
        private readonly Button _save;
        private readonly Button _test;
        private bool _enabled;
        private bool _clearSecret;
        private bool _busy;
        private bool _quiet;

        public ChannelEditor(SettingsContext ctx, string kind, ChannelsHolder holder)
        {
            _ctx = ctx;
            _kind = kind;
            _holder = holder;
            Spacing = 0;
            var name = AlertChannelModel.Name(kind);
            var saved = AlertChannelModel.Draft(holder.Channels, kind);
            _enabled = saved.Enabled;
            var id = $"alerts-{kind}";

            _toggle = SettingsUi.Toggle(saved.Enabled, OnToggle, Loc.Format("Alerts_SendTo", name), $"{id}-toggle");
            var description = kind switch
            {
                "ntfy" => Loc.Get("Alerts_NtfyDescription"),
                "discord" => Loc.Get("Alerts_DiscordDescription"),
                _ => Loc.Get("Alerts_GotifyDescription"),
            };
            var head = SettingsUi.Card(name, description, _toggle, glyph: kind == "discord" ? Glyphs.People : Glyphs.Bell, id: id);
            Children.Add(head);

            var form = new StackPanel { Spacing = 12 };
            if (kind != "discord")
            {
                _server = new TextBox { Header = Loc.Get("Alerts_Server"), Text = saved.Server, IsSpellCheckEnabled = false, PlaceholderText = kind == "ntfy" ? "https://ntfy.sh" : "https://gotify.example.com" };
                AutomationProperties.SetAutomationId(_server, $"{id}-server");
                _server.TextChanged += (s, e) => Refresh();
                form.Children.Add(_server);
            }
            if (kind == "ntfy")
            {
                _topic = new TextBox { Header = Loc.Get("Alerts_Topic"), Text = saved.Topic, IsSpellCheckEnabled = false, PlaceholderText = "my-mail-alerts" };
                AutomationProperties.SetAutomationId(_topic, $"{id}-topic");
                _topic.TextChanged += (s, e) => Refresh();
                form.Children.Add(_topic);
            }
            _secret = new PasswordBox { Header = kind == "discord" ? Loc.Get("Alerts_WebhookAddress") : kind == "ntfy" ? Loc.Get("Alerts_AccessToken") : Loc.Get("Alerts_AppToken") };
            AutomationProperties.SetAutomationId(_secret, $"{id}-secret");
            _secret.PasswordChanged += (s, e) =>
            {
                if (_secret.Password.Length > 0) _clearSecret = false;
                Refresh();
            };
            form.Children.Add(_secret);
            _clear = SettingsUi.Link(Loc.Get("Alerts_Remove"), () =>
            {
                _clearSecret = true;
                Refresh();
            }, $"{id}-clear");
            form.Children.Add(_clear);

            _error = SettingsUi.Info(null, "", InfoBarSeverity.Error, id: $"{id}-error");
            _error.IsOpen = false;
            form.Children.Add(_error);

            _test = SettingsUi.Button(Loc.Get("Alerts_SendTest"), () => _ = TestAsync(), id: $"{id}-test");
            _save = SettingsUi.Button(Loc.Get("Alerts_Save"), () => _ = SaveAsync(), ButtonKind.Accent, id: $"{id}-save");
            var buttons = SettingsUi.HStack(8, _test, _save);
            buttons.HorizontalAlignment = HorizontalAlignment.Right;
            form.Children.Add(buttons);

            _fields = SettingsUi.CardBorder(form, new Thickness(58, 12, 16, 16));
            _fields.Margin = new Thickness(0, -1, 0, 0);
            Children.Add(_fields);
            Refresh();
        }

        private ChannelDraft Draft() => new(_enabled, _server?.Text ?? "", _topic?.Text ?? "", _secret.Password, _clearSecret);

        private bool SecretSet => AlertChannelModel.SecretConfigured(_holder.Channels, _kind);

        private void Refresh()
        {
            if (_quiet) return;
            var d = Draft();
            var dirty = AlertChannelModel.Dirty(d, AlertChannelModel.Draft(_holder.Channels, _kind));
            _fields.Visibility = _enabled ? Visibility.Visible : Visibility.Collapsed;
            _secret.PlaceholderText = _clearSecret ? Loc.Get("Alerts_WillBeRemoved") : SecretSet ? Loc.Get("Alerts_SavedReplace") : _kind == "discord" ? "https://discord.com/api/webhooks/…" : "";
            _clear.Visibility = SecretSet && d.Secret.Length == 0 && !_clearSecret ? Visibility.Visible : Visibility.Collapsed;
            _save.IsEnabled = !_busy && dirty;
            _test.IsEnabled = !_busy;
        }

        private void OnToggle(bool on)
        {
            _enabled = on;
            Refresh();
            if (!on || SecretSet || _kind == "ntfy") _ = SaveAsync();
        }

        private void ShowError(string? text)
        {
            _error.Message = text ?? "";
            _error.IsOpen = text is not null;
        }

        private async Task<bool> SaveAsync()
        {
            if (_busy) return false;
            _busy = true;
            _save.IsEnabled = false;
            _test.IsEnabled = false;
            ShowError(null);
            try
            {
                var next = await _ctx.Api.SendJsonAsync(HttpMethod.Put, "/api/v1/alerts/channels", AlertChannelModel.Input(_kind, Draft())) as JsonObject;
                if (next is not null) _holder.Channels = next;
                // The card shows what was saved (web: setD(channelDraft(next, kind))).
                var saved = AlertChannelModel.Draft(_holder.Channels, _kind);
                _quiet = true;
                _enabled = saved.Enabled;
                SettingsUi.SetQuietly(_toggle, saved.Enabled);
                if (_server is not null) _server.Text = saved.Server;
                if (_topic is not null) _topic.Text = saved.Topic;
                _secret.Password = "";
                _clearSecret = false;
                _quiet = false;
                _ctx.Saved();
                return true;
            }
            catch (Exception e)
            {
                ShowError(SettingsText.ParseFieldError(e) is { } fe ? fe.Message : SettingsText.ErrorText(e));
                return false;
            }
            finally
            {
                _quiet = false;
                _busy = false;
                Refresh();
            }
        }

        private async Task TestAsync()
        {
            var name = AlertChannelModel.Name(_kind);
            if (_busy) return;
            if (AlertChannelModel.Dirty(Draft(), AlertChannelModel.Draft(_holder.Channels, _kind)) && !await SaveAsync()) return;
            _busy = true;
            Refresh();
            try
            {
                var r = await _ctx.Api.SendJsonAsync(HttpMethod.Post, "/api/v1/alerts/channels/test", new JsonObject { ["channel"] = _kind });
                if (RuleModel.Bool(r, "ok", false)) _ctx.Toast(Loc.Format("Alerts_TestSent", name));
                else _ctx.Toast(Loc.Format("Alerts_TestFailed", RuleModel.Str(r, "error")), error: true);
            }
            catch (Exception e)
            {
                _ctx.Toast(Loc.Format("Alerts_TestFailed", SettingsText.ErrorText(e)), error: true);
            }
            finally
            {
                _busy = false;
                Refresh();
            }
        }
    }
}
