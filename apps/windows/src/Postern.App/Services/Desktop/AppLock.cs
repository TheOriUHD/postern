using Microsoft.UI.Dispatching;
using Postern.Core.Desktop;
using Postern.Core.Localization;
using Windows.Security.Credentials.UI;

namespace Postern.App.Services.Desktop;

/// <summary>
/// App Lock with Windows Hello (iOS and Mac App Lock): with the account's device setting
/// "appLock" on, Postern locks once it has been away (another app in front) for the chosen time,
/// when Windows locks or sleeps, and at start; unlocking asks Windows Hello (face, fingerprint or
/// PIN). The main window then shows its lock screen and every other Postern window is hidden.
/// Used on the UI thread.
/// </summary>
public sealed class AppLock
{
    private readonly DispatcherQueue _ui;
    private readonly DesktopGuard _guard;
    private readonly Func<nint> _mainWindow;
    private readonly DispatcherQueueTimer _timer;
    private DateTimeOffset? _awaySince;
    private bool _verifying;
    private DateTimeOffset _lastCancel = DateTimeOffset.MinValue;
    /// <summary>The Windows Hello prompt is another app in front: that doesn't count as away, nor its closing.</summary>
    private DateTimeOffset _quietUntil = DateTimeOffset.MinValue;

    /// <summary>The one App Lock of the main window (Settings asks Windows Hello through it).</summary>
    public static AppLock? Current { get; private set; }

    public AppLock(DispatcherQueue ui, DesktopGuard guard, Func<nint> mainWindow)
    {
        Current = this;
        _ui = ui;
        _guard = guard;
        _mainWindow = mainWindow;
        Enabled = DesktopSettings.AppLockSeen;
        _timer = ui.CreateTimer();
        _timer.Interval = TimeSpan.FromSeconds(2);
        _timer.Tick += (_, _) => Check();
        _guard.ForegroundChanged += _ => Check();
        _guard.SessionLocking += () => { if (Enabled) Lock("Windows locked or sleeps"); };
        _timer.Start();
    }

    /// <summary>The device setting "appLock" (followed from the account).</summary>
    public bool Enabled { get; private set; }

    public bool Locked { get; private set; }

    /// <summary>Locked or unlocked.</summary>
    public event Action? Changed;

    /// <summary>The account's setting arrived or changed. Turning it on doesn't lock at once (the user is here).</summary>
    public void SetEnabled(bool on)
    {
        if (on == Enabled) return;
        Enabled = on;
        DesktopSettings.AppLockSeen = on;
        Log.Info("app lock: " + (on ? "on" : "off"));
        if (!on && Locked) SetLocked(false);
    }

    /// <summary>At start with App Lock on (as last seen): locked before anything shows.</summary>
    public void LockAtStart()
    {
        if (Enabled) Lock("start");
    }

    /// <summary>Locks now (Ctrl+L, the palette, away long enough, Windows locked).</summary>
    public void Lock(string why)
    {
        if (!Enabled || Locked) return;
        Log.Info("app lock: locked (" + why + ")");
        // Locked on purpose: the lock screen stays until the user unlocks (no prompt right away).
        if (why == "asked") _lastCancel = DateTimeOffset.UtcNow;
        SetLocked(true);
    }

    private void Check()
    {
        var now = DateTimeOffset.UtcNow;
        if (_verifying || now < _quietUntil) return;
        if (_guard.OursInFront) _awaySince = null;
        else _awaySince ??= now;
        if (AppLockRules.ShouldLock(Enabled, Locked, _awaySince, DateTimeOffset.UtcNow, DesktopSettings.AppLockAfter))
            Lock("away");
    }

    private void SetLocked(bool locked)
    {
        Locked = locked;
        if (locked) _guard.HideAllBut(_mainWindow());
        else _guard.RestoreHidden();
        Changed?.Invoke();
    }

    /// <summary>Whether Windows Hello (face, fingerprint or a PIN) is set up on this computer.</summary>
    public static async Task<bool> AvailableAsync()
    {
        try
        {
            return await UserConsentVerifier.CheckAvailabilityAsync() == UserConsentVerifierAvailability.Available;
        }
        catch (Exception e)
        {
            Log.Info("app lock: Windows Hello: " + e.Message);
            return false;
        }
    }

    /// <summary>Asks Windows Hello; unlocks when it agrees. <paramref name="automatic"/>: shown by itself (not after a cancel just now).</summary>
    public async Task<bool> UnlockAsync(bool automatic = false)
    {
        if (!Locked) return true;
        if (_verifying) return false;
        if (automatic && DateTimeOffset.UtcNow - _lastCancel < TimeSpan.FromSeconds(30)) return false;
        var ok = await VerifyAsync(Loc.Get("AppLock_Reason"));
        if (ok)
        {
            Log.Info("app lock: unlocked");
            _awaySince = null;
            SetLocked(false);
        }
        else _lastCancel = DateTimeOffset.UtcNow;
        return ok;
    }

    /// <summary>Asks Windows Hello for the main window (turning App Lock on or off asks too).</summary>
    public async Task<bool> VerifyAsync(string reason)
    {
        if (_verifying) return false;
        _verifying = true;
        try
        {
            var r = await UserConsentVerifierInterop.RequestVerificationForWindowAsync(_mainWindow(), reason);
            Log.Info("app lock: Windows Hello said " + r);
            // Windows Hello was removed (or turned off by policy) since App Lock was turned on: the
            // lock can't be kept without locking the user out for good (iPhone: no passcode, no lock).
            if (Locked && r is UserConsentVerificationResult.DeviceNotPresent or UserConsentVerificationResult.NotConfiguredForUser or UserConsentVerificationResult.DisabledByPolicy)
            {
                Log.Info("app lock: Windows Hello isn't set up on this computer, unlocking");
                return true;
            }
            return r == UserConsentVerificationResult.Verified;
        }
        catch (Exception e)
        {
            Log.Info("app lock: Windows Hello failed: " + e.Message);
            return false;
        }
        finally
        {
            _verifying = false;
            _awaySince = null;
            _quietUntil = DateTimeOffset.UtcNow.AddSeconds(3);
        }
    }
}
