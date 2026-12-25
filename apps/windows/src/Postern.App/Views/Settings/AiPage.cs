using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Postern.Core.Settings;
using Postern.Core.Localization;

namespace Postern.App.Views.Settings;

/// <summary>
/// Settings → AI assist (web: General.tsx AiSettings): the "Show AI buttons" switch (account
/// setting) and the AI service your Hub talks to (GET/PUT /ai/config; the key is write-only).
/// </summary>
public sealed class AiPage : SettingsPage
{
    private readonly LiveSettings _live = new();
    private readonly PageBuilder _page;
    private bool _built;
    private Loader<JsonObject>? _config;

    // The form (web: useState provider/model/baseUrl/apiKey), kept across re-renders.
    private string _provider = "anthropic";
    private string _model = "";
    private string _baseUrl = "";
    private string _apiKey = "";
    private bool _busy;
    private ComboBox? _screening;
    private bool _providerReady;

    public AiPage(SettingsContext ctx) : base(ctx)
    {
        _page = NewPage(Loc.Get("Ai_Title"), Loc.Get(ctx.Has("aiScreening") ? "Ai_DescriptionScreening" : "Ai_Description"));
        Hook(() => Ctx.SettingsChanged += OnSettings, () => Ctx.SettingsChanged -= OnSettings);
        if (Ctx.SettingsLoaded) Build();
        else _page.Body.Children.Add(SettingsUi.Spinner());
    }

    private void OnSettings()
    {
        if (!_built)
        {
            if (Ctx.SettingsLoaded) Build();
            return;
        }
        _live.Refresh();
    }

    private void Build()
    {
        _built = true;
        _page.Body.Children.Clear();
        if (!Ctx.Has("ai"))
        {
            var s = SettingsUi.Section(_page.Body, null, id: "ai-section");
            s.Children.Add(SettingsUi.Card(Loc.Get("Ai_UnavailableTitle"), Loc.Get("Ai_UnavailableDescription"), glyph: Glyphs.Sparkle, id: "ai-unavailable"));
            return;
        }

        var top = SettingsUi.Section(_page.Body, null, id: "ai-section");
        top.Children.Add(SettingsUi.Card(Loc.Get("Ai_ShowButtons"), Loc.Get("Ai_ShowButtonsDescription"),
            _live.Switch(() => Ctx.ABool("aiEnabled"), v => _ = Ctx.SetAccountAsync("aiEnabled", v), Loc.Get("Ai_ShowButtons"), "ai-enabled"),
            Glyphs.Sparkle, "ai-enabled-card"));

        var service = SettingsUi.Section(_page.Body, Loc.Get("Ai_Service"), id: "ai-section-service");
        _config = new Loader<JsonObject>(Ctx, Loc.Get("Ai_LoadSettings"),
            async () => await Ctx.Api.GetJsonAsync("/api/v1/ai/config") as JsonObject ?? new JsonObject(),
            Form, notAvailable: Loc.Get("Ai_Title"));
        _config.Arrived += c =>
        {
            Take(c);
            _config.Render();
        };
        service.Children.Add(_config.View);
        _config.Reload();

        // Off by default; only with a provider the Hub can reach.
        if (!Ctx.Has("aiScreening")) return;
        var screening = SettingsUi.Section(_page.Body, null, id: "ai-section-screening");
        _screening = _live.Choice([("off", Loc.Get("Ai_ScreeningOff")), ("rate", Loc.Get("Ai_ScreeningRate")), ("spam", Loc.Get("Ai_ScreeningSpam"))],
            () => Ctx.A("aiScreening", "off"), v => _ = Ctx.SetAccountAsync("aiScreening", v), Loc.Get("Ai_Screening"), "ai-screening");
        _screening.Width = 340;
        // The config may already have arrived.
        _screening.IsEnabled = _providerReady;
        screening.Children.Add(SettingsUi.Card(Loc.Get("Ai_Screening"), Loc.Get("Ai_ScreeningDescription"), _screening, Glyphs.Sparkle, "ai-screening-card"));
    }

    private void Take(JsonObject c)
    {
        _model = RuleModel.Str(c, "model");
        _baseUrl = RuleModel.Str(c, "baseUrl");
        _provider = AiProviders.Choice(RuleModel.Str(c, "provider"), _baseUrl);
        // OpenAI's address is implied by the choice and never shown.
        if (_provider == AiProviders.OpenAi) _baseUrl = "";
        _providerReady = Postern.Core.Api.PosternApiClient.AiConfigured(c);
        if (_screening is not null) _screening.IsEnabled = _providerReady;
    }

    private UIElement Form(JsonObject cfg)
    {
        var hasKey = RuleModel.Bool(cfg, "hasKey", false);
        var sp = new StackPanel { Spacing = 4 };

        var provider = SettingsUi.Choice([(AiProviders.Anthropic, "Anthropic"), (AiProviders.OpenAi, "OpenAI"), (AiProviders.Other, Loc.Get("Ai_ProviderOther"))], _provider, v => { }, Loc.Get("Ai_Provider"), "ai-provider", 260);

        var modelDesc = SettingsUi.Caption("");
        var model = new TextBox { Text = _model, Width = 280, IsSpellCheckEnabled = false };
        SettingsUi.WithId(model, "ai-model", Loc.Get("Ai_Model"));
        model.TextChanged += (s, e) => _model = model.Text;

        var url = new TextBox { Text = _baseUrl, Width = 280, IsSpellCheckEnabled = false, InputScope = new Microsoft.UI.Xaml.Input.InputScope { Names = { new Microsoft.UI.Xaml.Input.InputScopeName(Microsoft.UI.Xaml.Input.InputScopeNameValue.Url) } } };
        SettingsUi.WithId(url, "ai-url", Loc.Get("Ai_WebAddress"));
        url.TextChanged += (s, e) => _baseUrl = url.Text;
        var urlCard = SettingsUi.Card(Loc.Get("Ai_WebAddress"), Loc.Get("Ai_WebAddressHint"), url, Glyphs.Globe, "ai-url-card");

        var key = new PasswordBox { Password = _apiKey, Width = 280, PlaceholderText = hasKey ? "••••••••" : "", FontFamily = new Microsoft.UI.Xaml.Media.FontFamily("Cascadia Mono, Consolas") };
        SettingsUi.WithId(key, "ai-key", Loc.Get("Ai_ApiKey"));
        key.PasswordChanged += (s, e) => _apiKey = key.Password;

        void Sync()
        {
            modelDesc.Text = _provider == AiProviders.Anthropic
                ? Loc.Get("Ai_ModelHintAnthropic")
                : Loc.Get("Ai_ModelHintOther");
            model.PlaceholderText = _provider == AiProviders.Anthropic ? Loc.Get("Ai_ModelAutomatic") : _provider == AiProviders.OpenAi ? "" : "llama3.1";
            urlCard.Visibility = _provider == AiProviders.Other ? Visibility.Visible : Visibility.Collapsed;
        }
        provider.SelectionChanged += (s, e) =>
        {
            if (provider.SelectedIndex < 0) return;
            _provider = provider.SelectedIndex switch { 0 => AiProviders.Anthropic, 1 => AiProviders.OpenAi, _ => AiProviders.Other };
            Sync();
        };
        Sync();

        var save = SettingsUi.AsyncButton(Loc.Get("Ai_Save"), Save, ButtonKind.Accent, id: "ai-save");
        void Submit()
        {
            if (!_busy && save.IsEnabled) _ = SaveFromEnter(save);
        }
        SettingsUi.OnEnter(model, Submit);
        SettingsUi.OnEnter(url, Submit);
        SettingsUi.OnEnter(key, Submit);

        sp.Children.Add(SettingsUi.Card(Loc.Get("Ai_Provider"), null, provider, Glyphs.Cloud, "ai-provider-card"));
        sp.Children.Add(SettingsUi.Card(Loc.Get("Ai_Model"), modelDesc, model, Glyphs.Sparkle, "ai-model-card"));
        sp.Children.Add(urlCard);
        sp.Children.Add(SettingsUi.Card(Loc.Get("Ai_ApiKey"),
            hasKey ? Loc.Get("Ai_KeySaved") : Loc.Get("Ai_KeyHint"),
            key, Glyphs.Key, "ai-key-card"));
        save.HorizontalAlignment = HorizontalAlignment.Right;
        save.Margin = new Thickness(0, 8, 0, 0);
        sp.Children.Add(save);
        return sp;
    }

    /// <summary>Enter in a field saves like the web form's submit, with the button showing it is busy.</summary>
    private async Task SaveFromEnter(Button save)
    {
        save.IsEnabled = false;
        try
        {
            await Save();
        }
        finally
        {
            save.IsEnabled = true;
        }
    }

    private async Task Save()
    {
        if (_busy || _config is null) return;
        _busy = true;
        try
        {
            var (provider, baseUrl) = AiProviders.Values(_provider, _baseUrl);
            var body = new JsonObject { ["provider"] = provider };
            if (_model.Length > 0) body["model"] = _model;
            if (baseUrl is not null) body["baseUrl"] = baseUrl;
            if (_apiKey.Length > 0) body["apiKey"] = _apiKey;
            var c = await Ctx.Api.SendJsonAsync(HttpMethod.Put, "/api/v1/ai/config", body) as JsonObject ?? new JsonObject();
            _apiKey = "";
            Take(c);
            _config.SetData(c);
            Ctx.Saved(Loc.Get("Ai_Saved"));
        }
        catch (Exception e)
        {
            Ctx.Toast(Loc.Format("Ai_NotSaved", SettingsText.ErrorText(e)), error: true);
        }
        finally
        {
            _busy = false;
        }
    }
}
