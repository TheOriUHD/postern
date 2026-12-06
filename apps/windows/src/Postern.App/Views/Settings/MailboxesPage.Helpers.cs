using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Input;
using Microsoft.UI.Xaml.Media;
using Postern.Core.Settings;

namespace Postern.App.Views.Settings;

/// <summary>
/// Changes shown at once over the synced state (web: mc.store.upsert before the request): each
/// change applies to the entity until the change feed has caught up with it, or until a while after
/// its request settled. A failed request takes its change back.
/// </summary>
internal sealed class Optimistic<T> where T : class
{
    internal sealed class Entry
    {
        public required string Id { get; init; }
        public required Func<T?, T?> Apply { get; init; }
        public required Func<T?, bool> CaughtUp { get; init; }
        public bool Pending { get; set; } = true;
        public DateTime At { get; set; } = DateTime.UtcNow;
    }

    private static readonly TimeSpan Linger = TimeSpan.FromSeconds(20);
    private readonly List<Entry> _entries = [];
    private readonly Func<T, string> _id;

    public Optimistic(Func<T, string> id) => _id = id;

    /// <summary>A change: <paramref name="apply"/> gets the entity (null when it doesn't exist yet) and returns it changed (null: removed).</summary>
    public Entry Add(string id, Func<T?, T?> apply, Func<T?, bool> caughtUp)
    {
        var e = new Entry { Id = id, Apply = apply, CaughtUp = caughtUp };
        _entries.Add(e);
        return e;
    }

    /// <summary>The request worked: the change stays until the feed has it.</summary>
    public void Settled(Entry e)
    {
        e.Pending = false;
        e.At = DateTime.UtcNow;
    }

    /// <summary>The request failed: the change is taken back.</summary>
    public void Drop(Entry e) => _entries.Remove(e);

    /// <summary>The state with the changes applied, sorted with <paramref name="order"/>.</summary>
    public List<T> Merge(IReadOnlyList<T> state, Func<IEnumerable<T>, IEnumerable<T>> order)
    {
        var byId = new Dictionary<string, T?>();
        var ids = new List<string>();
        foreach (var s in state)
        {
            var id = _id(s);
            if (byId.TryAdd(id, s)) ids.Add(id);
        }
        var now = DateTime.UtcNow;
        _entries.RemoveAll(e => !e.Pending && (e.CaughtUp(byId.GetValueOrDefault(e.Id)) || now - e.At > Linger));
        foreach (var e in _entries)
        {
            if (!byId.ContainsKey(e.Id)) ids.Add(e.Id);
            byId[e.Id] = e.Apply(byId.GetValueOrDefault(e.Id));
        }
        return [.. order(ids.Distinct().Select(i => byId.GetValueOrDefault(i)).OfType<T>())];
    }
}

/// <summary>
/// Keeps a panel's children in step with a keyed list without rebuilding what didn't change: a
/// row is built again only when its signature changed and nothing in it has the keyboard focus
/// (so a field being typed in is never thrown away by a live update).
/// </summary>
internal sealed class KeyedRows
{
    private readonly Panel _panel;
    private Dictionary<string, (string Sig, FrameworkElement El)> _rows = [];

    public KeyedRows(Panel panel) => _panel = panel;

    public void Sync(IEnumerable<(string Key, string Sig, Func<FrameworkElement> Build)> items)
    {
        var next = new Dictionary<string, (string Sig, FrameworkElement El)>();
        var order = new List<FrameworkElement>();
        foreach (var (key, sig, build) in items)
        {
            if (next.ContainsKey(key)) continue;
            if (_rows.TryGetValue(key, out var old) && (old.Sig == sig || SettingsKit.FocusWithin(old.El)))
            {
                next[key] = old;
                order.Add(old.El);
                continue;
            }
            var el = build();
            next[key] = (sig, el);
            order.Add(el);
        }
        _rows = next;
        var children = _panel.Children;
        for (var i = children.Count - 1; i >= 0; i--)
            if (!order.Contains(children[i])) children.RemoveAt(i);
        for (var i = 0; i < order.Count; i++)
        {
            if (i < children.Count && ReferenceEquals(children[i], order[i])) continue;
            var at = children.IndexOf(order[i]);
            if (at >= 0) children.RemoveAt(at);
            children.Insert(i, order[i]);
        }
    }

    /// <summary>The row now shows <paramref name="sig"/> (after the person changed it there), so it isn't rebuilt for that.</summary>
    public void SetSig(string key, string sig)
    {
        if (_rows.TryGetValue(key, out var r)) _rows[key] = (sig, r.El);
    }

    public FrameworkElement? Get(string key) => _rows.TryGetValue(key, out var r) ? r.El : null;
}

/// <summary>Small pieces shared by the Mailboxes, Identities, Spaces and Tags pages.</summary>
internal static class SettingsKit
{
    public static bool FocusWithin(DependencyObject root)
    {
        if (root is not UIElement u || u.XamlRoot is null) return false;
        var f = FocusManager.GetFocusedElement(u.XamlRoot) as DependencyObject;
        while (f is not null)
        {
            if (ReferenceEquals(f, root)) return true;
            f = VisualTreeHelper.GetParent(f);
        }
        return false;
    }

    /// <summary>
    /// The web's useConfirm: the dialog stays open (busy) while <paramref name="run"/> works, says
    /// why when it failed (and stays open), and shows <paramref name="done"/> when it worked.
    /// Cancel is the default button.
    /// </summary>
    public static async Task<bool> ConfirmRunAsync(SettingsContext ctx, string title, string body, string primary, bool danger, string? done, Func<Task> run)
    {
        var err = SettingsUi.Info(null, "", InfoBarSeverity.Error, id: "settings-confirm-error");
        err.IsOpen = false;
        var content = SettingsUi.VStack(12, SettingsUi.Text(body), err);
        var d = SettingsUi.Dialog(title, content, primary, danger: danger, width: 420);
        d.DefaultButton = ContentDialogButton.Close;
        var ok = false;
        SettingsUi.OnPrimary(d, async () =>
        {
            try
            {
                await run();
                ok = true;
                return true;
            }
            catch (Exception e)
            {
                err.Message = SettingsText.ErrorText(e);
                err.IsOpen = true;
                return false;
            }
        });
        await ctx.ShowDialogAsync(d);
        if (ok && done is not null) ctx.Toast(done);
        return ok;
    }

    /// <summary>A form label over a control (in dialogs).</summary>
    public static StackPanel Field(string label, UIElement control, TextBlock? hint = null)
    {
        var l = SettingsUi.Text(label, "BodyStrongTextBlockStyle");
        return SettingsUi.VStack(6, l, control, hint);
    }

    /// <summary>A row of controls aligned to the right.</summary>
    public static StackPanel RightRow(double spacing, params UIElement?[] items)
    {
        var sp = SettingsUi.HStack(spacing, items);
        sp.HorizontalAlignment = HorizontalAlignment.Right;
        return sp;
    }

    /// <summary>New positions for a list after moving item <paramref name="index"/> by one: (item, new sortOrder) for every item whose number changes.</summary>
    public static List<(T Item, int Order)> Reorder<T>(IReadOnlyList<T> items, int index, int by, Func<T, int> sortOrder)
    {
        var list = items.ToList();
        var j = index + by;
        if (index < 0 || j < 0 || index >= list.Count || j >= list.Count) return [];
        (list[index], list[j]) = (list[j], list[index]);
        var changes = new List<(T, int)>();
        for (var i = 0; i < list.Count; i++)
            if (sortOrder(list[i]) != i) changes.Add((list[i], i));
        return changes;
    }

    /// <summary>The request ran into the app's own 60 s timeout (the Hub may still finish it).</summary>
    public static bool IsTimeout(Exception e) =>
        e is Postern.Core.Api.PosternApiException { Code: "network" or "timeout" } a && (a.InnerException is TaskCanceledException or TimeoutException || a.Code == "timeout");
}
