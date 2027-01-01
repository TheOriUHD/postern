using System.Net;
using Postern.Core.Api;
using Postern.Core.Models;

using Postern.Core.Localization;

namespace Postern.Core.Import;

/// <summary>Where an import is: uploading bytes, then the Hub storing messages.</summary>
public sealed record ImportProgress
{
    /// <summary>"uploading" or "processing".</summary>
    public string Phase { get; init; } = "uploading";
    public long SentBytes { get; init; }
    public long TotalBytes { get; init; }
    public int Imported { get; init; }
    public int Failed { get; init; }
    /// <summary>Messages found so far, once the Hub knows.</summary>
    public int? Total { get; init; }

    /// <summary>0..1 for a progress bar, or null when it can't be told yet.</summary>
    public double? Fraction => Phase == "uploading"
        ? TotalBytes > 0 ? Math.Clamp((double)SentBytes / TotalBytes, 0, 1) : null
        : Total is > 0 ? Math.Clamp((double)(Imported + Failed) / Total.Value, 0, 1) : null;
}

/// <summary>What an import ended with (all jobs together).</summary>
public sealed record ImportOutcome(int Imported, int Failed, string? Error, bool Cancelled);

/// <summary>
/// Uploads mail files into one folder through the Hub's chunked import (Cloudflare limits a
/// request body to 100 MB): .mbox and .pst in chunks of at most 32 MiB at an explicit offset (a
/// 409 says how much the Hub really has, and the upload goes on from there, so a retried chunk is
/// safe), .eml one file per request. Each .mbox / .pst file is its own job; .eml files share one.
/// Cancelling deletes the job and what it spooled.
/// </summary>
public sealed class MailImport(PosternApiClient api)
{
    /// <summary>How long to wait between status checks while the Hub stores messages.</summary>
    public TimeSpan PollInterval { get; init; } = TimeSpan.FromSeconds(1);

    /// <summary>The chunk size; the Hub's limit by default (tests use a small one).</summary>
    public int ChunkBytes { get; init; } = PosternApiClient.ImportChunkBytes;

    /// <summary>How often one chunk is tried again after the connection broke.</summary>
    public int Retries { get; init; } = 3;

    /// <summary>
    /// The import format for the files picked: "eml" when every file is .eml, "pst" for .pst
    /// files, otherwise "mbox" (.mbox, .mbx and Thunderbird's extensionless folder files).
    /// Null when the kinds are mixed.
    /// </summary>
    public static string? FormatFor(IEnumerable<string> paths)
    {
        var kinds = paths.Select(p => Path.GetExtension(p).ToLowerInvariant() switch
        {
            ".eml" => "eml",
            ".pst" => "pst",
            _ => "mbox",
        }).Distinct().ToList();
        return kinds.Count == 1 ? kinds[0] : null;
    }

    /// <summary>The ranges a file of <paramref name="size"/> bytes is sent in, from <paramref name="from"/>.</summary>
    public static IEnumerable<(long Offset, int Length)> Chunks(long size, int chunk, long from = 0)
    {
        if (chunk <= 0) throw new ArgumentOutOfRangeException(nameof(chunk));
        for (var o = Math.Max(0, from); o < size; o += chunk) yield return (o, (int)Math.Min(chunk, size - o));
    }

    public async Task<ImportOutcome> RunAsync(string folderId, IReadOnlyList<string> paths, IProgress<ImportProgress>? progress = null, CancellationToken ct = default)
    {
        var format = FormatFor(paths) ?? throw new ArgumentException("mixed file kinds", nameof(paths));
        var total = paths.Sum(p => new FileInfo(p).Length);
        long sentBefore = 0;
        int imported = 0, failed = 0;
        string? error = null;
        var groups = new List<IReadOnlyList<string>>();
        if (format == "eml") groups.Add(paths);
        else groups.AddRange(paths.Select(p => (IReadOnlyList<string>)new[] { p }));
        foreach (var group in groups)
        {
            var job = await api.CreateImportAsync(folderId, format, ct).ConfigureAwait(false);
            try
            {
                var localFailed = 0;
                if (format == "eml")
                {
                    foreach (var p in group)
                    {
                        var size = new FileInfo(p).Length;
                        if (size > PosternApiClient.ImportEmlMaxBytes) localFailed++;
                        else
                        {
                            var bytes = await File.ReadAllBytesAsync(p, ct).ConfigureAwait(false);
                            await WithRetriesAsync(() => api.PostImportFileAsync(job.Id, bytes, ct), ct).ConfigureAwait(false);
                        }
                        sentBefore += size;
                        progress?.Report(new ImportProgress { SentBytes = sentBefore, TotalBytes = total });
                    }
                }
                else
                {
                    var path = group[0];
                    var size = new FileInfo(path).Length;
                    await UploadFileAsync(job.Id, path, size, sent => progress?.Report(new ImportProgress { SentBytes = sentBefore + sent, TotalBytes = total }), ct).ConfigureAwait(false);
                    sentBefore += size;
                }
                job = await api.FinishImportAsync(job.Id, ct).ConfigureAwait(false);
                var misses = 0;
                while (!job.Finished)
                {
                    progress?.Report(new ImportProgress { Phase = "processing", SentBytes = total, TotalBytes = total, Imported = imported + job.Imported, Failed = failed + localFailed + job.Failed, Total = job.Total });
                    await Task.Delay(PollInterval, ct).ConfigureAwait(false);
                    // The Hub works on alone: a moment without an answer is no reason to say the import
                    // failed (the person would start it again and get every message twice).
                    try
                    {
                        job = await api.GetImportAsync(job.Id, ct).ConfigureAwait(false);
                        misses = 0;
                    }
                    catch (PosternApiException e) when (IsPassing(e) && misses++ < 60)
                    {
                        // asked again
                    }
                }
                imported += job.Imported;
                failed += job.Failed + localFailed;
                if (job.State == "failed") error = job.Error ?? job.State;
                if (job.State == "cancelled") return new ImportOutcome(imported, failed, error, true);
                progress?.Report(new ImportProgress { Phase = "processing", SentBytes = total, TotalBytes = total, Imported = imported, Failed = failed, Total = job.Total });
            }
            catch (PosternApiException e) when (e.Status == HttpStatusCode.NotFound)
            {
                // The job is gone: the Hub restarted while it ran.
                return new ImportOutcome(imported, failed, Loc.Get("ImportExport_Interrupted"), false);
            }
            catch (OperationCanceledException)
            {
                try
                {
                    await api.CancelImportAsync(job.Id, CancellationToken.None).ConfigureAwait(false);
                }
                catch (PosternApiException)
                {
                    // gone already
                }
                return new ImportOutcome(imported, failed, null, true);
            }
        }
        return new ImportOutcome(imported, failed, error, false);
    }

    private static bool IsPassing(PosternApiException e) =>
        e.Status is null || (int)e.Status == 429 || ((int)e.Status >= 500 && (int)e.Status != 501);

    private async Task UploadFileAsync(string jobId, string path, long size, Action<long> sent, CancellationToken ct)
    {
        await using var fs = new FileStream(path, FileMode.Open, FileAccess.Read, FileShare.Read, 1 << 16, useAsync: true);
        var buffer = new byte[Math.Min(ChunkBytes, Math.Max(1, size))];
        long offset = 0;
        var conflicts = 0;
        while (offset < size)
        {
            var length = (int)Math.Min(ChunkBytes, size - offset);
            fs.Seek(offset, SeekOrigin.Begin);
            await fs.ReadExactlyAsync(buffer.AsMemory(0, length), ct).ConfigureAwait(false);
            try
            {
                var job = await WithRetriesAsync(() => api.PutImportChunkAsync(jobId, offset, buffer.AsMemory(0, length), ct), ct).ConfigureAwait(false);
                offset = job.Received > offset ? job.Received : offset + length;
                conflicts = 0;
            }
            catch (PosternApiException e) when (e.Status == HttpStatusCode.Conflict && conflicts++ < 3)
            {
                // The Hub has a different amount than we thought (an answer got lost): go on from there.
                offset = (await api.GetImportAsync(jobId, ct).ConfigureAwait(false)).Received;
            }
            sent(Math.Min(offset, size));
        }
    }

    private async Task<T> WithRetriesAsync<T>(Func<Task<T>> send, CancellationToken ct)
    {
        for (var attempt = 0; ; attempt++)
        {
            try
            {
                return await send().ConfigureAwait(false);
            }
            catch (PosternApiException e) when (e.Status is null && attempt < Retries && !ct.IsCancellationRequested)
            {
                await Task.Delay(TimeSpan.FromMilliseconds(500 * (attempt + 1)), ct).ConfigureAwait(false);
            }
        }
    }
}
