using System.Security.Cryptography;
using System.Text;
using Postern.Core.Auth;

namespace Postern.App.Services;

/// <summary>
/// Zero-access keys (docs/dev/ZERO-ACCESS.md): this computer's device key (P-256, PKCS#8) and the
/// account key K, each in its own file in %LOCALAPPDATA%\Postern, encrypted with DPAPI for the
/// current Windows user like the device token (<see cref="AccountStore"/>). Signing out deletes
/// both; the next sign-in makes a new device key.
/// </summary>
public static class KeyStore
{
    private static readonly byte[] DeviceEntropy = Encoding.UTF8.GetBytes("app.postern.windows.device-key.v1");
    private static readonly byte[] AccountEntropy = Encoding.UTF8.GetBytes("app.postern.windows.account-key.v1");
    private static readonly byte[] CacheEntropy = Encoding.UTF8.GetBytes("app.postern.windows.cache-key.v1");
    private static readonly object Gate = new();
    private static DeviceKey? _device;

    private static string DevicePath => Path.Combine(AppPaths.Root, "device-key.bin");
    private static string AccountKeyPath => Path.Combine(AppPaths.Root, "account-key.bin");
    private static string CacheKeyPath => Path.Combine(AppPaths.Root, "cache-key.bin");

    /// <summary>This computer's device key: the saved one, or a new one (saved) when there is none or it can't be read.</summary>
    public static DeviceKey Device()
    {
        lock (Gate)
        {
            if (_device is not null) return _device;
            var raw = Read(DevicePath, DeviceEntropy);
            if (raw is not null)
            {
                try
                {
                    return _device = DeviceKey.Import(raw);
                }
                catch (CryptographicException e)
                {
                    Log.Info("keys: the saved device key is unusable, making a new one: " + e.GetType().Name);
                }
                finally
                {
                    CryptographicOperations.ZeroMemory(raw);
                }
            }
            var key = DeviceKey.Create();
            var pkcs8 = key.ExportPrivateKey();
            try
            {
                Write(DevicePath, pkcs8, DeviceEntropy);
            }
            catch (Exception e) when (e is IOException or UnauthorizedAccessException or CryptographicException)
            {
                // Still usable for this run; the Hub gets the new public key at the next registration.
                Log.Info("keys: could not save the device key: " + e.GetType().Name);
            }
            finally
            {
                CryptographicOperations.ZeroMemory(pkcs8);
            }
            return _device = key;
        }
    }

    /// <summary>The account key K, or null when this computer has none.</summary>
    public static byte[]? AccountKey()
    {
        lock (Gate)
        {
            var k = Read(AccountKeyPath, AccountEntropy);
            return k is { Length: 32 } ? k : null;
        }
    }

    public static void SetAccountKey(byte[] k)
    {
        if (k.Length != 32) throw new ArgumentException("an account key is 32 bytes", nameof(k));
        lock (Gate)
        {
            try
            {
                Write(AccountKeyPath, k, AccountEntropy);
            }
            catch (Exception e) when (e is IOException or UnauthorizedAccessException or CryptographicException)
            {
                Log.Info("keys: could not save the account key: " + e.GetType().Name);
            }
        }
    }

    /// <summary>
    /// The keys for the engine's copy of the mail index (Settings › Security › "Encrypt mail on
    /// this computer"): on, the saved key (made the first time); off, no key, with the saved one
    /// as the one it may still be under. The key itself is kept with DPAPI like the others.
    /// </summary>
    public static Postern.Core.Engine.CacheKeys CacheKeys(bool encrypt)
    {
        lock (Gate)
        {
            var k = Read(CacheKeyPath, CacheEntropy) is { Length: 32 } saved ? saved : null;
            if (!encrypt) return new(null, k is null ? [] : [k]);
            if (k is null)
            {
                k = RandomNumberGenerator.GetBytes(32);
                try
                {
                    Write(CacheKeyPath, k, CacheEntropy);
                }
                catch (Exception e) when (e is IOException or UnauthorizedAccessException or CryptographicException)
                {
                    // Without a saved key the next start couldn't read the copy: keep it plain.
                    Log.Info("keys: could not save the cache key, the mail index stays unencrypted: " + e.GetType().Name);
                    return new(null, []);
                }
            }
            return new(k, []);
        }
    }

    public static void DeleteAccountKey()
    {
        lock (Gate) TryDelete(AccountKeyPath);
    }

    /// <summary>Signed out: both keys go.</summary>
    public static void DeleteAll()
    {
        lock (Gate)
        {
            _device?.Dispose();
            _device = null;
            TryDelete(DevicePath);
            TryDelete(AccountKeyPath);
            TryDelete(CacheKeyPath);
        }
    }

    private static byte[]? Read(string path, byte[] entropy)
    {
        try
        {
            if (!File.Exists(path)) return null;
            return ProtectedData.Unprotect(File.ReadAllBytes(path), entropy, DataProtectionScope.CurrentUser);
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException or CryptographicException)
        {
            Log.Info($"keys: could not read {Path.GetFileName(path)}: {e.GetType().Name}");
            return null;
        }
    }

    private static void Write(string path, byte[] data, byte[] entropy)
    {
        Directory.CreateDirectory(AppPaths.Root);
        var tmp = path + ".tmp";
        File.WriteAllBytes(tmp, ProtectedData.Protect(data, entropy, DataProtectionScope.CurrentUser));
        File.Move(tmp, path, true);
    }

    private static void TryDelete(string path)
    {
        try
        {
            File.Delete(path);
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            Log.Info($"keys: could not delete {Path.GetFileName(path)}: {e.GetType().Name}");
        }
    }
}
