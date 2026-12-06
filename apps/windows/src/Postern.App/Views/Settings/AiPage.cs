using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Postern.Core.Settings;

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

    public AiPage(SettingsContext ctx) : base(ctx)
    {
        _page = NewPage("AI assist", "Optional. You bring your own key. Your Hub talks to the AI service, and nothing is sent unless you press Summarize or Draft with AI.");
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
            s.Children.Add(SettingsUi.Card("AI assist isn't turned on for your Hub", "A Hub admin can turn it on.", glyph: Glyphs.Sparkle, id: "ai-unavailable"));
            return;
        }

        var top = SettingsUi.Section(_page.Body, null, id: "ai-section");
        top.Children.Add(SettingsUi.Card("Show AI buttons", "Adds Summarize to conversations and Draft with AI to replies.",
            _live.Switch(() => Ctx.ABool("aiEnabled"), v => _ = Ctx.SetAccountAsync("aiEnabled", v), "Show AI buttons", "ai-enabled"),
            Glyphs.Sparkle, "ai-enabled-card"));

        var service = SettingsUi.Section(_page.Body, "AI service", id: "ai-section-service");
        _config = new Loader<JsonObject>(Ctx, "the AI settings",
            async () => await Ctx.Api.GetJsonAsync("/api/v1/ai/config") as JsonObject ?? new JsonObject(),
            Form, notAvailable: "AI assist");
        _config.Arrived += c =>
        {
            Take(c);
            _config.Render();
        };
        service.Children.Add(_config.View);
        _config.Reload();
    }

    private void Take(JsonObject c)
    {
        _provider = RuleModel.Str(c, "provider") is { Length: > 0 } p ? p : "anthropic";
        _model = RuleModel.Str(c, "model");
        _baseUrl = RuleModel.Str(c, "baseUrl");
    }

    private UIElement Form(JsonObject cfg)
    {
        var hasKey = RuleModel.Bool(cfg, "hasKey", false);
        var sp = new StackPanel { Spacing = 4 };

        var provider = SettingsUi.Choice([("anthropic", "Anthropic"), ("openai-compatible", "OpenAI-compatible or local")], _provider, v => { }, "Provider", "ai-provider", 240);

        var modelDesc = SettingsUi.Caption("");
        var model = new TextBox { Text = _model, Width = 280, IsSpellCheckEnabled = false };
        SettingsUi.WithId(model, "ai-model", "Model");
        model.TextChanged += (s, e) => _model = model.Text;

        var url = new TextBox { Text = _baseUrl, Width = 280, IsSpellCheckEnabled = false, InputScope = new Microsoft.UI.Xaml.Input.InputScope { Names = { new Microsoft.UI.Xaml.Input.InputScopeName(Microsoft.UI.Xaml.Input.InputScopeNameValue.Url) } } };
        SettingsUi.WithId(url, "ai-url", "Web address");
        url.TextChanged += (s, e) => _baseUrl = url.Text;
        var urlCard = SettingsUi.Card("Web address", "For example http://ollama.local:11434/v1", url, Glyphs.Globe, "ai-url-card");

        var key = new PasswordBox { Password = _apiKey, Width = 280, PlaceholderText = hasKey ? "••••••••" : "", FontFamily = new Microsoft.UI.Xaml.Media.FontFamily("Cascadia Mono, Consolas") };
        SettingsUi.WithId(key, "ai-key", "API key");
        key.PasswordChanged += (s, e) => _apiKey = key.Password;

        void Sync()
        {
            modelDesc.Text = _provider == "anthropic"
                ? "For example claude-haiku-5-5 for summaries, claude-sonnet-5-5 for drafting."
                : "The model name your service expects.";
            urlCard.Visibility = _provider == "openai-compatible" ? Visibility.Visible : Visibility.Collapsed;
        }
        provider.SelectionChanged += (s, e) =>
        {
            if (provider.SelectedIndex < 0) return;
            _provider = provider.SelectedIndex == 0 ? "anthropic" : "openai-compatible";
            Sync();
        };
        Sync();

        var save = SettingsUi.AsyncButton("Save", Save, ButtonKind.Accent, id: "ai-save");
        void Submit()
        {
            if (!_busy && save.IsEnabled) _ = SaveFromEnter(save);
        }
        SettingsUi.OnEnter(model, Submit);
        SettingsUi.OnEnter(url, Submit);
        SettingsUi.OnEnter(key, Submit);

        sp.Children.Add(SettingsUi.Card("Provider", null, provider, Glyphs.Cloud, "ai-provider-card"));
        sp.Children.Add(SettingsUi.Card("Model", modelDesc, model, Glyphs.Sparkle, "ai-model-card"));
        sp.Children.Add(urlCard);
        sp.Children.Add(SettingsUi.Card("API key",
            hasKey ? "A key is saved on your Hub. Enter a new one to replace it." : "Saved on your Hub, encrypted.",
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
            var body = new JsonObject { ["provider"] = _provider };
            if (_model.Length > 0) body["model"] = _model;
            if (_baseUrl.Length > 0) body["baseUrl"] = _baseUrl;
            if (_apiKey.Length > 0) body["apiKey"] = _apiKey;
            var c = await Ctx.Api.SendJsonAsync(HttpMethod.Put, "/api/v1/ai/config", body) as JsonObject ?? new JsonObject();
            _apiKey = "";
            Take(c);
            _config.SetData(c);
            Ctx.Saved("AI settings saved");
        }
        catch (Exception e)
        {
            Ctx.Toast($"The AI settings weren't saved. {SettingsText.ErrorText(e)}", error: true);
        }
        finally
        {
            _busy = false;
        }
    }
}
