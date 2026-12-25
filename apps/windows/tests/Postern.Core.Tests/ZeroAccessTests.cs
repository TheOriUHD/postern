using System.Security.Cryptography;
using System.Text;
using Postern.Core.Auth;
using Postern.Core.Engine;
using Postern.Core.Models;

namespace Postern.Core.Tests;

/// <summary>
/// Zero-access phase 2 (docs/dev/ZERO-ACCESS.md): the sealed box must match hub/internal/zakeys
/// (Go) and packages/core (TypeScript) byte for byte, or a box from the Hub's page or another
/// device won't open here and ours won't open there.
/// </summary>
public class ZeroAccessTests
{
    // packages/core/test/zeroaccess.test.ts "device sealing matches the Go side": P-256 private
    // scalar 01 02 … 20, its public key, and a box Go sealed to it.
    private static readonly byte[] D = Enumerable.Range(1, 32).Select(i => (byte)i).ToArray();
    private const string Pub = "BFFcPW6545a5BNP+yn9U/c0MwemXvzddylFa0KbDtANfRTa+OlDzGPv5pUdZAqIhUCvvDVfgjFOyzApW8X2fk1Q=";
    private const string GoBox = "AQRRa2Tn/gp+MDQNsGDn19Di/5BzCwh6eeF8tO+IQCtqM5cgxwisCVXHFAHee0cSPTRHUIxdJ4ZJOm2BxGRqht2tPstVZhmWrme629SlweV5hp7Xgd/5OmmppAhTNvJSEhuYPx7wEqLabOp3P2M1nlC3THeg0A1HCSUWxbyJ";
    private const string GoPlain = "account-key-0123456789abcdefghij";

    private static DeviceKey Vector() => DeviceKey.FromScalar(D, Convert.FromBase64String(Pub));

    [Fact]
    public void OpensWhatGoSealed()
    {
        using var dev = Vector();
        Assert.Equal(Pub, dev.PublicKeyBase64);
        var pt = dev.OpenSealed(Convert.FromBase64String(GoBox), DeviceKey.PurposePairing);
        Assert.Equal(GoPlain, Encoding.UTF8.GetString(pt));
        // The 32-byte account key comes out of the same box.
        Assert.Equal(Encoding.UTF8.GetBytes(GoPlain), dev.OpenAccountKey(GoBox));
    }

    [Fact]
    public void TheScalarGivesThePublicKey()
    {
        // Through PKCS#8 (how the app stores it): the key derives the same point Go and WebCrypto do.
        using var dev = Vector();
        using var again = DeviceKey.Import(dev.ExportPrivateKey());
        Assert.Equal(Pub, again.PublicKeyBase64);
        Assert.Equal(GoPlain, Encoding.UTF8.GetString(again.OpenSealed(Convert.FromBase64String(GoBox), DeviceKey.PurposePairing)));
    }

    [Fact]
    public void RefusesTheWrongPurposeKeyOrBytes()
    {
        using var dev = Vector();
        var box = Convert.FromBase64String(GoBox);
        Assert.ThrowsAny<CryptographicException>(() => dev.OpenSealed(box, DeviceKey.PurposePush));
        using var other = DeviceKey.Create();
        Assert.ThrowsAny<CryptographicException>(() => other.OpenSealed(box, DeviceKey.PurposePairing));
        var tampered = (byte[])box.Clone();
        tampered[^1] ^= 1;
        Assert.ThrowsAny<CryptographicException>(() => dev.OpenSealed(tampered, DeviceKey.PurposePairing));
        Assert.ThrowsAny<CryptographicException>(() => dev.OpenSealed(box[..40], DeviceKey.PurposePairing));
        Assert.Null(dev.OpenAccountKey("not base64!"));
        Assert.Null(other.OpenAccountKey(GoBox));
        Assert.Null(dev.OpenAccountKey(null));
    }

    [Fact]
    public void SealsInTheGoFormat()
    {
        // Sealed here to the vector key: the layout Go's OpenSealed reads, and it opens again.
        var box = DeviceKey.SealTo(Convert.FromBase64String(Pub), Encoding.UTF8.GetBytes("hi"), DeviceKey.PurposePush);
        Assert.Equal(1 + 65 + 12 + 2 + 16, box.Length);
        Assert.Equal(1, box[0]);
        Assert.Equal(4, box[1]);
        Assert.True(DeviceKey.IsValidPublicKey(box[1..66]));
        using var dev = Vector();
        Assert.Equal("hi", Encoding.UTF8.GetString(dev.OpenSealed(box, DeviceKey.PurposePush)));
        Assert.ThrowsAny<CryptographicException>(() => dev.OpenSealed(box, DeviceKey.PurposePairing));
    }

    [Fact]
    public void SealsAnAccountKeyForPairing()
    {
        using var newDevice = DeviceKey.Create();
        Assert.Equal(65, newDevice.PublicKey.Length);
        Assert.True(DeviceKey.IsValidPublicKey(newDevice.PublicKey));
        var k = RandomNumberGenerator.GetBytes(32);
        var sealedKey = Convert.ToBase64String(DeviceKey.SealTo(newDevice.PublicKey, k, DeviceKey.PurposePairing));
        Assert.Equal(k, newDevice.OpenAccountKey(sealedKey));
        Assert.Matches("^[A-Za-z0-9_-]+$", newDevice.PublicKeyBase64Url);
    }

    [Fact]
    public void RejectsBadPublicKeys()
    {
        Assert.False(DeviceKey.IsValidPublicKey(null));
        Assert.False(DeviceKey.IsValidPublicKey(Encoding.ASCII.GetBytes("short")));
        var offCurve = Convert.FromBase64String(Pub);
        offCurve[64] ^= 1;
        Assert.False(DeviceKey.IsValidPublicKey(offCurve));
        Assert.ThrowsAny<CryptographicException>(() => DeviceKey.SealTo(offCurve, [1], DeviceKey.PurposePairing));
    }

    [Fact]
    public void LoginUrl_CarriesTheDeviceKey()
    {
        var p = new Pkce("v", "c", "s");
        Assert.DoesNotContain("device_key", AppLogin.LoginUrl(new Uri("https://mail.example.com"), p, "PC").Query);
        using var dev = Vector();
        var u = AppLogin.LoginUrl(new Uri("https://mail.example.com"), p, "PC", dev.PublicKeyBase64Url);
        Assert.Equal("BFFcPW6545a5BNP-yn9U_c0MwemXvzddylFa0KbDtANfRTa-OlDzGPv5pUdZAqIhUCvvDVfgjFOyzApW8X2fk1Q", AppLogin.QueryOf(u.AbsoluteUri)["device_key"]);
    }

    [Fact]
    public void Environment_PassesTheAccountKeyOnlyWhenHeld()
    {
        var inherited = new Dictionary<string, string?> { ["PATH"] = "x", ["POSTERN_ACCOUNT_KEY"] = "stray" };
        Assert.False(EngineProtocol.Environment(inherited, "t", null).ContainsKey("POSTERN_ACCOUNT_KEY"));
        Assert.False(EngineProtocol.Environment(inherited, "t", null, new byte[5]).ContainsKey("POSTERN_ACCOUNT_KEY"));
        var k = Enumerable.Range(0, 32).Select(i => (byte)i).ToArray();
        Assert.Equal(Convert.ToBase64String(k), EngineProtocol.Environment(inherited, "t", null, k)["POSTERN_ACCOUNT_KEY"]);
    }

    [Fact]
    public void OpenPairingsParse()
    {
        Assert.Equal(["c"], Assert.IsType<WsPairingOpen>(ServerWsMessage.Parse("{\"type\":\"pairing.open\",\"claimIds\":[\"c\"]}")).ClaimIds);
        Assert.Empty(Assert.IsType<WsPairingOpen>(ServerWsMessage.Parse("{\"type\":\"pairing.open\",\"claimIds\":[]}")).ClaimIds);
    }

    [Fact]
    public void ParsesTheLockedMessages()
    {
        Assert.True(Assert.IsType<WsHello>(ServerWsMessage.Parse("{\"type\":\"hello\",\"cursor\":3,\"deviceId\":\"d\",\"locked\":true}")).Locked);
        Assert.False(Assert.IsType<WsHello>(ServerWsMessage.Parse("{\"type\":\"hello\",\"cursor\":3}")).Locked);
        Assert.IsType<WsAccountLocked>(ServerWsMessage.Parse("{\"type\":\"account.locked\"}"));
        Assert.IsType<WsAccountUnlocked>(ServerWsMessage.Parse("{\"type\":\"account.unlocked\"}"));
        var p = Assert.IsType<WsPairingRequest>(ServerWsMessage.Parse("{\"type\":\"pairing.request\",\"claimId\":\"c\",\"publicKey\":\"" + Pub + "\"}"));
        Assert.Equal(Pub, p.PublicKey);
    }

    [Fact]
    public void LockedAnswers()
    {
        var e = Api.PosternApiClient.ErrorFromBody((System.Net.HttpStatusCode)423, "{\"error\":{\"code\":\"locked\",\"message\":\"Locked\"}}");
        Assert.True(e.IsLocked);
        Assert.False(Api.PosternApiClient.ErrorFromBody(System.Net.HttpStatusCode.Forbidden, "{\"error\":{\"code\":\"forbidden\",\"message\":\"x\"}}").IsLocked);
    }
}
