using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Input;
using Postern.App.Services;
using Postern.Core.Api;
using Postern.Core.Compose;
using Postern.Core.Localization;
using Postern.Core.Models;
using Windows.System;

namespace Postern.App.Views.Compose;

/// <summary>
/// To, Cc or Bcc (web Recipients.tsx): addresses as chips, typing with contact suggestions
/// (GET /contacts), commas, semicolons, Enter or leaving the field turn the text into chips,
/// a click on a chip or Backspace in the empty box takes one back to edit, and a pasted address
/// or list becomes chips at once. Something that
/// is not an address stays as a red chip, so nothing typed is lost and Send can point at it.
/// AutomationIds: &lt;id&gt; (the text box), &lt;id&gt;Chip (Name = address), &lt;id&gt;ChipRemove.
/// </summary>
internal sealed class RecipientField : Grid
{
    private readonly AppSession _s;
    private readonly ThemeBrushes _brushes;
    private readonly string _id;
    private readonly WrapPanel _wrap = new() { VerticalAlignment = VerticalAlignment.Center };
    private readonly AutoSuggestBox _box;
    private readonly TextBlock _error = new() { FontSize = 12, TextWrapping = TextWrapping.Wrap, Visibility = Visibility.Collapsed, Margin = new Thickness(0, 0, 0, 6) };
    private readonly List<Address> _items = [];
    private CancellationTokenSource? _lookup;
    private bool _choosing;
    private string _last = "";

    public RecipientField(AppSession s, ThemeBrushes brushes, string label, string id, UIElement? trailing = null)
    {
        _s = s;
        _brushes = brushes;
        _id = id;
        ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(64) });
        ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
        RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
        MinHeight = 44;
        Padding = new Thickness(16, 4, 8, 4);

        var caption = new TextBlock { Text = label, VerticalAlignment = VerticalAlignment.Top, Margin = new Thickness(0, 10, 0, 0) };
        brushes.Set(caption, TextBlock.ForegroundProperty, "TextFillColorSecondaryBrush");
        Children.Add(caption);

        _box = new AutoSuggestBox { MinWidth = 160, UpdateTextOnSelect = false, VerticalAlignment = VerticalAlignment.Center };
        ThemeBrushes.Flat(_box);
        AutomationProperties.SetAutomationId(_box, id);
        AutomationProperties.SetName(_box, label);
        _box.TextChanged += OnTextChanged;
        _box.SuggestionChosen += (_, e) =>
        {
            _choosing = true;
            if (e.SelectedItem is Suggestion sug) AddAddress(sug.Address);
            _box.Text = "";
            _box.ItemsSource = null;
            _choosing = false;
        };
        _box.QuerySubmitted += (_, e) =>
        {
            if (e.ChosenSuggestion is Suggestion sug)
            {
                AddAddress(sug.Address);
                _box.Text = "";
            }
            else Commit();
            _box.ItemsSource = null;
        };
        _box.LostFocus += (_, _) =>
        {
            // After a click on a suggestion has been handled (it empties the box first).
            DispatcherQueue.TryEnqueue(Microsoft.UI.Dispatching.DispatcherQueuePriority.Low, () =>
            {
                if (!_choosing && XamlRoot is not null && !IsInside(FocusManager.GetFocusedElement(XamlRoot) as DependencyObject)) Commit();
            });
        };
        _box.AddHandler(PreviewKeyDownEvent, new KeyEventHandler(OnPreviewKey), true);
        _wrap.Children.Add(_box);
        SetColumn(_wrap, 1);
        Children.Add(_wrap);

        if (trailing is not null)
        {
            SetColumn((FrameworkElement)trailing, 2);
            Children.Add(trailing);
        }
        brushes.Set(_error, TextBlock.ForegroundProperty, "SystemFillColorCriticalBrush");
        AutomationProperties.SetAutomationId(_error, id + "Error");
        SetRow(_error, 1);
        SetColumn(_error, 1);
        Children.Add(_error);
    }

    /// <summary>Raised when the person added or removed an address.</summary>
    public event Action? Changed;

    public IReadOnlyList<Address> Value => _items;

    private Func<string, bool>? _isExternal;
    private string? _externalTip;

    /// <summary>
    /// Marks addresses outside the sender's organisation (amber outline and icon, tooltip
    /// <paramref name="tip"/>); null turns the marking off. Rebuilds the chips only when it changed.
    /// </summary>
    public void SetExternal(Func<string, bool>? isExternal, string? tip)
    {
        var before = _items.Select(a => _isExternal?.Invoke(a.Email) == true).ToList();
        _isExternal = isExternal;
        _externalTip = tip;
        if (!before.SequenceEqual(_items.Select(a => _isExternal?.Invoke(a.Email) == true))) Rebuild();
    }

    public string PendingText => _box.Text;

    public void SetValue(IEnumerable<Address> list)
    {
        _items.Clear();
        _items.AddRange(list);
        Rebuild();
    }

    /// <summary>Turns typed text into chips. True when there was any.</summary>
    public bool Commit()
    {
        var text = _box.Text;
        if (string.IsNullOrWhiteSpace(text)) return false;
        _box.Text = "";
        AddText(text);
        return true;
    }

    public void FocusInput() => _box.Focus(FocusState.Programmatic);

    private bool IsInside(DependencyObject? d)
    {
        for (; d is not null; d = Microsoft.UI.Xaml.Media.VisualTreeHelper.GetParent(d))
            if (ReferenceEquals(d, _box)) return true;
        return false;
    }

    public void SetError(string? message)
    {
        _error.Text = message ?? "";
        _error.Visibility = string.IsNullOrEmpty(message) ? Visibility.Collapsed : Visibility.Visible;
    }

    public void RefreshTheme() => Rebuild();

    private void AddText(string text)
    {
        var (valid, invalid) = Addresses.ParseList(text);
        var changed = false;
        foreach (var a in valid) changed |= Add(a);
        foreach (var raw in invalid) changed |= Add(new Address { Email = raw.Trim() });
        if (changed) Done();
    }

    private void AddAddress(Address a)
    {
        if (Add(a)) Done();
    }

    private bool Add(Address a)
    {
        if (a.Email.Length == 0 || _items.Any(x => string.Equals(x.Email, a.Email, StringComparison.OrdinalIgnoreCase))) return false;
        _items.Add(a);
        return true;
    }

    private void Done()
    {
        SetError(null);
        Rebuild();
        Changed?.Invoke();
    }

    private void Remove(Address a)
    {
        _items.Remove(a);
        Done();
    }

    private void Rebuild()
    {
        while (_wrap.Children.Count > 1) _wrap.Children.RemoveAt(0);
        for (var i = 0; i < _items.Count; i++) _wrap.Children.Insert(i, Chip(_items[i]));
    }

    private Border Chip(Address a)
    {
        var valid = Addresses.IsValidEmail(a.Email);
        var text = new TextBlock { Text = a.Display, FontSize = 13, VerticalAlignment = VerticalAlignment.Center, MaxWidth = 260, TextTrimming = TextTrimming.CharacterEllipsis };
        var x = new Button
        {
            Content = new FontIcon { Glyph = "", FontSize = 8 },
            Width = 20,
            Height = 20,
            Padding = new Thickness(0),
            MinWidth = 0,
            MinHeight = 0,
            CornerRadius = new CornerRadius(10),
            BorderThickness = new Thickness(0),
            Background = Ui.Transparent,
            VerticalAlignment = VerticalAlignment.Center,
            IsTabStop = false,
        };
        AutomationProperties.SetName(x, Loc.Format("Compose_RemoveFile", a.Email));
        AutomationProperties.SetAutomationId(x, _id + "ChipRemove");
        x.Click += (_, _) => Remove(a);
        var external = valid && _isExternal?.Invoke(a.Email) == true;
        var row = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 2 };
        if (external)
        {
            var icon = new FontIcon { Glyph = "\uE774", FontSize = 11, Margin = new Thickness(0, 0, 4, 0), VerticalAlignment = VerticalAlignment.Center };
            _brushes.Set(icon, FontIcon.ForegroundProperty, "SystemFillColorCautionBrush");
            row.Children.Add(icon);
        }
        row.Children.Add(text);
        row.Children.Add(x);
        var chip = new Border
        {
            Child = row,
            CornerRadius = new CornerRadius(12),
            Padding = new Thickness(10, 2, 3, 2),
            BorderThickness = new Thickness(1),
            Height = 26,
        };
        _brushes.Set(chip, Border.BackgroundProperty, valid ? "ControlFillColorSecondaryBrush" : "SystemFillColorCriticalBackgroundBrush");
        _brushes.Set(chip, Border.BorderBrushProperty, !valid ? "SystemFillColorCriticalBrush" : external ? "SystemFillColorCautionBrush" : "ControlStrokeColorDefaultBrush");
        if (!valid) _brushes.Set(text, TextBlock.ForegroundProperty, "SystemFillColorCriticalBrush");
        ToolTipService.SetToolTip(chip, !valid ? Loc.Format("Compose_ChipInvalid", a.Email) : external && _externalTip is { } tip ? Addresses.Format(a) + "\n" + tip : Addresses.Format(a));
        AutomationProperties.SetAutomationId(chip, _id + "Chip");
        AutomationProperties.SetName(chip, a.Email);
        if (external && _externalTip is { } help) AutomationProperties.SetHelpText(chip, help);
        chip.Tapped += (_, e) =>
        {
            for (var d = e.OriginalSource as DependencyObject; d is not null; d = Microsoft.UI.Xaml.Media.VisualTreeHelper.GetParent(d))
                if (ReferenceEquals(d, x)) return;
            // Edit: the address goes back into the box, after what was there became a chip.
            Commit();
            _items.Remove(a);
            Rebuild();
            _box.Text = Addresses.Format(a);
            FocusInput();
            Changed?.Invoke();
        };
        return chip;
    }

    private void OnPreviewKey(object sender, KeyRoutedEventArgs e)
    {
        if (e.Key == VirtualKey.Back && _box.Text.Length == 0 && _items.Count > 0)
        {
            // Backspace in the empty box: the last address comes back as text to change.
            var last = _items[^1];
            _items.RemoveAt(_items.Count - 1);
            Rebuild();
            _box.Text = Addresses.Format(last);
            Changed?.Invoke();
            e.Handled = true;
        }
        else if (e.Key == VirtualKey.Tab && _box.Text.Trim().Length > 0)
        {
            Commit();
        }
    }

    private async void OnTextChanged(AutoSuggestBox sender, AutoSuggestBoxTextChangedEventArgs e)
    {
        var text = sender.Text;
        var previous = _last;
        _last = text;
        if (e.Reason != AutoSuggestionBoxTextChangeReason.UserInput) return;
        // A paste (several characters at once; typing can deliver two) of whole addresses, or a
        // space after one, turns into chips straight away. Spaces inside a name don't.
        var pasted = text.Length - previous.Length > 3;
        var spaced = text.EndsWith(' ') && text.Count(c => c == '<') == text.Count(c => c == '>');
        if ((pasted || spaced) && Addresses.ParseList(text) is { Valid.Count: > 0, Invalid.Count: 0 })
        {
            sender.Text = "";
            AddText(text);
            await LookupAsync("");
            return;
        }
        // A separator typed or a list pasted: what is before the last separator becomes chips.
        var cut = text.LastIndexOfAny([',', ';', '\n']);
        if (cut >= 0 && Addresses.SplitList(text[..cut]).Count > 0)
        {
            var before = text[..cut];
            var quotes = before.Count(c => c == '"');
            var opens = before.Count(c => c == '<') - before.Count(c => c == '>');
            if (quotes % 2 == 0 && opens <= 0)
            {
                sender.Text = text[(cut + 1)..].TrimStart();
                AddText(before);
                text = sender.Text;
            }
        }
        await LookupAsync(text.Trim());
    }

    private async Task LookupAsync(string q)
    {
        _lookup?.Cancel();
        if (q.Length == 0 || _s.Api is not { } api)
        {
            _box.ItemsSource = null;
            return;
        }
        var cts = _lookup = new CancellationTokenSource();
        try
        {
            await Task.Delay(120, cts.Token);
            var r = await api.GetJsonAsync("/api/v1/contacts?q=" + Uri.EscapeDataString(q) + "&limit=8", cts.Token);
            if (cts.IsCancellationRequested) return;
            var list = new List<Suggestion>();
            foreach (var c in (r?["contacts"] as JsonArray ?? []).OfType<JsonObject>())
            {
                var name = (string?)c["name"];
                foreach (var em in (c["emails"] as JsonArray ?? []).Select(x => (string?)x).OfType<string>())
                {
                    if (_items.Any(i => string.Equals(i.Email, em, StringComparison.OrdinalIgnoreCase))) continue;
                    list.Add(new Suggestion(string.IsNullOrWhiteSpace(name) ? new Address { Email = em } : new Address { Name = name, Email = em }, (bool?)c["vip"] == true));
                }
            }
            _box.ItemsSource = list.Take(8).ToList();
            _box.IsSuggestionListOpen = list.Count > 0 && FocusManager.GetFocusedElement(XamlRoot) is not null;
        }
        catch (OperationCanceledException)
        {
        }
        catch (PosternApiException e)
        {
            Log.Info("contacts: " + e.Message);
        }
    }

    /// <summary>One contact address in the suggestion list ("Name &lt;email&gt;", ★ for VIPs).</summary>
    private sealed record Suggestion(Address Address, bool Vip)
    {
        public override string ToString() => (Vip ? "★ " : "") + (string.IsNullOrEmpty(Address.Name) ? Address.Email : $"{Address.Name} <{Address.Email}>");
    }
}
