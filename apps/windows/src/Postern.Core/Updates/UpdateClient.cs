using System.Net;
using System.Net.Http.Headers;
using System.Runtime.InteropServices;
using System.Security.Cryptography;

namespace Postern.Core.Updates;

/// <summary>Where updates come from (docs/dev/UPDATES.md › The feed).</summary>
public static class UpdateFeed
{
    public const string DefaultBase = "https://postern-updates.theoriginuhd.de";
    public const string EnvironmentVariable = "POSTERN_UPDATE_FEED";
    public const string Stable = "stable";
    public const string Beta = "beta";

    /// <summary>
    /// The feed's base address: POSTERN_UPDATE_FEED when it is set (an http or https address, for a local
    /// test feed), otherwise <see cref="DefaultBase"/>. Null when the variable is set but isn't such an address.
    /// </summary>
    public static Uri? Base(string? environmentValue)
    {
        var s = string.IsNullOrWhiteSpace(environmentValue) ? DefaultBase : environmentValue.Trim();
        if (!Uri.TryCreate(s.TrimEnd('/') + "/", UriKind.Absolute, out var u)) return null;
        return u.Scheme is "https" or "http" && string.IsNullOrEmpty(u.Query) && string.IsNullOrEmpty(u.Fragment) ? u : null;
    }

    public static string Channel(string? value) => value == Beta ? Beta : Stable;

    /// <summary>The manifest target of this build: windows-x64-setup or windows-arm64-setup.</summary>
    public static string WindowsTarget(Architecture arch) => arch switch
    {
        Architecture.Arm64 => "windows-arm64-setup",
        _ => "windows-x64-setup",
    };
}

/// <summary>A newer version that this channel offers for this computer, with its package.</summary>
public sealed record UpdateOffer(SemVersion Version, string Channel, UpdateFile File, string? Notes, DateTimeOffset? Date);

/// <summary>
/// The rules of an update, without the network: which version a manifest offers and whether its
/// package may be downloaded at all.
/// </summary>
public static class UpdateRules
{
    /// <summary>
    /// The offer in <paramref name="m"/> for <paramref name="target"/>, or null when there is nothing to do:
    /// not newer than <paramref name="current"/> (or than <paramref name="staged"/>, an update already
    /// downloaded), a prerelease on the stable channel, or no package for this target in this release.
    /// Throws <see cref="UpdateException"/> when there is a newer package but its signature is missing or wrong.
    /// </summary>
    public static UpdateOffer? Decide(UpdateManifest m, SemVersion current, string channel, string target, SemVersion? staged = null, string publicKey = UpdateSignature.PublicKey)
    {
        channel = UpdateFeed.Channel(channel);
        if (m.Version.IsPrerelease && channel != UpdateFeed.Beta) return null;
        if (m.Version <= current) return null;
        if (staged is not null && m.Version <= staged) return null;
        if (!m.Files.TryGetValue(target, out var f)) return null;
        Verify(f, publicKey);
        return new UpdateOffer(m.Version, channel, f, m.Notes, m.Date);
    }

    /// <summary>Refuses a package whose signature is missing or isn't ours (before anything is downloaded).</summary>
    public static void Verify(UpdateFile f, string publicKey = UpdateSignature.PublicKey)
    {
        if (string.IsNullOrEmpty(f.Sig))
            throw new UpdateException("The update isn't signed, so Postern didn't download it.", $"{f.Name}: no signature in the manifest");
        if (!UpdateSignature.Verify(f, publicKey))
            throw new UpdateException("The update isn't signed by Postern, so it wasn't downloaded.", $"{f.Name}: signature does not verify");
    }

    /// <summary>The sha512 (base64) of a file.</summary>
    public static async Task<string> Sha512Async(string path, CancellationToken ct = default)
    {
        await using var s = new FileStream(path, FileMode.Open, FileAccess.Read, FileShare.Read, 1 << 16, useAsync: true);
        return Convert.ToBase64String(await SHA512.HashDataAsync(s, ct).ConfigureAwait(false));
    }

    /// <summary>Whether the file at <paramref name="path"/> is exactly the package (size and sha512).</summary>
    public static async Task<bool> MatchesAsync(string path, UpdateFile f, CancellationToken ct = default)
    {
        var info = new FileInfo(path);
        if (!info.Exists || info.Length != f.Size) return false;
        return string.Equals(await Sha512Async(path, ct).ConfigureAwait(false), f.Sha512, StringComparison.Ordinal);
    }
}

/// <summary>
/// Reads the feed and downloads packages: the manifest of a channel, then (signature checked first)
/// the package into a folder, resumed with a byte range when a part is already there, and accepted
/// only with the manifest's size and sha512.
/// </summary>
public sealed class UpdateClient(HttpClient http, Uri feedBase, string publicKey = UpdateSignature.PublicKey)
{
    public Uri FeedBase { get; } = feedBase;

    public Uri ManifestUri(string channel) => new(FeedBase, $"{UpdateFeed.Channel(channel)}/latest.json");
    public Uri FileUri(string channel, UpdateFile f) => new(FeedBase, $"{UpdateFeed.Channel(channel)}/{f.File}");

    public async Task<UpdateManifest> GetManifestAsync(string channel, CancellationToken ct = default)
    {
        var uri = ManifestUri(channel);
        HttpResponseMessage r;
        try
        {
            using var req = new HttpRequestMessage(HttpMethod.Get, uri);
            req.Headers.CacheControl = new CacheControlHeaderValue { NoCache = true };
            r = await http.SendAsync(req, HttpCompletionOption.ResponseContentRead, ct);
        }
        catch (HttpRequestException e)
        {
            throw new UpdateException("Postern couldn't reach the update server.", $"{uri}: {e.Message}", e);
        }
        catch (TaskCanceledException e) when (!ct.IsCancellationRequested)
        {
            throw new UpdateException("The update server didn't answer in time.", $"{uri}: timeout", e);
        }
        using (r)
        {
            if (r.StatusCode == HttpStatusCode.NotFound)
                throw new UpdateException("There's no update information for this channel yet.", $"{uri}: 404");
            if (!r.IsSuccessStatusCode)
                throw new UpdateException("The update server had a problem. Postern will try again later.", $"{uri}: HTTP {(int)r.StatusCode}");
            var text = await r.Content.ReadAsStringAsync(ct);
            if (text.Length > 1 << 20) throw new UpdateException("The update information couldn't be read.", "manifest larger than 1 MB");
            return UpdateManifest.Parse(text);
        }
    }

    /// <summary>The channel's offer for <paramref name="target"/>, or null (see <see cref="UpdateRules.Decide"/>).</summary>
    public async Task<UpdateOffer?> CheckAsync(SemVersion current, string channel, string target, SemVersion? staged = null, CancellationToken ct = default) =>
        UpdateRules.Decide(await GetManifestAsync(channel, ct), current, channel, target, staged, publicKey);

    /// <summary>
    /// Downloads the offer's package into <paramref name="folder"/> and returns its path once size and
    /// sha512 match. The signature is checked again before the first byte. A file already there that
    /// matches is used as it is; a ".part" left by an interrupted download is continued.
    /// </summary>
    public async Task<string> DownloadAsync(UpdateOffer offer, string folder, IProgress<double>? progress = null, CancellationToken ct = default)
    {
        var f = offer.File;
        UpdateRules.Verify(f, publicKey);
        Directory.CreateDirectory(folder);
        var target = Path.Combine(folder, f.Name);
        if (File.Exists(target))
        {
            if (await UpdateRules.MatchesAsync(target, f, ct)) return target;
            File.Delete(target);
        }
        var part = target + ".part";
        var have = File.Exists(part) ? new FileInfo(part).Length : 0;
        if (have > f.Size)
        {
            File.Delete(part);
            have = 0;
        }
        var uri = FileUri(offer.Channel, f);
        var overflow = false;
        try
        {
            if (have < f.Size)
            {
                using var req = new HttpRequestMessage(HttpMethod.Get, uri);
                if (have > 0) req.Headers.Range = new RangeHeaderValue(have, null);
                using var r = await http.SendAsync(req, HttpCompletionOption.ResponseHeadersRead, ct);
                if (r.StatusCode == HttpStatusCode.RequestedRangeNotSatisfiable)
                {
                    File.Delete(part);
                    throw new UpdateException("The download didn't finish. Postern will try again later.", $"{uri}: 416 at {have}");
                }
                if (!r.IsSuccessStatusCode)
                    throw new UpdateException("The update couldn't be downloaded. Postern will try again later.", $"{uri}: HTTP {(int)r.StatusCode}");
                var append = have > 0 && r.StatusCode == HttpStatusCode.PartialContent;
                if (!append) have = 0;
                await using var input = await r.Content.ReadAsStreamAsync(ct);
                await using (var output = new FileStream(part, append ? FileMode.Append : FileMode.Create, FileAccess.Write, FileShare.None, 1 << 16, useAsync: true))
                {
                    var buf = new byte[1 << 16];
                    var lastReport = -1.0;
                    int n;
                    while ((n = await input.ReadAsync(buf, ct)) > 0)
                    {
                        have += n;
                        if (have > f.Size)
                        {
                            overflow = true;
                            throw new UpdateException("The download was larger than announced, so Postern deleted it.", $"{uri}: more than {f.Size} bytes");
                        }
                        await output.WriteAsync(buf.AsMemory(0, n), ct);
                        var p = (double)have / f.Size;
                        if (p - lastReport >= 0.01 || have == f.Size)
                        {
                            lastReport = p;
                            progress?.Report(p);
                        }
                    }
                }
            }
        }
        catch (HttpRequestException e)
        {
            throw new UpdateException("The download stopped. Postern will continue it later.", $"{uri}: {e.Message}", e);
        }
        catch (IOException e) when (e is not FileNotFoundException)
        {
            throw new UpdateException("The download stopped. Postern will continue it later.", $"{uri}: {e.Message}", e);
        }
        catch (UpdateException) when (overflow)
        {
            TryDelete(part);
            throw;
        }
        var size = new FileInfo(part).Length;
        if (size != f.Size)
        {
            if (size > f.Size) File.Delete(part);
            throw new UpdateException("The download didn't finish. Postern will try again later.", $"{f.Name}: {size} of {f.Size} bytes");
        }
        var sha = await UpdateRules.Sha512Async(part, ct);
        if (!string.Equals(sha, f.Sha512, StringComparison.Ordinal))
        {
            File.Delete(part);
            throw new UpdateException("The downloaded update didn't match its signature, so Postern deleted it.", $"{f.Name}: sha512 {sha} != {f.Sha512}");
        }
        File.Move(part, target, overwrite: true);
        return target;
    }

    private static void TryDelete(string path)
    {
        try
        {
            File.Delete(path);
        }
        catch (IOException)
        {
        }
    }
}
