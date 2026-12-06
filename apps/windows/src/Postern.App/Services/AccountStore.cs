using System.Security.Cryptography;
using System.Text;
using System.Text.Json;
using System.Text.Json.Serialization;

namespace Postern.App.Services;

/// <summary>The Hub this computer is signed in to.</summary>
public sealed record Account(Uri Hub, string HubName, string Token, Dictionary<string, string>? EdgeHeaders, int EnginePort);

/// <summary>
/// Keeps the account in %LOCALAPPDATA%\Postern\account.json. The device token and the
/// gateway headers are encrypted with DPAPI for the current Windows user, so another
/// user of this computer (or a copy of the file) cannot use them.
/// </summary>
public static class AccountStore
{
    private static readonly byte[] Entropy = Encoding.UTF8.GetBytes("app.postern.windows.account.v1");

    public static Account? Load()
    {
        try
        {
            if (!File.Exists(AppPaths.Account)) return null;
            var f = JsonSerializer.Deserialize(File.ReadAllText(AppPaths.Account), StoreJson.Default.AccountFile);
            if (f is null || string.IsNullOrEmpty(f.Hub) || string.IsNullOrEmpty(f.Token)) return null;
            var token = Unprotect(f.Token);
            var edgeJson = string.IsNullOrEmpty(f.EdgeHeaders) ? null : Unprotect(f.EdgeHeaders);
            var edge = edgeJson is null ? null : JsonSerializer.Deserialize(edgeJson, StoreJson.Default.DictionaryStringString);
            return new Account(new Uri(f.Hub), f.HubName ?? "", token, edge, f.EnginePort);
        }
        catch (Exception e) when (e is IOException or JsonException or CryptographicException or UriFormatException or FormatException)
        {
            Log.Info("account: could not read the saved sign-in: " + e.GetType().Name);
            return null;
        }
    }

    public static void Save(Account a)
    {
        Directory.CreateDirectory(AppPaths.Root);
        var f = new AccountFile
        {
            Hub = a.Hub.GetLeftPart(UriPartial.Authority),
            HubName = a.HubName,
            Token = Protect(a.Token),
            EdgeHeaders = a.EdgeHeaders is { Count: > 0 } ? Protect(JsonSerializer.Serialize(a.EdgeHeaders, StoreJson.Default.DictionaryStringString)) : null,
            EnginePort = a.EnginePort,
        };
        var tmp = AppPaths.Account + ".tmp";
        File.WriteAllText(tmp, JsonSerializer.Serialize(f, StoreJson.Default.AccountFile));
        File.Move(tmp, AppPaths.Account, true);
    }

    public static void Delete()
    {
        try
        {
            File.Delete(AppPaths.Account);
        }
        catch (IOException)
        {
        }
    }

    private static string Protect(string s) =>
        Convert.ToBase64String(ProtectedData.Protect(Encoding.UTF8.GetBytes(s), Entropy, DataProtectionScope.CurrentUser));

    private static string Unprotect(string s) =>
        Encoding.UTF8.GetString(ProtectedData.Unprotect(Convert.FromBase64String(s), Entropy, DataProtectionScope.CurrentUser));
}

public sealed record AccountFile
{
    public string Hub { get; init; } = "";
    public string? HubName { get; init; }
    /// <summary>DPAPI-protected, base64.</summary>
    public string Token { get; init; } = "";
    /// <summary>DPAPI-protected JSON, base64.</summary>
    public string? EdgeHeaders { get; init; }
    public int EnginePort { get; init; }
}

[JsonSourceGenerationOptions(JsonSerializerDefaults.Web, WriteIndented = true)]
[JsonSerializable(typeof(AccountFile))]
[JsonSerializable(typeof(Dictionary<string, string>))]
internal sealed partial class StoreJson : JsonSerializerContext;
