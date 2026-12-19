using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Controls.Primitives;
using Microsoft.UI.Xaml.Media;
using Postern.App.Views.Compose;
using Postern.Core.Compose;
using Postern.Core.Localization;

namespace Postern.App.Views;

/// <summary>
/// The format bar (font, size, marks, colours, lists and indent, alignment, quote, link, More
/// formatting: code, sub/superscript, rule, tables, plain text) and the plain-text switch
/// (docs/dev/COMPOSE-HTML.md §4, §7). AutomationIds: ComposeFormat* (Font, Size, Bold, Italic,
/// Underline, Strike, TextColor, Highlight, Bullets, Numbers, Outdent, Indent, Align, Quote, Link,
/// Clear, More).
/// </summary>
public sealed partial class ComposeWindow
{
    private readonly Dictionary<string, ToggleButton> _format = [];
    private readonly List<Control> _formatControls = [];
    private bool _syncingFormat;
    private FormatState _formatState = new(false, false, false, false, false, false, false, false);
    private TextBlock? _fontLabel, _sizeLabel;
    private ScrollViewer? _formatScroll;
    private FontIcon? _alignIcon;
    /// <summary>The signature and quote lines added on switching to plain text: taken off again on switching back while they are unchanged.</summary>
    private string _plainSuffix = "";
    private bool _plainWarned;

    private static readonly (string Hex, string Name)[] TextColors =
    [
        ("#c00000", "Compose_ColorDarkRed"), ("#ff0000", "Compose_ColorRed"), ("#ffc000", "Compose_ColorOrange"), ("#ffff00", "Compose_ColorYellow"),
        ("#92d050", "Compose_ColorLightGreen"), ("#00b050", "Compose_ColorGreen"), ("#00b0f0", "Compose_ColorLightBlue"), ("#0070c0", "Compose_ColorBlue"),
        ("#002060", "Compose_ColorDarkBlue"), ("#7030a0", "Compose_ColorPurple"), ("#7f7f7f", "Compose_ColorGray"), ("#404040", "Compose_ColorDarkGray"),
    ];

    private static readonly (string Hex, string Name)[] HighlightColors =
    [
        ("#ffff00", "Compose_ColorYellow"), ("#00ff00", "Compose_ColorBrightGreen"), ("#00ffff", "Compose_ColorTurquoise"),
        ("#ff00ff", "Compose_ColorPink"), ("#ffc000", "Compose_ColorOrange"), ("#d9d9d9", "Compose_ColorLightGray"),
    ];

    private static bool German => Loc.Culture.TwoLetterISOLanguageName == "de";

    internal static string FontName(ComposeFont f) => German ? f.NameDe : f.NameEn;

    internal static string SizeName(ComposeFontSize s) => German ? s.NameDe : s.NameEn;

    private UIElement FormatBar()
    {
        var bar = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 2, Padding = new Thickness(10, 4, 10, 4) };
        Id(bar, "ComposeFormatBar", Loc.Get("Compose_Formatting"));
        T Add<T>(T c, string key, string label, string keys) where T : Control
        {
            Id(c, "ComposeFormat" + key, label);
            ToolTipService.SetToolTip(c, keys.Length > 0 ? Loc.Format("Compose_TipWithKeys", label, keys) : label);
            _formatControls.Add(c);
            bar.Children.Add(c);
            return c;
        }
        ToggleButton Toggle(string key, string glyph, string label, string keys, Action act)
        {
            // Segoe Fluent Icons has no numbered-list glyph that renders everywhere: "1." in text instead.
            object content = glyph.Length > 0 ? Icon(glyph, 14) : new TextBlock { Text = "1.", FontSize = 13, FontWeight = Microsoft.UI.Text.FontWeights.SemiBold, Margin = new Thickness(1, -1, 1, 0) };
            var b = Add(new ToggleButton { Content = content, Padding = new Thickness(7, 5, 7, 5), Background = Ui.Transparent, BorderThickness = new Thickness(0), IsTabStop = true }, key, label, keys);
            b.Click += (_, _) =>
            {
                if (_syncingFormat) return;
                act();
                if (key != "Link") _editor.Refocus();
            };
            _format[key] = b;
            return b;
        }
        Button Plain(string key, string glyph, string label, string keys, Action act)
        {
            var b = Add(new Button { Content = Icon(glyph, 14), Padding = new Thickness(7, 5, 7, 5), Background = Ui.Transparent, BorderThickness = new Thickness(0) }, key, label, keys);
            b.Click += (_, _) =>
            {
                act();
                _editor.Refocus();
            };
            return b;
        }
        DropDownButton Drop(string key, object content, string label, string keys, FlyoutBase flyout)
        {
            var b = Add(new DropDownButton { Content = content, Flyout = flyout, Padding = new Thickness(8, 4, 6, 4), Background = Ui.Transparent, BorderThickness = new Thickness(0) }, key, label, keys);
            return b;
        }
        void Sep()
        {
            var s = new Border { Width = 1, Margin = new Thickness(4, 6, 4, 6) };
            _brushes.Set(s, Border.BackgroundProperty, "DividerStrokeColorDefaultBrush");
            bar.Children.Add(s);
        }

        // Font and size (§4)
        _fontLabel = new TextBlock { Text = Loc.Get("Compose_FmtFontDefault"), Width = 92, TextTrimming = TextTrimming.CharacterEllipsis, FontSize = 13 };
        var fontMenu = new MenuFlyout();
        fontMenu.Opening += (_, _) => BuildFontMenu(fontMenu);
        Drop("Font", _fontLabel, Loc.Get("Compose_FmtFont"), "", fontMenu);
        _sizeLabel = new TextBlock { Text = SizeName(ComposeFonts.Sizes[1]), MinWidth = 44, FontSize = 13 };
        var sizeMenu = new MenuFlyout();
        sizeMenu.Opening += (_, _) => BuildSizeMenu(sizeMenu);
        Drop("Size", _sizeLabel, Loc.Get("Compose_FmtSize"), "", sizeMenu);
        Sep();
        Toggle("Bold", "\uE8DD", Loc.Get("Compose_FmtBold"), Ctrl("B"), () => _editor.Exec("bold"));
        Toggle("Italic", "\uE8DB", Loc.Get("Compose_FmtItalic"), Ctrl("I"), () => _editor.Exec("italic"));
        Toggle("Underline", "\uE8DC", Loc.Get("Compose_FmtUnderline"), Ctrl("U"), () => _editor.Exec("underline"));
        Toggle("Strike", "\uEDE0", Loc.Get("Compose_FmtStrike"), "", () => _editor.Exec("strikeThrough"));
        Drop("TextColor", Icon("\uE8D3", 14), Loc.Get("Compose_FmtTextColor"), "", Palette(TextColors, "Compose_ColorAutomatic", _editor.SetColor, "ComposeTextColor"));
        Drop("Highlight", Icon("\uE7E6", 14), Loc.Get("Compose_FmtHighlight"), "", Palette(HighlightColors, "Compose_HighlightNone", _editor.SetHighlight, "ComposeHighlight"));
        Sep();
        Toggle("Bullets", "\uE8FD", Loc.Get("Compose_FmtBullets"), "", () => _editor.Exec("insertUnorderedList"));
        Toggle("Numbers", "", Loc.Get("Compose_FmtNumbers"), "", () => _editor.Exec("insertOrderedList"));
        Plain("Outdent", "\uE290", Loc.Get("Compose_FmtOutdent"), Loc.Format("Compose_CtrlKey", "Shift+M"), () => _editor.Indent(true));
        Plain("Indent", "\uE291", Loc.Get("Compose_FmtIndent"), Ctrl("M"), () => _editor.Indent(false));
        _alignIcon = Icon("\uE8E4", 14);
        var alignMenu = new MenuFlyout();
        alignMenu.Opening += (_, _) => BuildAlignMenu(alignMenu);
        Drop("Align", _alignIcon, Loc.Get("Compose_FmtAlign"), "", alignMenu);
        Sep();
        Toggle("Quote", "\uE9B2", Loc.Get("Compose_FmtQuote"), "", _editor.ToggleQuoteBlock);
        Toggle("Link", "\uE71B", Loc.Get("Compose_FmtLink"), Ctrl("K"), () => _ = AddLinkAsync());
        // Table and emoji, in view (the table also stays in More).
        var table = Add(new Button { Content = Icon("\uE80A", 14), Padding = new Thickness(7, 5, 7, 5), Background = Ui.Transparent, BorderThickness = new Thickness(0) }, "InsertTable", Loc.Get("Compose_TableTitle"), "");
        table.Click += (_, _) => { if (!_formatState.InTable) _ = InsertTableAsync(); };
        var emoji = Add(new Button { Content = Icon("\uE76E", 14), Padding = new Thickness(7, 5, 7, 5), Background = Ui.Transparent, BorderThickness = new Thickness(0) }, "Emoji", Loc.Get("Compose_FmtEmoji"), Loc.Format("Compose_WinKey", "."));
        emoji.Click += (_, _) => _ = ShowEmojiPanelAsync();
        Plain("Clear", "\uE75C", Loc.Get("Compose_FmtClear"), Ctrl("\\"), _editor.ClearFormatting);
        var moreMenu = new MenuFlyout();
        moreMenu.Opening += (_, _) => BuildMoreMenu(moreMenu);
        var more = Drop("More", Icon("\uE712", 14), Loc.Get("Compose_FmtMore"), "", moreMenu);
        _formatControls.Remove(more); // stays on in plain text: it switches back
        bar.Children.Remove(more); // always in view, right of the part that scrolls
        _editor.StateChanged += ApplyFormatState;
        var scroll = new ScrollViewer
        {
            Content = bar,
            HorizontalScrollBarVisibility = ScrollBarVisibility.Hidden,
            HorizontalScrollMode = ScrollMode.Enabled,
            VerticalScrollBarVisibility = ScrollBarVisibility.Disabled,
            VerticalScrollMode = ScrollMode.Disabled,
        };
        _formatScroll = scroll;
        var row = new Grid();
        row.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        row.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        more.Margin = new Thickness(0, 0, 10, 0);
        more.VerticalAlignment = VerticalAlignment.Center;
        Grid.SetColumn(more, 1);
        row.Children.Add(scroll);
        row.Children.Add(more);
        var border = new Border { Child = row, BorderThickness = new Thickness(0, 0, 0, 1) };
        _brushes.Set(border, Border.BorderBrushProperty, "DividerStrokeColorDefaultBrush");
        return border;
    }

    private void ApplyFormatState(FormatState s)
    {
        _formatState = s;
        _syncingFormat = true;
        _format["Bold"].IsChecked = s.Bold;
        _format["Italic"].IsChecked = s.Italic;
        _format["Underline"].IsChecked = s.Underline;
        _format["Strike"].IsChecked = s.Strike;
        _format["Bullets"].IsChecked = s.Bullets;
        _format["Numbers"].IsChecked = s.Numbers;
        _format["Quote"].IsChecked = s.Quote;
        _format["Link"].IsChecked = s.Link;
        _syncingFormat = false;
        if (_fontLabel is not null)
            _fontLabel.Text = s.Font is null ? Loc.Get("Compose_FmtFontDefault") : ComposeFonts.ByStack(s.Font) is { } f ? FontName(f) : ComposeFonts.FirstFamily(s.Font);
        if (_sizeLabel is not null)
            _sizeLabel.Text = ComposeFonts.Sizes.FirstOrDefault(z => z.Px == s.Size) is { } size ? SizeName(size) : Loc.Get("Compose_FmtSizeOther");
        if (_alignIcon is not null) _alignIcon.Glyph = s.Align switch { "center" => "\uE8E3", "right" => "\uE8E2", "justify" => "\uE8E4", _ => "\uE8E4" };
    }

    private void BuildFontMenu(MenuFlyout menu)
    {
        menu.Items.Clear();
        var current = _formatState.Font is null ? "" : ComposeFonts.ByStack(_formatState.Font)?.Key ?? "?";
        var def = new RadioMenuFlyoutItem { Text = Loc.Get("Compose_FmtFontDefault"), GroupName = "font", IsChecked = current.Length == 0 };
        Id(def, "ComposeFontDefault");
        def.Click += (_, _) => { _editor.SetFont(null); _editor.Refocus(); };
        menu.Items.Add(def);
        menu.Items.Add(new MenuFlyoutSeparator());
        foreach (var f in ComposeFonts.All)
        {
            var item = new RadioMenuFlyoutItem { Text = FontName(f), GroupName = "font", IsChecked = current == f.Key, FontFamily = new FontFamily(string.Join(",", f.Stack.Split(',').Select(x => x.Trim().Trim('\''))) ) };
            Id(item, "ComposeFont-" + f.Key);
            var stack = f.Stack;
            item.Click += (_, _) => { _editor.SetFont(stack); _editor.Refocus(); };
            menu.Items.Add(item);
        }
    }

    private void BuildSizeMenu(MenuFlyout menu)
    {
        menu.Items.Clear();
        foreach (var z in ComposeFonts.Sizes)
        {
            var item = new RadioMenuFlyoutItem { Text = SizeName(z), GroupName = "size", IsChecked = _formatState.Size == z.Px };
            if (z.Px > 0) item.FontSize = Math.Min(20, z.Px);
            Id(item, "ComposeSize-" + z.Px);
            var px = z.Px;
            item.Click += (_, _) => { _editor.SetSize(px); _editor.Refocus(); };
            menu.Items.Add(item);
        }
    }

    private void BuildAlignMenu(MenuFlyout menu)
    {
        menu.Items.Clear();
        foreach (var (align, glyph, label, key) in new[] { ("left", "\uE8E4", "Compose_AlignLeft", "L"), ("center", "\uE8E3", "Compose_AlignCenter", "E"), ("right", "\uE8E2", "Compose_AlignRight", "R"), ("justify", "", "Compose_AlignJustify", "J") })
        {
            var item = new RadioMenuFlyoutItem { Text = Loc.Get(label), GroupName = "align", IsChecked = _formatState.Align == align, KeyboardAcceleratorTextOverride = Ctrl(key) };
            if (glyph.Length > 0) item.Icon = new FontIcon { Glyph = glyph };
            Id(item, "ComposeAlign-" + align);
            var a = align;
            item.Click += (_, _) => { _editor.SetAlign(a); _editor.Refocus(); };
            menu.Items.Add(item);
        }
    }

    private void BuildMoreMenu(MenuFlyout menu)
    {
        menu.Items.Clear();
        var plain = _editor.IsPlain;
        var s = _formatState;
        void Toggle(string label, string id, bool on, Action act, string keys = "")
        {
            var i = new ToggleMenuFlyoutItem { Text = label, IsChecked = on, IsEnabled = !plain };
            if (keys.Length > 0) i.KeyboardAcceleratorTextOverride = keys;
            Id(i, id);
            i.Click += (_, _) =>
            {
                act();
                _editor.Refocus();
            };
            menu.Items.Add(i);
        }
        MenuFlyoutItem Item(string label, string id, Action act, bool enabled = true, string glyph = "")
        {
            var i = new MenuFlyoutItem { Text = label, IsEnabled = enabled && !plain };
            if (glyph.Length > 0) i.Icon = new FontIcon { Glyph = glyph };
            Id(i, id);
            i.Click += (_, _) =>
            {
                act();
                _editor.Refocus();
            };
            return i;
        }
        Toggle(Loc.Get("Compose_FmtCode"), "ComposeFormatCode", s.Code, _editor.ToggleCode);
        Toggle(Loc.Get("Compose_FmtCodeBlock"), "ComposeFormatCodeBlock", s.CodeBlock, _editor.ToggleCodeBlock);
        Toggle(Loc.Get("Compose_FmtSubscript"), "ComposeFormatSub", s.Sub, () => _editor.Exec("subscript"), Ctrl(","));
        Toggle(Loc.Get("Compose_FmtSuperscript"), "ComposeFormatSup", s.Sup, () => _editor.Exec("superscript"), Ctrl("."));
        menu.Items.Add(new MenuFlyoutSeparator());
        menu.Items.Add(Item(Loc.Get("Compose_FmtRule"), "ComposeFormatRule", _editor.InsertRule));
        menu.Items.Add(Item(Loc.Get("Compose_FmtTable"), "ComposeFormatTable", () => _ = InsertTableAsync(), !s.InTable));
        var table = new MenuFlyoutSubItem { Text = Loc.Get("Compose_TableMenu"), IsEnabled = s.InTable && !plain };
        Id(table, "ComposeFormatTableMenu");
        foreach (var (op, label) in new[] { ("rowAbove", "Compose_TableRowAbove"), ("rowBelow", "Compose_TableRowBelow"), ("colLeft", "Compose_TableColLeft"), ("colRight", "Compose_TableColRight"), ("", ""), ("delRow", "Compose_TableDelRow"), ("delCol", "Compose_TableDelCol"), ("delTable", "Compose_TableDelTable") })
        {
            if (op.Length == 0) { table.Items.Add(new MenuFlyoutSeparator()); continue; }
            var o = op;
            table.Items.Add(Item(Loc.Get(label), "ComposeTable-" + op, () => _editor.TableOp(o)));
        }
        menu.Items.Add(table);
        menu.Items.Add(new MenuFlyoutSeparator());
        var toggle = new ToggleMenuFlyoutItem { Text = Loc.Get("Compose_PlainText"), IsChecked = plain };
        Id(toggle, "ComposePlainText");
        toggle.Click += (_, _) => _ = (plain ? SwitchToRichAsync() : SwitchToPlainAsync());
        menu.Items.Add(toggle);
    }

    private Flyout Palette((string Hex, string Name)[] colors, string noneLabel, Action<string?> apply, string id)
    {
        var flyout = new Flyout();
        var panel = new StackPanel { Spacing = 8 };
        var none = new Button { Content = Loc.Get(noneLabel), HorizontalAlignment = HorizontalAlignment.Stretch, HorizontalContentAlignment = HorizontalAlignment.Left };
        Id(none, id + "-none");
        none.Click += (_, _) =>
        {
            flyout.Hide();
            apply(null);
            _editor.Refocus();
        };
        panel.Children.Add(none);
        var grid = new Grid { ColumnSpacing = 6, RowSpacing = 6 };
        const int columns = 6;
        for (var c = 0; c < columns; c++) grid.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        for (var r = 0; r < (colors.Length + columns - 1) / columns; r++) grid.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
        for (var k = 0; k < colors.Length; k++)
        {
            var (hex, name) = colors[k];
            var swatch = new Button
            {
                Width = 28,
                Height = 28,
                Padding = new Thickness(0),
                CornerRadius = new CornerRadius(4),
                Background = Ui.Brush(hex),
                BorderThickness = new Thickness(1),
            };
            _brushes.Set(swatch, Control.BorderBrushProperty, "ControlStrokeColorDefaultBrush");
            Id(swatch, id + "-" + hex.TrimStart('#'), Loc.Get(name));
            ToolTipService.SetToolTip(swatch, Loc.Get(name));
            var h = hex;
            swatch.Click += (_, _) =>
            {
                flyout.Hide();
                apply(h);
                _editor.Refocus();
            };
            Grid.SetColumn(swatch, k % columns);
            Grid.SetRow(swatch, k / columns);
            grid.Children.Add(swatch);
        }
        panel.Children.Add(grid);
        flyout.Content = panel;
        return flyout;
    }

    [System.Runtime.InteropServices.DllImport("user32.dll")]
    private static extern void keybd_event(byte vk, byte scan, uint flags, nuint extra);

    /// <summary>Windows' emoji panel (Win+.), typing into the message.</summary>
    private async Task ShowEmojiPanelAsync()
    {
        _editor.Refocus();
        await Task.Delay(120); // the panel types where the focus is
        const byte Win = 0x5B, Period = 0xBE;
        const uint Up = 2;
        keybd_event(Win, 0, 0, 0);
        keybd_event(Period, 0, 0, 0);
        keybd_event(Period, 0, Up, 0);
        keybd_event(Win, 0, Up, 0);
    }

    private async Task InsertTableAsync()
    {
        var rows = new NumberBox { Header = Loc.Get("Compose_TableRows"), Value = 2, Minimum = 1, Maximum = 50, SpinButtonPlacementMode = NumberBoxSpinButtonPlacementMode.Inline, SmallChange = 1 };
        var cols = new NumberBox { Header = Loc.Get("Compose_TableColumns"), Value = 2, Minimum = 1, Maximum = 20, SpinButtonPlacementMode = NumberBoxSpinButtonPlacementMode.Inline, SmallChange = 1 };
        AutomationProperties.SetAutomationId(rows, "ComposeTableRows");
        AutomationProperties.SetAutomationId(cols, "ComposeTableColumns");
        var d = new ContentDialog
        {
            Title = Loc.Get("Compose_TableTitle"),
            Content = new StackPanel { Spacing = 12, Orientation = Orientation.Horizontal, Children = { rows, cols } },
            PrimaryButtonText = Loc.Get("Compose_TableInsert"),
            CloseButtonText = Loc.Get("Compose_Cancel"),
            DefaultButton = ContentDialogButton.Primary,
        };
        if (await DialogAsync(d) != ContentDialogResult.Primary) return;
        static int N(double v, int fallback) => double.IsNaN(v) ? fallback : (int)Math.Round(v);
        _editor.InsertTable(N(rows.Value, 2), N(cols.Value, 2));
        _editor.Refocus();
    }

    // ───────────────────────────────────────────── plain text (§7) ──

    /// <summary>A plain-text draft (opened, or kept on this computer): shown as plain text, its signature and quote are in the text.</summary>
    private void OpenPlain(string text)
    {
        _plainSuffix = "";
        _signatureRemoved = true;
        _quote = "";
        _quoteState = "none";
        _editor.ShowPlain(text);
        SetFormatEnabled(false);
        PushSignature();
        PushQuote();
    }

    private void SetFormatEnabled(bool on)
    {
        foreach (var c in _formatControls) c.IsEnabled = on;
        // Plain text has no formatting: the bar goes, More stays (it switches back).
        if (_formatScroll is not null) _formatScroll.Visibility = on ? Visibility.Visible : Visibility.Collapsed;
    }

    /// <summary>The person's own text in the plain view: without the signature and quote added on switching, and without quoted lines.</summary>
    private string PlainBody()
    {
        var text = _editor.PlainText;
        if (_plainSuffix.Length > 0 && text.EndsWith(_plainSuffix, StringComparison.Ordinal)) text = text[..^_plainSuffix.Length];
        return string.Join("\n", text.Split('\n').Where(l => !l.StartsWith('>')));
    }

    private async Task SwitchToPlainAsync()
    {
        if (_editor.IsPlain) return;
        var body = await _editor.GetBodyAsync();
        var sig = !_signatureRemoved && _signature is { Length: > 0 } s ? s : null;
        if (!_plainWarned && (ComposeHtml.HasFormatting(body) || (sig is not null && ComposeHtml.HasFormatting(sig)) || _attachments.Any(a => a.ContentId is { Length: > 0 })))
        {
            if (!await ConfirmAsync(Loc.Get("Compose_PlainWarnTitle"), Loc.Get("Compose_PlainWarnText"), Loc.Get("Compose_PlainSwitch"))) return;
        }
        _plainWarned = true;
        var text = ComposeHtml.ToPlainText(body);
        var suffix = "";
        // The signature after "-- " and the quote with "> " (§7), like the Hub writes them.
        if (sig is not null) suffix += "\n\n-- \n" + ComposeHtml.ToPlainText(sig);
        if (_quote.Length > 0) suffix += "\n\n" + ComposeHtml.ToPlainText(QuoteInner(_quote));
        _plainSuffix = suffix;
        _editor.ShowPlain(text + suffix);
        SetFormatEnabled(false);
        Bump();
        _editor.FocusText();
    }

    private Task SwitchToRichAsync()
    {
        if (!_editor.IsPlain) return Task.CompletedTask;
        var text = _editor.PlainText;
        if (_plainSuffix.Length > 0 && text.EndsWith(_plainSuffix, StringComparison.Ordinal))
            text = text[..^_plainSuffix.Length]; // signature and quote unchanged: they are kept aside again
        else
        {
            // They were edited as text: they stay text.
            _signatureRemoved = true;
            _quote = "";
            _quoteState = "none";
        }
        _plainSuffix = "";
        _editor.ShowRich(ComposeHtml.FromPlainText(text.TrimEnd()) is { Length: > 0 } html ? html : DraftHtml.EmptyBody);
        SetFormatEnabled(true);
        PushSignature();
        PushQuote();
        Bump();
        _editor.FocusText();
        return Task.CompletedTask;
    }
}
