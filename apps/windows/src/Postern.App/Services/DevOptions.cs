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
///   --lang en|de                           force the app language for this run (see Localizer)
///   --dev-engine-file PATH                 write the local engine's address and local token there
///                                          when it is ready (UI tests read the app's own state)
///   --dev-mailbox-status EMAIL=STATUS[:P]  show a mailbox as STATUS (backfilling, connecting,
///                                          auth_error…) with download progress P (0..1) in the
///                                          list's empty states; repeatable (states devmail can't make)
///   --dev-rule-attention N                 the rule sending queue has N messages that need you
///   --dev-capability NAME                  act as if the Hub listed capability NAME (UI tests: ai)
///   --dev-fake-search 1                    answer top results, Search on server, saved searches
///                                          and the attachment list from the dev Hub's mail
///                                          (DevSearchFake), with their capabilities
///   --dev-fake-scam rows|columns           fake-mail warnings, AI screening and the column layout
///                                          over the dev Hub's mail (DevScamFake); the value is the
///                                          list layout to start with
/// Debug builds also honour POSTERN_APP_DATA (see AppPaths).
/// Used to check the app over SSH on the Windows build machine, where nobody can click.
/// </summary>
public sealed record DevOptions(Uri? Hub, string? TokenFile, int SmokeSeconds, string? Open = null, string? Theme = null)
{
    public static DevOptions None { get; } = new(null, null, 0);

    public bool IsSmoke => SmokeSeconds > 0;

    /// <summary>--dev-engine-file (Debug): where to write {"url","token"} of the running engine.</summary>
    public static string? EngineFile { get; private set; }

    /// <summary>--dev-mailbox-status (Debug): status and progress shown for a mailbox, by address.</summary>
    public static Dictionary<string, (string Status, double Progress)> MailboxStatus { get; } = new(StringComparer.OrdinalIgnoreCase);

    /// <summary>--dev-rule-attention (Debug): the rule queue count to show instead of the Hub's.</summary>
    public static int? RuleAttention { get; private set; }
    /// <summary>
    /// --dev-capability NAME (Debug, repeatable): act as if the Hub listed this capability, so UI
    /// tests can show UI the local dev Hub does not offer (the AI buttons). Requests still go to
    /// the real dev Hub. Always empty in Release builds.
    /// </summary>
    public static IReadOnlySet<string> ExtraCapabilities => Extra;

    /// <summary>--dev-fake-search (Debug): see <see cref="DevSearchFake"/>.</summary>
    public static bool FakeSearch { get; private set; }

    /// <summary>--dev-fake-scam (Debug): see <see cref="DevScamFake"/>; the list layout to start with, or null (off).</summary>
    public static string? FakeScam { get; private set; }

    private static readonly HashSet<string> Extra = [];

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
                case "--dev-capability":
                    Extra.Add(args[++i]);
                    break;
                case "--dev-fake-search":
                    FakeSearch = args[++i] != "0";
                    if (FakeSearch) Extra.UnionWith(["searchTop", "searchServer", "savedSearches", "attachmentList"]);
                    break;
                case "--dev-fake-scam":
                    FakeScam = args[++i] == "columns" ? "columns" : "rows";
                    Extra.UnionWith(["scamCheck", "aiScreening", "listColumns", "ai"]);
                    break;
                case "--smoke-seconds":
                    int.TryParse(args[++i], out smoke);
                    break;
                case "--dev-mailbox-status":
                    var spec = args[++i].Split('=', 2);
                    if (spec.Length == 2)
                    {
                        var st = spec[1].Split(':', 2);
                        var p = st.Length > 1 && double.TryParse(st[1], System.Globalization.NumberStyles.Float, System.Globalization.CultureInfo.InvariantCulture, out var v) ? v : 0;
                        MailboxStatus[spec[0]] = (st[0], p);
                    }
                    break;
                case "--dev-rule-attention":
                    if (int.TryParse(args[++i], out var n)) RuleAttention = n;
                    break;
            }
        }
        return new DevOptions(hub, tokenFile, smoke, open, theme);
#else
        return None;
#endif
    }
}
