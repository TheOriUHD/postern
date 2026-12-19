using System.Diagnostics;
using System.Text.Json.Nodes;
using Microsoft.UI.Dispatching;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Postern.App.Services;
using Postern.Core.Api;
using Postern.Core.Localization;
using Postern.Core.Settings;
using Postern.Core.State;
using Windows.ApplicationModel.DataTransfer;
using Windows.Storage;
using Windows.Storage.Pickers;

namespace Postern.App.Views.Settings;

/// <summary>
/// What every settings page shares: the session and API, the account and device settings (one
/// copy for the whole window), the snackbar, dialogs, navigation between sections and sub-pages,
/// the clipboard, the browser and the save-file picker.
/// </summary>
public sealed class SettingsContext
{
    private readonly Window _window;
    private readonly Action<string, string?, Func<Task>?, bool, int>? _toast;
    private int _latestSave;
    private bool _dialogOpen;

    internal SettingsContext(AppSession session, SettingsWindow window)
    {
        Session = session;
        _window = window;
    }

    /// <summary>
    /// A context for a dialog over another window (the pairing approval over the mail window):
    /// its notices go to <paramref name="toast"/>; section navigation is not available there.
    /// </summary>
    internal SettingsContext(AppSession session, Window window, Action<string, string?, Func<Task>?, bool, int> toast)
    {
        Session = session;
        _window = window;
        _toast = toast;
    }

    private SettingsWindow? Host => _window as SettingsWindow;

    public AppSession Session { get; }
    public PosternApiClient Api => Session.Api ?? throw new PosternApiException(null, "network", Loc.Get("SettingsCtx_NotConnected"));
    public MailState State => Session.State;
    public DispatcherQueue Ui => _window.DispatcherQueue;
    public Window Window => _window;
    /// <summary>The window handle, for file pickers.</summary>
    public nint Hwnd => WinRT.Interop.WindowNative.GetWindowHandle(_window);
    public XamlRoot? XamlRoot => (_window.Content as FrameworkElement)?.XamlRoot;

    public bool IsAdmin => State.User?.Role == "admin";
    /// <summary>The app talks to this device's own mail engine (it gets mail itself; the Hub may be away).</summary>
    public bool IsEngine => State.Hub?.Mode == "engine";
    public bool Has(string capability) => State.Hub?.Capabilities.Contains(capability) ?? false;
    /// <summary>The Hub's web address (engine mode: the Hub this device belongs to), or null.</summary>
    public string? HubUrl => State.Hub?.HubUrl ?? State.Hub?.PublicUrl;
    public string? HubHost => Uri.TryCreate(HubUrl, UriKind.Absolute, out var u) ? u.Host : null;

    // ───────────────────────────── account and device settings ──

    /// <summary>AccountSettings as the Hub sent it (defaults merged in). Empty until loaded.</summary>
    public JsonObject Account { get; private set; } = new();
    /// <summary>DeviceSettings for this device.</summary>
    public JsonObject Device { get; private set; } = new();
    public bool SettingsLoaded { get; private set; }

    /// <summary>Raised on the UI thread after the settings changed (loaded, saved, or put back after a failed save).</summary>
    public event Action? SettingsChanged;

    public async Task LoadSettingsAsync()
    {
        var s = await Api.GetJsonAsync("/api/v1/settings");
        Account = s?["account"] as JsonObject ?? new JsonObject();
        Device = s?["device"] as JsonObject ?? new JsonObject();
        SettingsLoaded = true;
        ApplyAppEffects();
        SettingsChanged?.Invoke();
    }

    public string A(string key, string fallback = "") => RuleModel.Str(Account, key) is { Length: > 0 } v ? v : fallback;
    public bool ABool(string key, bool fallback = false) => RuleModel.Bool(Account, key, fallback);
    public bool DBool(string key, bool fallback = false) => RuleModel.Bool(Device, key, fallback);

    /// <summary>
    /// Switches, choices and colours apply at once and say so only when it fails (web: useUpdateSettings):
    /// the change shows immediately; only the newest save may write its answer back; a failed save puts
    /// back what it changed.
    /// </summary>
    public async Task UpdateSettingsAsync(JsonObject? account = null, JsonObject? device = null)
    {
        var mine = ++_latestSave;
        var prevA = Account.DeepClone().AsObject();
        var prevD = Device.DeepClone().AsObject();
        if (account is not null) foreach (var (k, v) in account) Account[k] = v?.DeepClone();
        if (device is not null) foreach (var (k, v) in device) Device[k] = v?.DeepClone();
        ApplyAppEffects();
        if (account?.ContainsKey("theme") == true) ApplyTheme();
        SettingsChanged?.Invoke();
        var body = new JsonObject();
        if (account is not null) body["account"] = account.DeepClone();
        if (device is not null) body["device"] = device.DeepClone();
        try
        {
            var s = await Api.SendJsonAsync(HttpMethod.Patch, "/api/v1/settings", body);
            if (mine != _latestSave) return;
            if (s?["account"] is JsonObject na) foreach (var (k, v) in na) Account[k] = v?.DeepClone();
            if (s?["device"] is JsonObject nd) foreach (var (k, v) in nd) Device[k] = v?.DeepClone();
        }
        catch (Exception e)
        {
            if (mine == _latestSave)
            {
                if (account is not null) foreach (var (k, _) in account) Account[k] = prevA[k]?.DeepClone();
                if (device is not null) foreach (var (k, _) in device) Device[k] = prevD[k]?.DeepClone();
            }
            Toast(Loc.Format("SettingsCtx_SettingNotSaved", SettingsText.ErrorText(e)), error: true);
        }
        ApplyAppEffects();
        if (account?.ContainsKey("theme") == true) ApplyTheme();
        SettingsChanged?.Invoke();
    }

    /// <summary>
    /// The theme follows the account setting when it is changed here. On opening, the app keeps the
    /// theme it already has (the main window applies the account's theme; --theme in Debug wins).
    /// </summary>
    private void ApplyTheme()
    {
        var theme = AppTheme.Parse(RuleModel.Str(Account, "theme"));
        if (theme != AppTheme.Requested) AppTheme.Set(theme);
    }

    public Task SetAccountAsync(string key, JsonNode? value) => UpdateSettingsAsync(account: new JsonObject { [key] = value });
    public Task SetDeviceAsync(string key, JsonNode? value) => UpdateSettingsAsync(device: new JsonObject { [key] = value });

    /// <summary>What the settings change in this app right away: the theme and how times are written.</summary>
    private void ApplyAppEffects()
    {
        if (RuleModel.Str(Account, "timeFormat") is { Length: > 0 } tf) SettingsText.TimeFormat = tf;
        // The mail window follows the same settings (reading, density, swipes, shortcuts, notifications).
        Session.SetSettings(Account, Device);
    }

    // ───────────────────────────── feedback ──

    /// <summary>The snackbar at the bottom of the window. One at a time; an action (Undo) is optional.</summary>
    public void Toast(string message, string? actionLabel = null, Func<Task>? action = null, bool error = false, int? milliseconds = null) =>
        (_toast ?? Host!.ShowToast)(message, actionLabel, action, error, milliseconds ?? (error ? 7000 : action is not null ? 6000 : 4000));

    /// <summary>The quiet confirmation after a text field or form was saved.</summary>
    public void Saved(string? message = null) => Toast(message ?? Loc.Get("SettingsCtx_Saved"), milliseconds: 1800);

    /// <summary>Shows a ContentDialog over this window (one at a time) and returns the button pressed.</summary>
    public async Task<ContentDialogResult> ShowDialogAsync(ContentDialog d)
    {
        if (_dialogOpen || XamlRoot is null) return ContentDialogResult.None;
        _dialogOpen = true;
        try
        {
            d.XamlRoot = XamlRoot;
            d.RequestedTheme = (_window.Content as FrameworkElement)?.ActualTheme ?? ElementTheme.Default;
            d.Style ??= Application.Current.Resources["DefaultContentDialogStyle"] as Style;
            return await d.ShowAsync();
        }
        finally
        {
            _dialogOpen = false;
        }
    }

    /// <summary>A yes/no confirmation. The primary button is the action ("Delete"); Cancel is the default.</summary>
    public async Task<bool> ConfirmAsync(string title, string body, string primary, bool danger = false, string? cancel = null)
    {
        cancel ??= Loc.Get("SettingsUi_Cancel");
        var d = new ContentDialog
        {
            Title = title,
            Content = new TextBlock { Text = body, TextWrapping = TextWrapping.Wrap },
            PrimaryButtonText = primary,
            CloseButtonText = cancel,
            DefaultButton = ContentDialogButton.Close,
        };
        if (danger) d.PrimaryButtonStyle = Ui_DangerButtonStyle();
        return await ShowDialogAsync(d) == ContentDialogResult.Primary;
    }

    private static Style Ui_DangerButtonStyle() => SettingsUi.DangerButtonStyle;

    // ───────────────────────────── navigation ──

    /// <summary>Goes to another section (id or alias from <see cref="SettingsSections"/>).</summary>
    public void Navigate(string sectionId) { if (Host is { } h) h.Navigate(sectionId); else SettingsWindow.Open(Session, sectionId); }

    /// <summary>Opens a sub-page (rule editor, a reader) inside the current section, with a breadcrumb back.</summary>
    public void Push(string title, UIElement page) => Host?.Push(title, page);

    /// <summary>Closes the topmost sub-page.</summary>
    public void Pop() => Host?.Pop();

    /// <summary>Asks before the sub-page closes (unsaved changes); return false to stay.</summary>
    public Func<Task<bool>>? CanLeave { get; set; }

    public void CloseWindow() => _window.Close();

    /// <summary>Recounts the "needs you" badge on Sending queue (after the queue changed).</summary>
    public void QueueChanged() => Host?.QueueChanged();

    // ───────────────────────────── the system ──

    public void OpenUrl(string url)
    {
        try
        {
            Process.Start(new ProcessStartInfo(url) { UseShellExecute = true });
        }
        catch (Exception e)
        {
            Toast(Loc.Format("SettingsCtx_CouldntOpen", url, e.Message), error: true);
        }
    }

    /// <summary>The default for <see cref="Copy"/>'s message: "Copied" in the current language (null shows no message).</summary>
    public const string CopiedDefault = "\u0001copied";

    public void Copy(string text, string? message = CopiedDefault)
    {
        if (message == CopiedDefault) message = Loc.Get("SettingsCtx_Copied");
        var p = new DataPackage();
        p.SetText(text);
        Clipboard.SetContent(p);
        if (message is not null) Toast(message, milliseconds: 1800);
    }

    /// <summary>The Save dialog; null when cancelled.</summary>
    public async Task<StorageFile?> PickSaveFileAsync(string suggestedName, string extension, string typeLabel)
    {
        var picker = new FileSavePicker { SuggestedFileName = Path.GetFileNameWithoutExtension(suggestedName), SuggestedStartLocation = PickerLocationId.Downloads };
        picker.FileTypeChoices.Add(typeLabel, [extension]);
        WinRT.Interop.InitializeWithWindow.Initialize(picker, WinRT.Interop.WindowNative.GetWindowHandle(_window));
        return await picker.PickSaveFileAsync();
    }

    /// <summary>Downloads an API path into a file the person picks; says where it went.</summary>
    public async Task<bool> DownloadToFileAsync(string apiPath, string suggestedName, string extension, string typeLabel)
    {
        var file = await PickSaveFileAsync(suggestedName, extension, typeLabel);
        if (file is null) return false;
        try
        {
            await using (var s = await file.OpenStreamForWriteAsync())
            {
                s.SetLength(0);
                await Api.DownloadAsync(apiPath, s);
            }
            Toast(Loc.Format("SettingsCtx_FileSaved", file.Name));
            return true;
        }
        catch (Exception e)
        {
            Toast(Loc.Format("SettingsUi_NotSaved", SettingsText.ErrorText(e)), error: true);
            return false;
        }
    }

    /// <summary>Runs on the UI thread (events from the session arrive there already; this is for timers and callbacks).</summary>
    public void Post(Action a) => Ui.TryEnqueue(() => a());
}
