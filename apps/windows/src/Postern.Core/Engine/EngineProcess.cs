using System.Diagnostics;

namespace Postern.Core.Engine;

public sealed record EngineStartInfo(string FileName, IReadOnlyList<string> Arguments, IReadOnlyDictionary<string, string?> Environment);

/// <summary>A started engine process, as the supervisor sees it (faked in tests).</summary>
public interface IEngineProcess : IDisposable
{
    int Id { get; }
    bool HasExited { get; }
    /// <summary>Raised for each stdout line, in order.</summary>
    event Action<string>? StdoutLine;
    event Action<string>? StderrLine;
    /// <summary>Raised once, after every output line was delivered, with the exit code.</summary>
    event Action<int>? Exited;
    void Start();
    /// <summary>Closes stdin: the engine stops cleanly at end-of-file (on Windows the only clean way).</summary>
    void CloseStdin();
    void Kill();
}

public interface IEngineProcessFactory
{
    IEngineProcess Create(EngineStartInfo info);
}

/// <summary>Runs the real `postern-hub.exe` without a console window, stdin held open as a pipe.</summary>
public sealed class SystemEngineProcessFactory : IEngineProcessFactory
{
    public IEngineProcess Create(EngineStartInfo info) => new SystemEngineProcess(info);

    private sealed class SystemEngineProcess : IEngineProcess
    {
        private readonly Process _p;
        private readonly TaskCompletionSource _stdoutDone = new(TaskCreationOptions.RunContinuationsAsynchronously);
        private readonly TaskCompletionSource _stderrDone = new(TaskCreationOptions.RunContinuationsAsynchronously);
        private int _exitRaised;

        public SystemEngineProcess(EngineStartInfo info)
        {
            var psi = new ProcessStartInfo(info.FileName)
            {
                UseShellExecute = false,
                CreateNoWindow = true,
                RedirectStandardInput = true,
                RedirectStandardOutput = true,
                RedirectStandardError = true,
                StandardOutputEncoding = System.Text.Encoding.UTF8,
                StandardErrorEncoding = System.Text.Encoding.UTF8,
                WorkingDirectory = Path.GetDirectoryName(info.FileName) ?? "",
            };
            foreach (var a in info.Arguments) psi.ArgumentList.Add(a);
            psi.Environment.Clear();
            foreach (var (k, v) in info.Environment)
                if (v is not null) psi.Environment[k] = v;
            _p = new Process { StartInfo = psi, EnableRaisingEvents = true };
            _p.OutputDataReceived += (_, e) =>
            {
                if (e.Data is null) _stdoutDone.TrySetResult();
                else StdoutLine?.Invoke(e.Data);
            };
            _p.ErrorDataReceived += (_, e) =>
            {
                if (e.Data is null) _stderrDone.TrySetResult();
                else StderrLine?.Invoke(e.Data);
            };
            _p.Exited += async (_, _) =>
            {
                // Deliver every line before reporting the exit (the ready or signedOut line may be the last one).
                await Task.WhenAny(Task.WhenAll(_stdoutDone.Task, _stderrDone.Task), Task.Delay(2000)).ConfigureAwait(false);
                if (Interlocked.Exchange(ref _exitRaised, 1) == 0)
                {
                    int code;
                    try { code = _p.ExitCode; } catch (InvalidOperationException) { code = -1; }
                    Exited?.Invoke(code);
                }
            };
        }

        public int Id { get; private set; }
        public bool HasExited
        {
            get
            {
                try { return _p.HasExited; } catch (InvalidOperationException) { return true; }
            }
        }

        public event Action<string>? StdoutLine;
        public event Action<string>? StderrLine;
        public event Action<int>? Exited;

        public void Start()
        {
            _p.Start();
            Id = _p.Id;
            _p.BeginOutputReadLine();
            _p.BeginErrorReadLine();
        }

        public void CloseStdin()
        {
            try { _p.StandardInput.Close(); } catch (Exception e) when (e is InvalidOperationException or IOException) { }
        }

        public void Kill()
        {
            try { _p.Kill(entireProcessTree: true); } catch (Exception e) when (e is InvalidOperationException or System.ComponentModel.Win32Exception) { }
        }

        public void Dispose() => _p.Dispose();
    }
}
