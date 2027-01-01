using System.Net;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Postern.App.Services;
using Postern.App.Services.Desktop;
using Postern.Core.Api;
using Postern.Core.Import;
using Postern.Core.Localization;
using Postern.Core.Models;
using Postern.Core.Settings;

namespace Postern.App.Views.Settings;

/// <summary>
/// Settings → Import and export (contract 2D §8): mail files (.mbox and .eml; the Hub cannot read PST
/// files) into a folder of a mailbox, uploaded in chunks with progress and Cancel, the Hub stores them
/// through the provider; and a folder out as one .mbox file, streamed into the file you pick.
/// </summary>
public sealed class ImportExportPage : SettingsPage
{
    private readonly PageBuilder _page;
    private IReadOnlyList<string> _files = [];
    private string? _importFolder;
    private string? _exportFolder;
    private CancellationTokenSource? _importCts;
    private CancellationTokenSource? _exportCts;

    private readonly TextBlock _filesText = SettingsUi.Caption("");
    private readonly Button _importButton;
    private readonly Button _cancelButton;
    private readonly ProgressBar _importBar = new() { Minimum = 0, Maximum = 1, Visibility = Visibility.Collapsed };
    private readonly TextBlock _importStatus = SettingsUi.Caption("");
    private readonly InfoBar _importResult = new() { IsOpen = false, IsClosable = true };
    private readonly Button _exportButton;
    private readonly ProgressBar _exportBar = new() { IsIndeterminate = true, Visibility = Visibility.Collapsed };
    private readonly TextBlock _exportStatus = SettingsUi.Caption("");
    private readonly InfoBar _exportResult = new() { IsOpen = false, IsClosable = true };

    public ImportExportPage(SettingsContext ctx) : base(ctx)
    {
        _page = NewPage(Loc.Get("ImportExport_Title"), Loc.Get("ImportExport_Description"));
        _importButton = SettingsUi.Button(Loc.Get("ImportExport_Import"), () => _ = ImportAsync(), ButtonKind.Accent, id: "import-start");
        _cancelButton = SettingsUi.Button(Loc.Get("ImportExport_Cancel"), () => { _importCts?.Cancel(); _exportCts?.Cancel(); }, id: "import-cancel");
        _cancelButton.Visibility = Visibility.Collapsed;
        _exportButton = SettingsUi.Button(Loc.Get("ImportExport_Export"), () => _ = ExportAsync(), glyph: "\uE74E", id: "export-start");
        AutomationProperties.SetAutomationId(_importBar, "import-progress");
        AutomationProperties.SetAutomationId(_importStatus, "import-status");
        AutomationProperties.SetAutomationId(_importResult, "import-result");
        AutomationProperties.SetAutomationId(_exportResult, "export-result");
        AutomationProperties.SetLiveSetting(_importStatus, Microsoft.UI.Xaml.Automation.Peers.AutomationLiveSetting.Polite);
        CollapseWhenEmpty(_importStatus);
        CollapseWhenEmpty(_exportStatus);
        Build();
        Unloaded += (_, _) => _exportCts?.Cancel();
    }

    /// <summary>An empty status line would still take its place (and its gap) in the card.</summary>
    private static void CollapseWhenEmpty(TextBlock t)
    {
        void Sync() => t.Visibility = t.Text.Length == 0 ? Visibility.Collapsed : Visibility.Visible;
        t.RegisterPropertyChangedCallback(TextBlock.TextProperty, (_, _) => Sync());
        Sync();
    }

    private void Build()
    {
        _page.Body.Children.Clear();
        var mailboxes = Ctx.State.Mailboxes;
        if (mailboxes.Count == 0)
        {
            var s = SettingsUi.Section(_page.Body, null, id: "import-section");
            s.Children.Add(SettingsUi.Card(Loc.Get("ImportExport_NoMailboxes"), null, glyph: "\uE715", id: "import-no-mailboxes"));
            return;
        }

        // ── Import
        var import = SettingsUi.Section(_page.Body, Loc.Get("ImportExport_ImportTitle"), Loc.Get("ImportExport_ImportDescription"), id: "import-section");
        import.Children.Add(SettingsUi.Card(Loc.Get("ImportExport_IntoFolder"), Loc.Get("ImportExport_IntoFolderHint"),
            FolderPicker(mailboxes, id => { _importFolder = id; Update(); }, "import"), "\uE8B7", "import-folder-card"));
        var choose = SettingsUi.Button(Loc.Get("ImportExport_ChooseFiles"), () => _ = ChooseFilesAsync(), glyph: "\uE8E5", id: "import-choose");
        _filesText.Text = Loc.Get("ImportExport_NoFiles");
        AutomationProperties.SetAutomationId(_filesText, "import-files");
        import.Children.Add(SettingsUi.Card(Loc.Get("ImportExport_Files"), _filesText, choose, "\uE8A5", "import-files-card"));
        var actions = SettingsUi.HStack(8, _importButton, _cancelButton);
        import.Children.Add(SettingsUi.CardBorder(new StackPanel { Spacing = 10, VerticalAlignment = VerticalAlignment.Center, Children = { actions, _importBar, _importStatus } }));
        import.Children.Add(_importResult);

        // ── Export
        var export = SettingsUi.Section(_page.Body, Loc.Get("ImportExport_ExportTitle"), Loc.Get("ImportExport_ExportDescription"), id: "export-section");
        export.Children.Add(SettingsUi.Card(Loc.Get("ImportExport_FromFolder"), null,
            FolderPicker(mailboxes, id => { _exportFolder = id; Update(); }, "export"), "\uE8B7", "export-folder-card"));
        export.Children.Add(SettingsUi.CardBorder(new StackPanel { Spacing = 10, VerticalAlignment = VerticalAlignment.Center, Children = { _exportButton, _exportBar, _exportStatus } }));
        export.Children.Add(_exportResult);
        Update();
    }

    /// <summary>Mailbox, then one of its folders (selectable ones, by path).</summary>
    private UIElement FolderPicker(IReadOnlyList<Mailbox> mailboxes, Action<string?> picked, string id)
    {
        var mailbox = new ComboBox { MinWidth = 220 };
        foreach (var m in mailboxes) mailbox.Items.Add(m.Email);
        AutomationProperties.SetName(mailbox, Loc.Get("ImportExport_Mailbox"));
        AutomationProperties.SetAutomationId(mailbox, id + "-mailbox");
        var folder = new ComboBox { MinWidth = 220 };
        AutomationProperties.SetName(folder, Loc.Get("ImportExport_Folder"));
        AutomationProperties.SetAutomationId(folder, id + "-folder");
        List<Folder> folders = [];
        void Fill()
        {
            folder.Items.Clear();
            var mb = mailbox.SelectedIndex >= 0 ? mailboxes[mailbox.SelectedIndex] : null;
            folders = mb is null ? [] : Ctx.State.FoldersOf(mb.Id).Where(f => f.Selectable).OrderBy(f => f.Role == FolderRoles.Inbox ? 0 : 1).ThenBy(f => f.ShownPath, StringComparer.CurrentCultureIgnoreCase).ToList();
            foreach (var f in folders) folder.Items.Add(f.ShownPath);
            folder.SelectedIndex = folders.Count > 0 ? 0 : -1;
            picked(folders.Count > 0 ? folders[0].Id : null);
        }
        mailbox.SelectionChanged += (_, _) => Fill();
        folder.SelectionChanged += (_, _) => picked(folder.SelectedIndex >= 0 && folder.SelectedIndex < folders.Count ? folders[folder.SelectedIndex].Id : null);
        mailbox.SelectedIndex = 0;
        return new StackPanel { Orientation = Orientation.Horizontal, Spacing = 8, Children = { mailbox, folder } };
    }

    private void Update()
    {
        var busy = _importCts is not null;
        _importButton.IsEnabled = !busy && _importFolder is not null && _files.Count > 0 && MailImport.FormatFor(_files) is not null;
        _cancelButton.Visibility = busy || _exportCts is not null ? Visibility.Visible : Visibility.Collapsed;
        _exportButton.IsEnabled = _exportCts is null && _exportFolder is not null;
    }

    private nint Hwnd => WinRT.Interop.WindowNative.GetWindowHandle(Ctx.Window);

    private async Task ChooseFilesAsync()
    {
        try
        {
            _files = await Pickers.OpenAsync(Hwnd, multiple: true, [".mbox", ".mbx", ".eml", "*"]);
        }
        catch (Exception e)
        {
            Log.Info("import: picker: " + e.Message);
            return;
        }
        var total = _files.Sum(f => new FileInfo(f).Length);
        _filesText.Text = _files.Count == 0 ? Loc.Get("ImportExport_NoFiles")
            : MailImport.FormatFor(_files) is null ? Loc.Get("ImportExport_MixedFiles")
            : Loc.Plural("ImportExport_FilesChosen", _files.Count, Ui.Size(total), string.Join(", ", _files.Take(3).Select(Path.GetFileName)) + (_files.Count > 3 ? ", …" : ""));
        _importResult.IsOpen = false;
        Log.Info($"import: {_files.Count} files picked");
        Update();
    }

    private async Task ImportAsync()
    {
        if (_importFolder is not { } folder || _files.Count == 0 || Ctx.Session.Api is not { } api) return;
        var cts = _importCts = new CancellationTokenSource();
        _importResult.IsOpen = false;
        _importBar.Visibility = Visibility.Visible;
        _importBar.IsIndeterminate = true;
        _importStatus.Text = Loc.Get("ImportExport_Starting");
        Update();
        var progress = new Progress<ImportProgress>(p =>
        {
            if (p.Fraction is { } f)
            {
                _importBar.IsIndeterminate = false;
                _importBar.Value = f;
            }
            else _importBar.IsIndeterminate = true;
            _importStatus.Text = p.Phase == "uploading"
                ? Loc.Format("ImportExport_Uploading", Ui.Size(p.SentBytes), Ui.Size(p.TotalBytes))
                : p.Total is { } t ? Loc.Format("ImportExport_Processing", p.Imported + p.Failed, t) : Loc.Plural("ImportExport_ProcessingCount", p.Imported + p.Failed);
        });
        Log.Info("import: start " + MailImport.FormatFor(_files));
        try
        {
            var r = await new MailImport(api).RunAsync(folder, _files, progress, cts.Token);
            Log.Info($"import: imported={r.Imported} failed={r.Failed} cancelled={r.Cancelled}");
            if (r.Cancelled) Show(_importResult, InfoBarSeverity.Informational, Loc.Get("ImportExport_Cancelled"));
            else if (r.Error is { } err) Show(_importResult, InfoBarSeverity.Error, Loc.Format("ImportExport_Failed", err));
            else Show(_importResult, r.Failed > 0 ? InfoBarSeverity.Warning : InfoBarSeverity.Success,
                r.Failed > 0 ? Loc.Plural("ImportExport_DoneWithFailed", r.Imported, r.Failed) : Loc.Plural("ImportExport_Done", r.Imported));
        }
        catch (PosternApiException e)
        {
            Log.Info("import: " + e.Message);
            var pst = MailImport.FormatFor(_files) == "pst";
            Show(_importResult, InfoBarSeverity.Error,
                e.Status == HttpStatusCode.NotFound ? Loc.Get("ImportExport_NotSupported")
                : pst && e.Status == HttpStatusCode.BadRequest ? Loc.Get("ImportExport_NoPst")
                : Loc.Format("ImportExport_Failed", SettingsText.ErrorText(e)));
        }
        catch (IOException e)
        {
            Log.Info("import: " + e.Message);
            Show(_importResult, InfoBarSeverity.Error, Loc.Format("ImportExport_Failed", SettingsText.ErrorText(e)));
        }
        finally
        {
            _importCts = null;
            _importBar.Visibility = Visibility.Collapsed;
            _importStatus.Text = "";
            Update();
        }
    }

    private async Task ExportAsync()
    {
        if (_exportFolder is not { } id || Ctx.Session.Api is not { } api) return;
        var f = Ctx.State.Folder(id);
        string? path;
        try
        {
            path = await Pickers.SaveAsync(Hwnd, ReadingWidgets.SafeName(f?.Name ?? "", "mail"), Loc.Get("ImportExport_MboxType"), ".mbox");
        }
        catch (Exception e)
        {
            Log.Info("export: picker: " + e.Message);
            return;
        }
        if (path is null) return;
        var cts = _exportCts = new CancellationTokenSource();
        _exportResult.IsOpen = false;
        _exportBar.Visibility = Visibility.Visible;
        _exportStatus.Text = Loc.Get("ImportExport_Exporting");
        Update();
        // Bytes written so far, while the Hub streams the folder.
        var timer = new DispatcherTimer { Interval = TimeSpan.FromMilliseconds(400) };
        FileStream? fs = null;
        timer.Tick += (_, _) =>
        {
            try
            {
                if (fs is { CanWrite: true }) _exportStatus.Text = Loc.Format("ImportExport_ExportingSize", Ui.Size(fs.Length));
            }
            catch (ObjectDisposedException)
            {
            }
        };
        timer.Start();
        try
        {
            var url = await api.ExportFolderAsync(id, cts.Token);
            await using (fs = new FileStream(path, FileMode.Create, FileAccess.Write, FileShare.Read))
                await api.DownloadAsync(url, fs, cts.Token);
            Log.Info("export: saved");
            Show(_exportResult, InfoBarSeverity.Success, Loc.Format("ImportExport_Exported", Path.GetFileName(path)));
        }
        catch (Exception e) when (e is PosternApiException or IOException or UnauthorizedAccessException or OperationCanceledException)
        {
            Log.Info("export: " + e.Message);
            try
            {
                File.Delete(path);
            }
            catch (Exception d) when (d is IOException or UnauthorizedAccessException)
            {
            }
            Show(_exportResult, e is OperationCanceledException ? InfoBarSeverity.Informational : InfoBarSeverity.Error,
                e is OperationCanceledException ? Loc.Get("ImportExport_ExportCancelled")
                : e is PosternApiException { Status: HttpStatusCode.NotFound } ? Loc.Get("ImportExport_ExportNotSupported")
                : Loc.Format("ImportExport_ExportFailed", SettingsText.ErrorText(e)));
        }
        finally
        {
            timer.Stop();
            _exportCts = null;
            _exportBar.Visibility = Visibility.Collapsed;
            _exportStatus.Text = "";
            Update();
        }
    }

    private static void Show(InfoBar bar, InfoBarSeverity severity, string text)
    {
        bar.Severity = severity;
        bar.Message = text;
        bar.IsOpen = true;
    }
}
