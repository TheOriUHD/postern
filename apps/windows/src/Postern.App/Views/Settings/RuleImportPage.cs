using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Postern.Core.Localization;
using Postern.Core.Settings;
using Windows.Storage.Pickers;
using static Postern.App.Views.Settings.SettingsUi;

namespace Postern.App.Views.Settings;

/// <summary>
/// Settings → Switching to Postern: pick a Gmail filter export, a Sieve script or Thunderbird's
/// msgFilterRules.dat / prefs.js, pick the mailbox, see what would be imported (a dry run), then
/// import the rules (they start in Test mode) and, from prefs.js, the signatures.
/// </summary>
public sealed class RuleImportPage : SettingsPage
{
    private const int MaxBytes = 2 * 1024 * 1024;
    private readonly StackPanel _preview = new() { Spacing = 8 };
    private readonly TextBlock _fileName = new() { VerticalAlignment = VerticalAlignment.Center, TextTrimming = TextTrimming.CharacterEllipsis };
    private readonly ComboBox _mailbox;
    private readonly ToggleSwitch _signatures;
    private readonly Button _import;
    private readonly InfoBar _error = Info(null, "", InfoBarSeverity.Error, id: "import-error");
    private string? _content;
    private string? _name;
    private string _mailboxId = "";
    private int _ruleCount;
    private int _signatureCount;
    private int _generation;

    public RuleImportPage(SettingsContext ctx) : base(ctx)
    {
        var p = NewPage(Loc.Get("RuleImport_Title"), Loc.Get("RuleImport_Subtitle"));

        // Where each file lives.
        var help = Section(p.Body, Loc.Get("RuleImport_WhereTitle"));
        help.Children.Add(Card(Loc.Get("RuleImport_GmailTitle"), Loc.Get("RuleImport_GmailWhere"), null, Glyphs.Mail));
        help.Children.Add(Card(Loc.Get("RuleImport_ThunderbirdTitle"), Loc.Get("RuleImport_ThunderbirdWhere"), null, Glyphs.Folder));
        help.Children.Add(Card(Loc.Get("RuleImport_SieveTitle"), Loc.Get("RuleImport_SieveWhere"), null, Glyphs.Code));

        // The file and the mailbox.
        var form = Section(p.Body, Loc.Get("RuleImport_FileTitle"));
        var choose = AsyncButton(Loc.Get("RuleImport_Choose"), PickAsync, ButtonKind.Accent, Glyphs.Of(0xE8E5), "import-choose");
        _fileName.Text = Loc.Get("RuleImport_NoFile");
        WithId(_fileName, "import-file");
        form.Children.Add(Card(Loc.Get("RuleImport_File"), Loc.Get("RuleImport_FileHint"), HStack(12, _fileName, choose), Glyphs.Attach));

        var boxes = Ctx.State.Mailboxes.Select(m => (m.Id, m.Email)).ToList();
        _mailboxId = boxes.Count == 1 ? boxes[0].Id : "";
        _mailbox = Choice([("", Loc.Get("RuleImport_AllMailboxes")), .. boxes], _mailboxId, v =>
        {
            _mailboxId = v;
            _ = PreviewAsync();
        }, Loc.Get("RuleImport_Mailbox"), "import-mailbox", 240);
        form.Children.Add(Card(Loc.Get("RuleImport_Mailbox"), Loc.Get("RuleImport_MailboxHint"), _mailbox, Glyphs.Mail));

        // What would come over.
        _error.IsOpen = false;
        p.Add(_error);
        AutomationProperties.SetAutomationId(_preview, "import-preview");
        p.Add(_preview);

        _signatures = Toggle(true, _ => UpdateButton(), Loc.Get("RuleImport_AlsoSignatures"), "import-signatures");
        _signatures.Visibility = Visibility.Collapsed;
        _import = AsyncButton(Loc.Get("RuleImport_Import"), ImportAsync, ButtonKind.Accent, id: "import-run");
        _import.IsEnabled = false;
        var bottom = HStack(12, _signatures, _import);
        bottom.HorizontalAlignment = HorizontalAlignment.Right;
        p.Add(bottom);
    }

    private async Task PickAsync()
    {
        var picker = new FileOpenPicker { SuggestedStartLocation = PickerLocationId.Downloads, ViewMode = PickerViewMode.List };
        foreach (var ext in new[] { ".xml", ".sieve", ".siv", ".txt", ".dat", ".js" }) picker.FileTypeFilter.Add(ext);
        picker.FileTypeFilter.Add("*");
        WinRT.Interop.InitializeWithWindow.Initialize(picker, Ctx.Hwnd);
        var file = await picker.PickSingleFileAsync();
        if (file is null) return;
        try
        {
            var size = (await file.GetBasicPropertiesAsync()).Size;
            if (size > MaxBytes)
            {
                ShowError(Loc.Get("RuleImport_TooBig"));
                return;
            }
            _content = await Windows.Storage.FileIO.ReadTextAsync(file);
            _name = file.Name;
            _fileName.Text = file.Name;
        }
        catch (Exception e)
        {
            ShowError(Loc.Format("RuleImport_CantRead", SettingsText.ErrorText(e)));
            return;
        }
        await PreviewAsync();
    }

    private void ShowError(string? message)
    {
        _error.Message = message ?? "";
        _error.IsOpen = message is not null;
    }

    private void UpdateButton()
    {
        _import.IsEnabled = _content is not null && (_ruleCount > 0 || (_signatureCount > 0 && _signatures.IsOn));
        _import.Content = _ruleCount > 0 ? Loc.Plural("RuleImport_ImportN", _ruleCount) : Loc.Get("RuleImport_ImportSignatures");
    }

    /// <summary>The dry run: what would be created, left out and changed.</summary>
    private async Task PreviewAsync()
    {
        if (_content is null) return;
        var mine = ++_generation;
        ShowError(null);
        _preview.Children.Clear();
        _preview.Children.Add(Spinner());
        _ruleCount = _signatureCount = 0;
        UpdateButton();
        try
        {
            var r = await Ctx.Api.ImportRulesAsync(_content, _name, _mailboxId, dryRun: true, signatures: true);
            if (mine != _generation) return;
            Render(r, done: false);
        }
        catch (Exception e)
        {
            if (mine != _generation) return;
            _preview.Children.Clear();
            ShowError(SettingsText.ErrorText(e));
        }
        UpdateButton();
    }

    private void Render(JsonObject r, bool done)
    {
        _preview.Children.Clear();
        var rules = RuleModel.ObjList(r["rules"]);
        var skipped = RuleModel.ObjList(r["skipped"]);
        var warnings = RuleModel.ObjList(r["warnings"]);
        var sigs = RuleModel.ObjList(r["signatures"]);
        _ruleCount = done ? 0 : rules.Count;
        _signatureCount = done ? 0 : sigs.Count;
        _signatures.Visibility = !done && sigs.Count > 0 ? Visibility.Visible : Visibility.Collapsed;
        _signatures.OnContent = _signatures.OffContent = Loc.Plural("RuleImport_AlsoSignaturesN", sigs.Count);

        if (done)
        {
            var created = (long)(RuleModel.Num(r["created"]) ?? rules.Count);
            var applied = sigs.Count(s => RuleModel.Bool(s, "applied", false));
            var msg = Loc.Plural("RuleImport_Done", created) + (applied > 0 ? " " + Loc.Plural("RuleImport_DoneSignatures", applied) : "");
            _preview.Children.Add(Info(Loc.Get("RuleImport_DoneTitle"), msg + " " + Loc.Get("RuleImport_StartTest"), InfoBarSeverity.Success, id: "import-done",
                action: Button(Loc.Get("RuleImport_SeeRules"), () => Ctx.Navigate("rules"))));
            _content = null;
            _fileName.Text = Loc.Get("RuleImport_NoFile");
            return;
        }

        var sec = Section(_preview, Loc.Format("RuleImport_PreviewTitle", FormatName(RuleModel.Str(r, "format"))));
        if (rules.Count == 0 && sigs.Count == 0) sec.Children.Add(Empty(Loc.Get("RuleImport_Nothing"), Glyphs.Filter));
        foreach (var rule in rules)
        {
            var mode = Badge(Loc.Get("Rules_ModeTest"), Tone.Accent);
            sec.Children.Add(Card(RuleModel.Str(rule, "name"), RuleModel.MatchText(rule), mode, Glyphs.Filter));
        }
        if (rules.Count > 0) sec.Children.Add(Caption(Loc.Get("RuleImport_StartTest")));
        foreach (var w in warnings)
            sec.Children.Add(Info(RuleModel.Str(w, "name"), RuleModel.Str(w, "message"), InfoBarSeverity.Warning));
        if (skipped.Count > 0)
        {
            var sk = Section(_preview, Loc.Plural("RuleImport_Skipped", skipped.Count));
            foreach (var s in skipped) sk.Children.Add(Card(RuleModel.Str(s, "name"), RuleModel.Str(s, "reason"), null, Glyphs.Warning));
        }
        if (sigs.Count > 0)
        {
            var ss = Section(_preview, Loc.Get("RuleImport_SignaturesTitle"));
            foreach (var s in sigs)
            {
                var html = RuleModel.Str(s, "html");
                var text = Postern.Core.Compose.DraftHtml.ToText(html).Trim();
                if (text.Length > 160) text = text[..160] + "…";
                ss.Children.Add(Card(RuleModel.Str(s, "email"), text, null, Glyphs.Signature));
            }
            ss.Children.Add(Caption(Loc.Get("RuleImport_SignaturesNote")));
        }
    }

    private static string FormatName(string format) => format switch
    {
        "gmail" => "Gmail",
        "sieve" => "Sieve",
        "thunderbird" or "thunderbird-prefs" => "Thunderbird",
        _ => format,
    };

    private async Task ImportAsync()
    {
        if (_content is null) return;
        ShowError(null);
        try
        {
            var r = await Ctx.Api.ImportRulesAsync(_content, _name, _mailboxId, dryRun: false, signatures: _signatureCount > 0 && _signatures.IsOn);
            Render(r, done: true);
        }
        catch (Exception e)
        {
            ShowError(SettingsText.ErrorText(e));
        }
        UpdateButton();
    }
}
