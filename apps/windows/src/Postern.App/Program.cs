using Microsoft.UI.Dispatching;
using Microsoft.Windows.AppLifecycle;
using Postern.App.Services;
using Postern.Core.Desktop;

namespace Postern.App;

/// <summary>
/// The entry point (instead of the XAML-generated one): one Postern per user. A second start (a
/// mailto: link, a jump list task, a notification, the shortcut) hands its activation to the
/// running Postern and exits. Debug test runs with their own data folder (POSTERN_APP_DATA) use a
/// key of their own, so test runs in parallel data folders don't hand over to each other.
/// </summary>
public static class Program
{
    /// <summary>The activation this process was started with (read once, before XAML starts).</summary>
    public static AppActivationArguments? FirstActivation { get; private set; }

    /// <summary>Held while this Postern runs, so the installer can wait for it to quit (Services/Updates/Installation.cs).</summary>
    private static Mutex? _running;

    [STAThread]
    private static int Main(string[] args)
    {
        WinRT.ComWrappersSupport.InitializeComWrappers();
        // The uninstaller runs "Postern.exe --unregister": remove what Postern registered for this
        // user (mailto handler, Default apps entry, sign-in start, notification activator), then exit.
        if (args.Contains("--unregister"))
        {
            Services.Desktop.Registration.UnregisterAll();
            return 0;
        }
        if (RedirectToRunningInstance()) return 0;
        if (!AppPaths.IsDevData) _running = new Mutex(false, Services.Updates.Installation.RunningMutex);
        Microsoft.UI.Xaml.Application.Start(p =>
        {
            var context = new ShutdownSafeContext(DispatcherQueue.GetForCurrentThread());
            SynchronizationContext.SetSynchronizationContext(context);
            _ = new App();
        });
        // The app has ended. A downloaded update normally started installing when the main window
        // closed (MainWindow); this catches any other way out. The installer waits for this process.
        Services.Updates.Updater.Current.OnExit();
        GC.KeepAlive(_running);
        return 0;
    }

    private static bool RedirectToRunningInstance()
    {
        AppActivationArguments? activation = null;
        try
        {
            activation = AppInstance.GetCurrent().GetActivatedEventArgs();
            var key = DesktopRules.InstanceKey(AppPaths.DevDataFolder);
            // A Postern that was ended (killed or crashed) can leave its registration behind while
            // something still holds its process: then the key can't be taken over, and every later
            // start would run on its own with nobody to hand a mailto: link to. So the running
            // Postern may hold a spare key (key~1, key~2): hand over to whichever one is running,
            // otherwise take the first key that is free.
            var keys = new[] { key, key + "~1", key + "~2" };
            var main = AppInstance.GetInstances().FirstOrDefault(x => !x.IsCurrent && keys.Contains(x.Key) && IsRunning(x.ProcessId));
            if (main is null)
            {
                foreach (var k in keys)
                {
                    var owner = AppInstance.FindOrRegisterForKey(k);
                    if (owner.IsCurrent)
                    {
                        FirstActivation = activation;
                        owner.Activated += (_, e) => App.OnRedirected(e);
                        return false;
                    }
                    if (IsRunning(owner.ProcessId)) { main = owner; break; }
                    Log.Info($"--- start: the registered Postern (pid {owner.ProcessId}, key {k}) is gone");
                }
                if (main is null)
                {
                    // Start normally rather than hand over to nobody.
                    Log.Info("--- start: no free instance key; starting anyway");
                    FirstActivation = activation;
                    return false;
                }
            }
            key = main.Key;
            Log.Info($"--- second start ({activation.Kind}): handing over to the running Postern (pid {main.ProcessId}, key {key})");
            // The running Postern may bring its window to the front.
            Services.Desktop.Native.AllowSetForegroundWindow((int)main.ProcessId);
            // Redirect off the STA thread and wait for it here (nothing runs on this thread yet).
            var done = new ManualResetEventSlim();
            var handedOver = false;
            _ = Task.Run(async () =>
            {
                try
                {
                    await main.RedirectActivationToAsync(activation);
                    handedOver = true;
                }
                catch (Exception e)
                {
                    Log.Info("redirect failed: " + e.Message);
                }
                finally
                {
                    done.Set();
                }
            });
            if (done.Wait(TimeSpan.FromSeconds(10)) && !handedOver && !IsRunning(main.ProcessId))
            {
                Log.Info("--- start: the running Postern went away during the hand-over; starting anyway");
                FirstActivation = activation;
                return false;
            }
            return true;
        }
        catch (Exception e)
        {
            // Without the single-instance service Postern still starts (as it did before).
            Log.Info("single instance: " + e.Message);
            FirstActivation = activation;
            return false;
        }
    }

    private static bool IsRunning(uint pid)
    {
        try
        {
            using var p = System.Diagnostics.Process.GetProcessById((int)pid);
            return !p.HasExited;
        }
        catch (Exception)
        {
            return false; // not there (or ended)
        }
    }
}

/// <summary>
/// The UI thread's synchronization context. Like DispatcherQueueSynchronizationContext, except that a
/// continuation arriving after the dispatcher shut down (an await that finishes while Postern quits)
/// runs on the thread pool instead of throwing, which would end the process with a crash before it
/// could finish quitting (and start a waiting update).
/// </summary>
internal sealed class ShutdownSafeContext(DispatcherQueue queue) : SynchronizationContext
{
    public override void Post(SendOrPostCallback d, object? state)
    {
        if (!queue.TryEnqueue(() => d(state))) ThreadPool.QueueUserWorkItem(_ => d(state));
    }

    public override void Send(SendOrPostCallback d, object? state)
    {
        if (queue.HasThreadAccess) d(state);
        else throw new NotSupportedException("Send to the UI thread");
    }

    public override SynchronizationContext CreateCopy() => new ShutdownSafeContext(queue);
}
