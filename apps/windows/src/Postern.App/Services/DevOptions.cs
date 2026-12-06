namespace Postern.App.Services;

/// <summary>
/// Developer switches (Debug builds only; a Release build ignores them):
///   --dev-hub URL --dev-token-file PATH   sign in with a device token for a local dev Hub
///                                          (test account), skipping the browser sign-in
///   --smoke-seconds N                      log what the window shows, then quit after N seconds
///                                          (exit code 0 when mail was shown, 1 otherwise)
///   --open TARGET                          open a surface at start, for UI tests and screenshots:
///                                          settings[:section], compose, palette
///   --theme light|dark                     force the app theme
///   --dev-engine-file PATH                 write the local engine's address and local token there
///                                          when it is ready (UI tests read the app's own state)
/// Debug builds also honour POSTERN_APP_DATA (see AppPaths).
/// Used to check the app over SSH on the Windows build machine, where nobody can click.
/// </summary>
public sealed record DevOptions(Uri? Hub, string? TokenFile, int SmokeSeconds, string? Open = null, string? Theme = null)
{
    public static DevOptions None { get; } = new(null, null, 0);

    public bool IsSmoke => SmokeSeconds > 0;

    /// <summary>--dev-engine-file (Debug): where to write {"url","token"} of the running engine.</summary>
    public static string? EngineFile { get; private set; }

    public static DevOptions Parse(string[] args)
    {
#if DEBUG
        Uri? hub = null;
        string? tokenFile = null;
        var smoke = 0;
        string? open = null, theme = null;
        for (var i = 1; i < args.Length - 1; i++)
        {
            switch (args[i])
            {
                case "--dev-hub":
                    hub = Postern.Core.Auth.HubAddress.Normalize(args[++i]);
                    break;
                case "--dev-token-file":
                    tokenFile = args[++i];
                    break;
                case "--open":
                    open = args[++i];
                    break;
                case "--theme":
                    theme = args[++i];
                    break;
                case "--dev-engine-file":
                    EngineFile = args[++i];
                    break;
                case "--smoke-seconds":
                    int.TryParse(args[++i], out smoke);
                    break;
            }
        }
        return new DevOptions(hub, tokenFile, smoke, open, theme);
#else
        return None;
#endif
    }
}
