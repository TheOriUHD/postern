using Postern.Core.Api;
using Postern.Core.Auth;
using Postern.Core.Localization;

namespace Postern.App.Services;

/// <summary>
/// The Postern+ sign-in waiting for the browser. The browser ends at postern://plus-callback?…,
/// which Windows runs as "Postern.exe postern://plus-callback?…" (Services/Desktop/Registration.cs);
/// a second Postern hands that to this one (Program.cs), and the activation lands in
/// <see cref="Deliver"/>. One sign-in at a time; starting another cancels the earlier one.
/// </summary>
public static class PlusConnect
{
    private static readonly HttpClient HubHttp = new(new SocketsHttpHandler { AllowAutoRedirect = false }) { Timeout = TimeSpan.FromSeconds(20) };
    private static PlusConnectFlow? _current;

    /// <summary>A new sign-in with this computer's device key, in the app's language.</summary>
    public static PlusConnectFlow Start()
    {
        _current?.Cancel();
        var deviceName = string.IsNullOrWhiteSpace(Environment.MachineName) ? "Windows" : Environment.MachineName.Trim();
        var flow = new PlusConnectFlow(PlusSignIn.Portal(), KeyStore.Device(), deviceName, Localizer.PlusLang, new HubClient(HubHttp));
        _current = flow;
        Log.Info($"postern+: sign-in started at {flow.Portal}");
        return flow;
    }

    /// <summary>The sign-in is over (whatever the outcome): forget it.</summary>
    public static void Finished(PlusConnectFlow flow)
    {
        if (ReferenceEquals(_current, flow)) _current = null;
        flow.Dispose();
    }

    /// <summary>A postern://plus-callback from a (redirected) start. False when no sign-in was waiting for it.</summary>
    public static bool Deliver(string url)
    {
        var flow = _current;
        if (flow is not null && flow.Deliver(url))
        {
            Log.Info("postern+: the browser answered");
            return true;
        }
        Log.Info("postern+: a sign-in answer arrived, but no sign-in is waiting");
        return false;
    }

    /// <summary>Opens a page in the default browser.</summary>
    public static async Task OpenInBrowserAsync(Uri url)
    {
        if (!await Windows.System.Launcher.LaunchUriAsync(url))
            throw new InvalidOperationException(Postern.Core.Localization.Loc.Get("PlusConnect_NoBrowser"));
    }
}
