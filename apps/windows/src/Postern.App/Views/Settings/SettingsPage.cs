using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Postern.Core.Settings;

namespace Postern.App.Views.Settings;

/// <summary>
/// A settings section's page. Built in code in the constructor (call <see cref="NewPage"/>);
/// <see cref="Hook"/> subscribes to session or settings events only while the page is on screen.
/// </summary>
public abstract class SettingsPage : UserControl
{
    private readonly List<(Action Attach, Action Detach)> _hooks = [];
    // Attached from the start, so nothing that happens before the page first loads is missed
    // (e.g. the settings arriving); detached while the page is off screen.
    private bool _attached = true;

    protected SettingsPage(SettingsContext ctx)
    {
        Ctx = ctx;
        Loaded += (_, _) =>
        {
            if (_attached) return;
            _attached = true;
            foreach (var h in _hooks) h.Attach();
        };
        Unloaded += (_, _) =>
        {
            if (!_attached) return;
            _attached = false;
            foreach (var h in _hooks) h.Detach();
        };
    }

    protected SettingsContext Ctx { get; }

    /// <summary>Lays out the page (title, description) and makes it this control's content.</summary>
    protected PageBuilder NewPage(string title, string? description = null)
    {
        var p = SettingsUi.Page(title, description);
        Content = p.Root;
        return p;
    }

    /// <summary>Subscribes while on screen: e.g. Hook(() => Ctx.SettingsChanged += Render, () => Ctx.SettingsChanged -= Render).</summary>
    protected void Hook(Action attach, Action detach)
    {
        _hooks.Add((attach, detach));
        if (_attached) attach();
    }

    /// <summary>Called each time the section is shown (also when it was already built).</summary>
    public virtual void OnShown() { }
}

/// <summary>
/// Loads something for a settings page and shows its states in <see cref="View"/> (web: useLoad +
/// Loaded / HubPart): a spinner, the content, "Couldn't load … Try again", "Your Hub can't be
/// reached" (this device gets mail itself and the Hub is away; reloads by itself when the Hub is
/// back), or "Not available on this Hub yet" (HTTP 501). A failed reload keeps the data and shows the error above it.
/// </summary>
public sealed class Loader<T> where T : class
{
    private readonly SettingsContext _ctx;
    private readonly string _what;
    private readonly Func<Task<T>> _fetch;
    private readonly Func<T, UIElement> _render;
    private readonly string? _notAvailable;
    private readonly string? _hubOfflineWhat;
    private int _generation;
    private bool _wasOffline;

    /// <param name="what">"your devices": used in "Couldn't load your devices."</param>
    /// <param name="notAvailable">the words for "Your Hub doesn't have {what} yet" when the Hub answers 501; null shows the error instead.</param>
    public Loader(SettingsContext ctx, string what, Func<Task<T>> fetch, Func<T, UIElement> render, string? notAvailable = null, string? hubOfflineWhat = null)
    {
        _ctx = ctx;
        _what = what;
        _fetch = fetch;
        _render = render;
        _notAvailable = notAvailable;
        _hubOfflineWhat = hubOfflineWhat;
        View.Loaded += (_, _) => _ctx.Session.ConnectionChanged += OnConnection;
        View.Unloaded += (_, _) => _ctx.Session.ConnectionChanged -= OnConnection;
    }

    /// <summary>Put this where the content goes.</summary>
    public ContentControl View { get; } = new() { HorizontalContentAlignment = HorizontalAlignment.Stretch, IsTabStop = false };
    public T? Data { get; private set; }
    public Exception? Error { get; private set; }
    public bool Loading { get; private set; }
    /// <summary>Raised after data arrived (first load and reloads).</summary>
    public event Action<T>? Arrived;

    public async void Reload()
    {
        var mine = ++_generation;
        Loading = true;
        Error = null;
        if (Data is null) View.Content = SettingsUi.Spinner();
        try
        {
            var data = await _fetch();
            if (mine != _generation) return;
            Data = data;
            Loading = false;
            Render();
            Arrived?.Invoke(data);
        }
        catch (Exception e)
        {
            if (mine != _generation) return;
            Loading = false;
            Error = e;
            Render();
        }
    }

    /// <summary>Changes the loaded data in place (after adding or removing an item) and shows it again.</summary>
    public void SetData(T data)
    {
        Data = data;
        Render();
    }

    public void Update(Func<T, T> change)
    {
        if (Data is not null) SetData(change(Data));
    }

    /// <summary>Shows the current state again (e.g. after the settings changed).</summary>
    public void Render()
    {
        var e = Error;
        if (e is not null && _notAvailable is not null && SettingsText.IsNotImplemented(e))
        {
            View.Content = SettingsUi.NotAvailable(_notAvailable);
            return;
        }
        if (e is not null && _ctx.IsEngine && SettingsText.IsHubUnreachable(e))
        {
            View.Content = SettingsUi.HubOffline(_ctx, _hubOfflineWhat, Reload);
            return;
        }
        if (Data is null)
        {
            View.Content = e is not null ? SettingsUi.LoadError(_what, e, Reload) : SettingsUi.Spinner();
            return;
        }
        var content = _render(Data);
        if (e is null)
        {
            View.Content = content;
            return;
        }
        var sp = new StackPanel { Spacing = 12 };
        sp.Children.Add(SettingsUi.LoadError(_what, e, Reload));
        sp.Children.Add(content);
        View.Content = sp;
    }

    private void OnConnection()
    {
        var offline = !_ctx.Session.HubOnline;
        if (_wasOffline && !offline && Error is not null) _ctx.Post(Reload);
        _wasOffline = offline;
    }
}
