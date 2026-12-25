using Postern.Core.Api;
using Postern.Core.Models;
using Postern.Core.Localization;
using Postern.Core.Settings;

namespace Postern.Core.Commands;

/// <summary>Sends command batches (the engine's POST /api/v1/commands; a fake in tests).</summary>
public interface ICommandSender
{
    Task<CommandBatchResult> SendAsync(IReadOnlyList<MailCommand> commands, CancellationToken ct);
}

public sealed class ApiCommandSender(Func<PosternApiClient?> api) : ICommandSender
{
    public Task<CommandBatchResult> SendAsync(IReadOnlyList<MailCommand> commands, CancellationToken ct) =>
        (api() ?? throw new PosternApiException(null, "network", Loc.Get("Api_NotRunning"))).SendCommandsAsync(commands, ct);
}

/// <summary>One user action (one or more commands) that can be undone as a whole.</summary>
public sealed class UndoEntry
{
    internal UndoEntry(string label, List<MailCommand> inverse, Func<Task>? custom)
    {
        Label = label;
        Inverse = inverse;
        Custom = custom;
    }

    public string Label { get; }
    public IReadOnlyList<MailCommand> Inverse { get; }
    internal Func<Task>? Custom { get; }
    public bool Undone { get; internal set; }
}

/// <summary>
/// Runs mail actions the way the web app does (apps/web/src/features/mail/actions.ts and
/// packages/core outbox): the inverse is computed from the state before the action, the change
/// is applied to what is on screen at once (<see cref="Applied"/>), the commands go to the
/// engine as one batch, a rejection rolls the screen back (<see cref="Failed"/>), and the
/// action goes on an undo stack (Z / Ctrl+Z and the Undo button undo the newest first).
/// </summary>
public sealed class CommandRunner(ICommandSender sender, Func<ICommandContext> context)
{
    private readonly Stack<UndoEntry> _undo = new();
    private readonly object _gate = new();

    /// <summary>Commands applied optimistically; the UI updates its rows from them.</summary>
    public event Action<IReadOnlyList<MailCommand>>? Applied;

    /// <summary>The engine refused or could not be reached: the UI reloads and says why.</summary>
    public event Action<IReadOnlyList<MailCommand>, string>? Failed;

    /// <summary>A batch was accepted; the change feed reaches this cursor once it is applied everywhere.</summary>
    public event Action<CommandBatchResult>? Accepted;

    public int UndoDepth
    {
        get { lock (_gate) return _undo.Count; }
    }

    public UndoEntry? Peek()
    {
        lock (_gate) return _undo.Count > 0 ? _undo.Peek() : null;
    }

    /// <summary>Applies and sends <paramref name="commands"/>; returns the undo entry (null when nothing can be undone).</summary>
    public async Task<(UndoEntry? Undo, CommandBatchResult? Result)> RunAsync(string label, IReadOnlyList<MailCommand> commands, bool undoable = true, CancellationToken ct = default)
    {
        if (commands.Count == 0) return (null, null);
        var ctx = context();
        UndoEntry? entry = null;
        if (undoable)
        {
            var inverse = new List<MailCommand>();
            var possible = true;
            foreach (var c in commands)
            {
                var inv = CommandLogic.Inverse(c, ctx);
                if (inv is null) possible = false;
                else inverse.AddRange(inv);
            }
            // Undo replays inverses newest first: an action of [mute, archive] undoes archive, then mute.
            inverse.Reverse();
            if (possible && inverse.Count > 0)
            {
                entry = new UndoEntry(label, inverse, null);
                lock (_gate) _undo.Push(entry);
            }
        }
        Applied?.Invoke(commands);
        var result = await SendAsync(commands, ct).ConfigureAwait(false);
        if (result is null && entry is not null)
        {
            lock (_gate) Remove(entry);
            entry = null;
        }
        return (entry, result);
    }

    /// <summary>An action whose undo is not an inverse command (screening out: undone by letting the sender in).</summary>
    public UndoEntry PushCustom(string label, Func<Task> undo)
    {
        var e = new UndoEntry(label, [], undo);
        lock (_gate) _undo.Push(e);
        return e;
    }

    /// <summary>Undoes <paramref name="entry"/>, or the newest action when null. False when there is nothing (left) to undo.</summary>
    public async Task<bool> UndoAsync(UndoEntry? entry = null, CancellationToken ct = default)
    {
        lock (_gate)
        {
            entry ??= _undo.Count > 0 ? _undo.Peek() : null;
            if (entry is null || entry.Undone) return false;
            entry.Undone = true;
            Remove(entry);
        }
        if (entry.Custom is not null)
        {
            await entry.Custom().ConfigureAwait(false);
            return true;
        }
        Applied?.Invoke(entry.Inverse);
        await SendAsync(entry.Inverse, ct).ConfigureAwait(false);
        return true;
    }

    private void Remove(UndoEntry e)
    {
        var rest = _undo.Where(x => x != e).Reverse().ToList();
        _undo.Clear();
        foreach (var x in rest) _undo.Push(x);
    }

    private async Task<CommandBatchResult?> SendAsync(IReadOnlyList<MailCommand> commands, CancellationToken ct)
    {
        try
        {
            var result = await sender.SendAsync(commands, ct).ConfigureAwait(false);
            var failed = result.Results.Where(r => !r.Ok).ToList();
            if (failed.Count > 0)
            {
                var ids = failed.Select(f => f.Id).ToHashSet();
                Failed?.Invoke(commands.Where(c => ids.Contains(c.Id)).ToList(), SettingsText.Readable(failed[0].Error?.Message) ?? Loc.Get("Api_Refused"));
            }
            Accepted?.Invoke(result);
            return failed.Count == commands.Count ? null : result;
        }
        catch (PosternApiException e)
        {
            // "network" carries the app's own sentence; anything else may be the Hub's internals.
            Failed?.Invoke(commands, e.Code == "network" ? e.Message : SettingsText.ErrorText(e));
            return null;
        }
    }
}
