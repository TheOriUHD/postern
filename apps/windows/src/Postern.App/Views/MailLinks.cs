using Postern.App.Services;
using Postern.Core.Compose;
using Postern.Core.Rendering;

namespace Postern.App.Views;

/// <summary>A link clicked in a message: web pages open in the browser, mailto: links in Postern's own composer (not the default mail app).</summary>
internal static class MailLinks
{
    public static void Open(AppSession session, string uri)
    {
        if (!MailDocument.IsExternalLink(uri)) return;
        if (uri.StartsWith("mailto:", StringComparison.OrdinalIgnoreCase) && Addresses.ParseMailto(uri) is { } parts)
        {
            ComposeWindow.Open(session, new ComposeRequest("mailto", Mailto: parts));
            return;
        }
        // The same cleaning as the Hub does in HTML mail, for links it couldn't see (plain text, linkified).
        if (session.SettingBool("stripLinkTracking", true)) uri = LinkTracking.Strip(uri);
        _ = Windows.System.Launcher.LaunchUriAsync(new Uri(uri));
    }
}
