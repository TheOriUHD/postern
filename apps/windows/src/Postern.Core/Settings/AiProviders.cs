namespace Postern.Core.Settings;

/// <summary>
/// The three choices of the AI provider list. "OpenAI" is the Hub's "openai-compatible" provider
/// with OpenAI's address, which the form then keeps to itself.
/// </summary>
public static class AiProviders
{
    public const string Anthropic = "anthropic", OpenAi = "openai", Other = "openai-compatible";
    public const string OpenAiBaseUrl = "https://api.openai.com";

    /// <summary>Which choice a saved config is.</summary>
    public static string Choice(string? provider, string? baseUrl) =>
        provider != Other ? Anthropic : IsOpenAiUrl(baseUrl) ? OpenAi : Other;

    private static bool IsOpenAiUrl(string? url)
    {
        var u = (url ?? "").Trim().TrimEnd('/');
        return u.Equals(OpenAiBaseUrl, StringComparison.OrdinalIgnoreCase) || u.Equals(OpenAiBaseUrl + "/v1", StringComparison.OrdinalIgnoreCase);
    }

    /// <summary>The provider and address to save for a choice (null address: none is sent).</summary>
    public static (string Provider, string? BaseUrl) Values(string choice, string typedUrl) => choice switch
    {
        OpenAi => (Other, OpenAiBaseUrl),
        // OpenAI's own address left over from that choice is not an "other" server.
        Other => (Other, typedUrl.Trim().Length == 0 || IsOpenAiUrl(typedUrl) ? null : typedUrl.Trim()),
        _ => (Anthropic, null),
    };
}
