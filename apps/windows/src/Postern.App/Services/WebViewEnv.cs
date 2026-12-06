using Microsoft.Web.WebView2.Core;

namespace Postern.App.Services;

/// <summary>
/// The WebView2 environment for the compose editor and the conversation window: the same data
/// folder and options as the reading pane and the settings editor (WebView2 allows one set of
/// options per data folder and process, so these must stay identical).
/// </summary>
public static class WebViewEnv
{
    private static Task<CoreWebView2Environment>? _env;

    public static Task<CoreWebView2Environment> GetAsync() => _env ??= CreateAsync();

    private static Task<CoreWebView2Environment> CreateAsync()
    {
        Directory.CreateDirectory(AppPaths.WebViewData);
        var options = new CoreWebView2EnvironmentOptions
        {
            AdditionalBrowserArguments = "--disable-background-networking --disable-sync --disable-features=msSmartScreenProtection",
        };
        return CoreWebView2Environment.CreateWithOptionsAsync(null, AppPaths.WebViewData, options).AsTask();
    }
}
