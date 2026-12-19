namespace Postern.App.Services;

/// <summary>What the Hub offers (HubInfo.capabilities), plus --dev-capability in Debug builds.</summary>
public static class AppCaps
{
    public static IEnumerable<string> Of(AppSession s)
    {
        IEnumerable<string> caps = s.State.Hub?.Capabilities ?? [];
#if DEBUG
        caps = caps.Concat(DevOptions.ExtraCapabilities);
#endif
        return caps;
    }

    public static bool Has(this AppSession s, string capability) => Of(s).Contains(capability);

    /// <summary>Opens a page in the default browser; false when Windows could not.</summary>
    public static bool OpenInBrowser(string url)
    {
        try
        {
            System.Diagnostics.Process.Start(new System.Diagnostics.ProcessStartInfo(url) { UseShellExecute = true });
            return true;
        }
        catch (Exception e)
        {
            Log.Info("open in browser: " + e.Message);
            return false;
        }
    }
}
