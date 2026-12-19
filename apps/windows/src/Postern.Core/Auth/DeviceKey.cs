using System.Security.Cryptography;
using System.Text;

namespace Postern.Core.Auth;

/// <summary>
/// This computer's P-256 key pair (docs/dev/ZERO-ACCESS.md, "Device keys, sealed pushes and
/// pairing"): the Hub keeps the public half, and the account key K reaches this computer sealed
/// to it at sign-in (the Hub's page) and pairing (the approving device). The same sealed box
/// as hub/internal/zakeys SealTo/OpenSealed and packages/core sealTo/openSealed.
/// </summary>
public sealed class DeviceKey : IDisposable
{
    /// <summary>HKDF info and AES-GCM AAD of a sealed push preview.</summary>
    public const string PurposePush = "postern-push-v1";
    /// <summary>HKDF info and AES-GCM AAD of an account key sealed at sign-in or pairing.</summary>
    public const string PurposePairing = "postern-pairing-v1";

    private const int PointLength = 65; // 0x04 | X (32) | Y (32)
    private const int NonceLength = 12;
    private const int TagLength = 16;

    private readonly ECDiffieHellman _key;

    private DeviceKey(ECDiffieHellman key)
    {
        _key = key;
        PublicKey = EncodePoint(key.ExportParameters(false).Q);
    }

    /// <summary>The public key as the Hub wants it: the 65-byte uncompressed point.</summary>
    public byte[] PublicKey { get; }

    /// <summary>Base64 (standard) of <see cref="PublicKey"/>: PUT /api/v1/devices/current/key {publicKey}.</summary>
    public string PublicKeyBase64 => Convert.ToBase64String(PublicKey);

    /// <summary>Base64url without padding: the app-login page's device_key parameter.</summary>
    public string PublicKeyBase64Url => Pkce.Base64Url(PublicKey);

    public static DeviceKey Create() => new(ECDiffieHellman.Create(ECCurve.NamedCurves.nistP256));

    /// <summary>A key saved with <see cref="ExportPrivateKey"/> (PKCS#8).</summary>
    public static DeviceKey Import(byte[] pkcs8)
    {
        var k = ECDiffieHellman.Create();
        try
        {
            k.ImportPkcs8PrivateKey(pkcs8, out _);
            if (k.KeySize != 256) throw new CryptographicException("not a P-256 key");
            return new DeviceKey(k);
        }
        catch
        {
            k.Dispose();
            throw;
        }
    }

    /// <summary>A key from its private scalar and public point (test vectors).</summary>
    public static DeviceKey FromScalar(byte[] d, byte[] publicPoint)
    {
        var (x, y) = DecodePoint(publicPoint);
        var k = ECDiffieHellman.Create();
        k.ImportParameters(new ECParameters { Curve = ECCurve.NamedCurves.nistP256, D = d, Q = new ECPoint { X = x, Y = y } });
        return new DeviceKey(k);
    }

    /// <summary>PKCS#8 of the private key, to keep in protected storage.</summary>
    public byte[] ExportPrivateKey() => _key.ExportPkcs8PrivateKey();

    /// <summary>Opens a box sealed to this key with <paramref name="purpose"/>; throws <see cref="CryptographicException"/> otherwise.</summary>
    public byte[] OpenSealed(byte[] box, string purpose)
    {
        if (box.Length < 1 + PointLength + NonceLength + TagLength || box[0] != 1)
            throw new CryptographicException("not a sealed box");
        var eph = box.AsSpan(1, PointLength).ToArray();
        byte[] shared;
        using (var peer = ImportPublic(eph))
            shared = _key.DeriveRawSecretAgreement(peer.PublicKey);
        var key = BoxKey(shared, eph, PublicKey, purpose);
        var nonce = box.AsSpan(1 + PointLength, NonceLength);
        var body = box.AsSpan(1 + PointLength + NonceLength);
        var ct = body[..^TagLength];
        var tag = body[^TagLength..];
        var pt = new byte[ct.Length];
        using var gcm = new AesGcm(key, TagLength);
        gcm.Decrypt(nonce, ct, tag, pt, Encoding.UTF8.GetBytes(purpose));
        CryptographicOperations.ZeroMemory(key);
        return pt;
    }

    /// <summary>
    /// Seals <paramref name="plaintext"/> to another device's public key (65-byte uncompressed
    /// point): 0x01 | ephemeral public key | nonce | AES-256-GCM ciphertext and tag.
    /// </summary>
    public static byte[] SealTo(byte[] recipientPublicKey, byte[] plaintext, string purpose)
    {
        using var recipient = ImportPublic(recipientPublicKey);
        using var eph = ECDiffieHellman.Create(ECCurve.NamedCurves.nistP256);
        var ephPub = EncodePoint(eph.ExportParameters(false).Q);
        var shared = eph.DeriveRawSecretAgreement(recipient.PublicKey);
        var key = BoxKey(shared, ephPub, recipientPublicKey, purpose);
        var box = new byte[1 + PointLength + NonceLength + plaintext.Length + TagLength];
        box[0] = 1;
        ephPub.CopyTo(box, 1);
        var nonce = box.AsSpan(1 + PointLength, NonceLength);
        RandomNumberGenerator.Fill(nonce);
        var ct = box.AsSpan(1 + PointLength + NonceLength, plaintext.Length);
        var tag = box.AsSpan(1 + PointLength + NonceLength + plaintext.Length, TagLength);
        using var gcm = new AesGcm(key, TagLength);
        gcm.Encrypt(nonce, plaintext, ct, tag, Encoding.UTF8.GetBytes(purpose));
        CryptographicOperations.ZeroMemory(key);
        return box;
    }

    /// <summary>Whether <paramref name="raw"/> is an uncompressed P-256 point on the curve.</summary>
    public static bool IsValidPublicKey(byte[]? raw)
    {
        if (raw is null || raw.Length != PointLength || raw[0] != 4) return false;
        try
        {
            using var k = ImportPublic(raw);
            return true;
        }
        catch (CryptographicException)
        {
            return false;
        }
    }

    /// <summary>
    /// An account key K the Hub passed on (base64 of a box sealed to this device with
    /// <see cref="PurposePairing"/>): the 32 bytes, or null when it is absent or doesn't open.
    /// </summary>
    public byte[]? OpenAccountKey(string? sealedBase64)
    {
        if (string.IsNullOrEmpty(sealedBase64)) return null;
        try
        {
            var k = OpenSealed(Convert.FromBase64String(sealedBase64), PurposePairing);
            return k.Length == 32 ? k : null;
        }
        catch (Exception e) when (e is FormatException or CryptographicException or ArgumentException)
        {
            return null;
        }
    }

    // HKDF-SHA256(ikm = ECDH x-coordinate, salt = ephemeral ‖ recipient, info = purpose), 32 bytes.
    private static byte[] BoxKey(byte[] shared, byte[] eph, byte[] recipient, string purpose)
    {
        var salt = new byte[eph.Length + recipient.Length];
        eph.CopyTo(salt, 0);
        recipient.CopyTo(salt, eph.Length);
        var key = HKDF.DeriveKey(HashAlgorithmName.SHA256, shared, 32, salt, Encoding.UTF8.GetBytes(purpose));
        CryptographicOperations.ZeroMemory(shared);
        return key;
    }

    private static ECDiffieHellman ImportPublic(byte[] point)
    {
        var (x, y) = DecodePoint(point);
        var k = ECDiffieHellman.Create();
        try
        {
            k.ImportParameters(new ECParameters { Curve = ECCurve.NamedCurves.nistP256, Q = new ECPoint { X = x, Y = y } });
            return k;
        }
        catch (PlatformNotSupportedException e)
        {
            // Windows CNG reports a point that is not on the curve this way.
            k.Dispose();
            throw new CryptographicException("Not a valid P-256 public key.", e);
        }
        catch
        {
            k.Dispose();
            throw;
        }
    }

    private static (byte[] X, byte[] Y) DecodePoint(byte[] point)
    {
        if (point.Length != PointLength || point[0] != 4) throw new CryptographicException("not an uncompressed P-256 point");
        return (point[1..33], point[33..65]);
    }

    private static byte[] EncodePoint(ECPoint q)
    {
        var p = new byte[PointLength];
        p[0] = 4;
        // ExportParameters pads to the field size; be safe anyway.
        q.X!.CopyTo(p, 1 + 32 - q.X!.Length);
        q.Y!.CopyTo(p, 33 + 32 - q.Y!.Length);
        return p;
    }

    public void Dispose() => _key.Dispose();
}
