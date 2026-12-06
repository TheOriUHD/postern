namespace Postern.App.Services;

/// <summary>
/// Developer switches (Debug builds only; a Release build ignores them):
///   --dev-hub URL --dev-token-file PATH   sign in with a device token for a local dev Hub
///                                          (test account), skipping the browser sign-in
///   --smoke-seconds N                      log what the window shows, then quit after N seconds
///                                          (exit code 0 when mail was shown, 1 otherwise)
/// Used to check the app over SSH on the Windows build machine, where nobody can click.
/// </summary>
public sealed record DevOptions(Uri? Hub, string? TokenFile, int SmokeSeconds)
{
    public static DevOptions None { get; } = new(null, null, 0);

    public bool IsSmoke => SmokeSeconds > 0;

    public static DevOptions Parse(string[] args)
    {
#if DEBUG
        Uri? hub = null;
        string? tokenFile = null;
        var smoke = 0;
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
                case "--smoke-seconds":
                    int.TryParse(args[++i], out smoke);
                    break;
            }
        }
        return new DevOptions(hub, tokenFile, smoke);
#else
        return None;
#endif
    }
}
