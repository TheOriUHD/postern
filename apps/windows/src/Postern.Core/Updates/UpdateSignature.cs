using System.Text;
using Org.BouncyCastle.Crypto.Parameters;
using Org.BouncyCastle.Crypto.Signers;

namespace Postern.Core.Updates;

/// <summary>
/// Update signatures (docs/dev/UPDATES.md › Signing): Ed25519 over
/// "postern-update:v1\n&lt;file name&gt;\n&lt;sha512 base64&gt;", made with the key that never leaves the
/// release machine. The app checks the manifest entry's signature with the public key built in here
/// before it downloads anything, and the download's size and sha512 after, so a feed (or the account
/// behind it) that is compromised cannot hand out an installer of its own.
///
/// .NET 10 has no Ed25519 API, so this uses BouncyCastle (managed code: the same on x64, ARM64 and
/// the macOS test runs, no native library to ship).
/// </summary>
public static class UpdateSignature
{
    /// <summary>The release public key, raw 32 bytes in base64 (also deploy/updates/update-signing.pub).</summary>
    public const string PublicKey = "B1UalMWyB2gDdPELJLKxRioCWRKE8eopiGxyT+VNVpM=";

    public static byte[] Message(string fileName, string sha512) =>
        Encoding.UTF8.GetBytes($"postern-update:v1\n{fileName}\n{sha512}");

    /// <summary>Whether <paramref name="signature"/> (base64) is <paramref name="publicKey"/>'s signature for this file name and sha512. Never throws.</summary>
    public static bool Verify(string fileName, string sha512, string? signature, string publicKey = PublicKey)
    {
        try
        {
            if (string.IsNullOrWhiteSpace(signature) || string.IsNullOrEmpty(fileName) || string.IsNullOrEmpty(sha512)) return false;
            var key = Convert.FromBase64String(publicKey);
            var sig = Convert.FromBase64String(signature.Trim());
            if (key.Length != 32 || sig.Length != 64) return false;
            var verifier = new Ed25519Signer();
            verifier.Init(false, new Ed25519PublicKeyParameters(key, 0));
            var msg = Message(fileName, sha512);
            verifier.BlockUpdate(msg, 0, msg.Length);
            return verifier.VerifySignature(sig);
        }
        catch (Exception e) when (e is FormatException or ArgumentException)
        {
            return false;
        }
    }

    public static bool Verify(UpdateFile f, string publicKey = PublicKey) => Verify(f.Name, f.Sha512, f.Sig, publicKey);
}
