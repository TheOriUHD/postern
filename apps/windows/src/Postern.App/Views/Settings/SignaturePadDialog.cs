using Microsoft.UI;
using Microsoft.UI.Input;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Input;
using Microsoft.UI.Xaml.Media;
using Microsoft.UI.Xaml.Shapes;
using Postern.Core.Compose;
using Postern.Core.Localization;
using Windows.Foundation;
using Windows.System;

namespace Postern.App.Views.Settings;

/// <summary>
/// "Draw signature…": a sheet of white paper (white in dark mode too, like real paper) to sign
/// on with a pen, a finger or the mouse; Undo takes the last stroke away, Clear all of them.
/// Insert uploads the strokes as a transparent PNG at 2× (signature=handwriting: the Hub trims
/// the margins and adds the thin white edge that keeps dark ink readable on dark backgrounds).
/// "Upload an image instead" takes a scanned or photographed signature.
///
/// DECISION: WinUI 3 has no InkCanvas, so the strokes are taken from pointer events (pen, touch
/// and mouse alike, with the intermediate points a pen reports between frames) and drawn as
/// polylines, smoothed when the stroke ends; <see cref="SignatureInk"/> keeps the points and
/// rasterises the PNG, so what is uploaded doesn't depend on the screen's scale.
/// </summary>
internal static class SignaturePadDialog
{
    private const int PadWidth = 500;
    private const int PadHeight = 190;
    private static readonly Windows.UI.Color InkColor = Windows.UI.Color.FromArgb(255, 0x14, 0x14, 0x1C);

    /// <summary>Shows the dialog; the answer is the signature paragraph to insert, or null.</summary>
    public static async Task<string?> ShowAsync(SettingsContext ctx)
    {
        var ink = new SignatureInk();
        var visuals = new List<FrameworkElement>();
        string? result = null;
        var inkBrush = new SolidColorBrush(InkColor);

        var canvas = new Canvas
        {
            Width = PadWidth,
            Height = PadHeight,
            Background = new SolidColorBrush(Microsoft.UI.Colors.Transparent),
            // Not System: a finger drawing here must not scroll the dialog.
            ManipulationMode = ManipulationModes.TranslateX | ManipulationModes.TranslateY,
        };
        AutomationProperties.SetName(canvas, Loc.Get("SignaturePad_Area"));
        AutomationProperties.SetAutomationId(canvas, "signature-pad");

        var hint = new TextBlock
        {
            Text = Loc.Get("SignaturePad_SignHere"),
            Foreground = new SolidColorBrush(Windows.UI.Color.FromArgb(255, 0x8A, 0x8A, 0x8A)),
            FontSize = 13,
            Margin = new Thickness(28, 0, 0, 52),
            VerticalAlignment = VerticalAlignment.Bottom,
            IsHitTestVisible = false,
        };
        var baseline = new Rectangle
        {
            Height = 1,
            Fill = new SolidColorBrush(Windows.UI.Color.FromArgb(255, 0xCF, 0xCF, 0xCF)),
            Margin = new Thickness(24, 0, 24, 46),
            VerticalAlignment = VerticalAlignment.Bottom,
            IsHitTestVisible = false,
        };
        var paper = new Grid { Width = PadWidth, Height = PadHeight };
        paper.Children.Add(baseline);
        paper.Children.Add(hint);
        paper.Children.Add(canvas);
        var sheet = new Border
        {
            Background = new SolidColorBrush(Microsoft.UI.Colors.White),
            BorderBrush = SettingsUi.Res("ControlStrokeColorDefaultBrush"),
            BorderThickness = new Thickness(1),
            CornerRadius = new CornerRadius(8),
            HorizontalAlignment = HorizontalAlignment.Left,
            Child = paper,
        };

        var error = new InfoBar { Severity = InfoBarSeverity.Error, IsClosable = true, IsOpen = false };
        AutomationProperties.SetAutomationId(error, "signature-pad-error");
        var busy = new ProgressRing { Width = 16, Height = 16, IsActive = false, Visibility = Visibility.Collapsed, VerticalAlignment = VerticalAlignment.Center };

        ContentDialog d = null!;
        Button undo = null!, clear = null!;
        HyperlinkButton upload = null!;

        void Update()
        {
            var empty = ink.IsEmpty;
            hint.Visibility = empty ? Visibility.Visible : Visibility.Collapsed;
            undo.IsEnabled = !empty && !busy.IsActive;
            clear.IsEnabled = !empty && !busy.IsActive;
            upload.IsEnabled = !busy.IsActive;
            d.IsPrimaryButtonEnabled = !empty && !busy.IsActive;
        }

        void ShowError(string? message)
        {
            error.Message = message ?? "";
            error.IsOpen = message is not null;
        }

        void SetBusy(bool on)
        {
            busy.IsActive = on;
            busy.Visibility = on ? Visibility.Visible : Visibility.Collapsed;
            canvas.IsHitTestVisible = !on;
            Update();
        }

        undo = SettingsUi.Button(Loc.Get("SignaturePad_Undo"), () =>
        {
            if (!ink.Undo()) return;
            canvas.Children.Remove(visuals[^1]);
            visuals.RemoveAt(visuals.Count - 1);
            Update();
        }, ButtonKind.Standard, Glyphs.Undo, "signature-pad-undo");
        undo.KeyboardAccelerators.Add(new KeyboardAccelerator { Key = VirtualKey.Z, Modifiers = VirtualKeyModifiers.Control });
        ToolTipService.SetToolTip(undo, Loc.Get("SignaturePad_UndoTip"));
        clear = SettingsUi.Button(Loc.Get("SignaturePad_Clear"), () =>
        {
            ink.Clear();
            canvas.Children.Clear();
            visuals.Clear();
            ShowError(null);
            Update();
        }, ButtonKind.Standard, Glyphs.Delete, "signature-pad-clear");

        upload = SettingsUi.Link(Loc.Get("SignaturePad_UploadInstead"), async () =>
        {
            var path = await SignaturePictureFiles.PickAsync(ctx.Hwnd);
            if (path is null) return;
            ShowError(null);
            SetBusy(true);
            try
            {
                // A scanned or photographed signature: the Hub takes its paper away too.
                result = await SignaturePictureFiles.UploadFileAsync(ctx.Api, path, SignaturePictureKind.Handwriting);
                d.Hide();
            }
            catch (Exception e)
            {
                ShowError(SignaturePictureFiles.ErrorText(e));
            }
            finally
            {
                SetBusy(false);
            }
        }, "signature-pad-upload");
        upload.VerticalAlignment = VerticalAlignment.Center;

        // ── drawing
        uint? pointer = null;
        Polyline? line = null;

        Point Clamp(Point p) => new(Math.Clamp(p.X, 0, PadWidth), Math.Clamp(p.Y, 0, PadHeight));

        void Add(Point p)
        {
            p = Clamp(p);
            if (ink.AddPoint(new InkPoint(p.X, p.Y))) line?.Points.Add(p);
        }

        void End()
        {
            if (pointer is null) return;
            pointer = null;
            ink.EndStroke();
            if (line is null || ink.Strokes.Count == 0) return;
            var points = ink.Strokes[^1];
            if (points.Count == 1)
            {
                // A dot (the i, a full stop): a polyline of one point draws nothing.
                var dot = new Ellipse { Width = SignatureInk.Thickness + 0.6, Height = SignatureInk.Thickness + 0.6, Fill = inkBrush, IsHitTestVisible = false };
                Canvas.SetLeft(dot, points[0].X - dot.Width / 2);
                Canvas.SetTop(dot, points[0].Y - dot.Height / 2);
                canvas.Children.Remove(line);
                canvas.Children.Add(dot);
                visuals[^1] = dot;
            }
            else
            {
                line.Points.Clear();
                foreach (var p in SignatureInk.Smooth(points)) line.Points.Add(new Point(p.X, p.Y));
            }
            line = null;
            Update();
        }

        canvas.PointerPressed += (_, e) =>
        {
            if (pointer is not null || busy.IsActive) return;
            var pt = e.GetCurrentPoint(canvas);
            if (pt.PointerDeviceType == PointerDeviceType.Mouse && !pt.Properties.IsLeftButtonPressed) return;
            if (pt.Properties.IsEraser) return;
            if (!canvas.CapturePointer(e.Pointer)) return;
            pointer = e.Pointer.PointerId;
            ShowError(null);
            var p = Clamp(pt.Position);
            ink.BeginStroke(new InkPoint(p.X, p.Y));
            line = new Polyline
            {
                Stroke = inkBrush,
                StrokeThickness = SignatureInk.Thickness,
                StrokeLineJoin = PenLineJoin.Round,
                StrokeStartLineCap = PenLineCap.Round,
                StrokeEndLineCap = PenLineCap.Round,
                IsHitTestVisible = false,
            };
            line.Points.Add(p);
            canvas.Children.Add(line);
            visuals.Add(line);
            Update();
            e.Handled = true;
        };
        canvas.PointerMoved += (_, e) =>
        {
            if (pointer != e.Pointer.PointerId) return;
            // A pen reports more points than frames: take every one, oldest first.
            var pts = e.GetIntermediatePoints(canvas);
            for (var i = pts.Count - 1; i >= 0; i--) Add(pts[i].Position);
            e.Handled = true;
        };
        canvas.PointerReleased += (_, e) =>
        {
            if (pointer != e.Pointer.PointerId) return;
            Add(e.GetCurrentPoint(canvas).Position);
            canvas.ReleasePointerCapture(e.Pointer);
            End();
            e.Handled = true;
        };
        canvas.PointerCanceled += (_, e) => { if (pointer == e.Pointer.PointerId) End(); };
        canvas.PointerCaptureLost += (_, e) => { if (pointer == e.Pointer.PointerId) End(); };

        var tools = new Grid { ColumnSpacing = 8 };
        tools.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        tools.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        tools.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        tools.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        tools.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        tools.Children.Add(undo);
        Grid.SetColumn(clear, 1);
        tools.Children.Add(clear);
        Grid.SetColumn(busy, 3);
        tools.Children.Add(busy);
        Grid.SetColumn(upload, 4);
        tools.Children.Add(upload);

        var note = SettingsUi.Caption(Loc.Get("SignaturePad_Note"));
        var content = new StackPanel { Spacing = 12, Width = PadWidth + 2 };
        content.Children.Add(note);
        content.Children.Add(sheet);
        content.Children.Add(tools);
        content.Children.Add(error);

        d = new ContentDialog
        {
            Title = Loc.Get("SignaturePad_Title"),
            Content = content,
            PrimaryButtonText = Loc.Get("SignaturePad_Insert"),
            CloseButtonText = Loc.Get("SignaturePad_Cancel"),
            DefaultButton = ContentDialogButton.Primary,
            IsPrimaryButtonEnabled = false,
        };
        d.Resources["ContentDialogMaxWidth"] = (double)(PadWidth + 120);
        AutomationProperties.SetAutomationId(d, "signature-pad-dialog");
        d.PrimaryButtonClick += async (_, args) =>
        {
            if (ink.IsEmpty)
            {
                args.Cancel = true;
                return;
            }
            var deferral = args.GetDeferral();
            ShowError(null);
            SetBusy(true);
            try
            {
                result = await SignaturePictureFiles.UploadDrawingAsync(ctx.Api, ink.ToPng(PadWidth, PadHeight, 2, (InkColor.R, InkColor.G, InkColor.B)));
            }
            catch (Exception e)
            {
                args.Cancel = true;
                ShowError(SignaturePictureFiles.ErrorText(e));
            }
            finally
            {
                SetBusy(false);
                deferral.Complete();
            }
        };
        // While an upload runs, the dialog stays.
        d.Closing += (_, args) => { if (busy.IsActive && result is null) args.Cancel = true; };
        Update();
        await ctx.ShowDialogAsync(d);
        return result;
    }
}
