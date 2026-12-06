using System.Text.Json.Nodes;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Postern.Core.Settings;
using static Postern.App.Views.Settings.SettingsUi;

namespace Postern.App.Views.Settings;

/// <summary>
/// "Test against recent mail" beside the editor (web: RuleEditor.tsx TestPanel): 450 ms after the
/// last change the rule as it stands goes to POST /rules/test; the panel shows how many of the
/// recent messages match and what each step would do. Nothing is changed.
/// </summary>
public sealed partial class RuleEditorPage
{
    private Border _testPanel = null!;
    private readonly StackPanel _testBody = new() { Spacing = 8 };
    private readonly ProgressRing _testRing = new() { Width = 14, Height = 14, IsActive = true, Visibility = Visibility.Collapsed };
    private DispatcherTimer? _testTimer;
    private CancellationTokenSource? _testCts;
    private string? _lastRequest;
    private bool _testScheduled;
    private JsonObject? _result;
    private string? _testError;
    private bool _testBusy;
    private bool _showAll;

    private void BuildTestPanel()
    {
        var head = new Grid { ColumnSpacing = 8 };
        head.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        head.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        head.Children.Add(HStack(8, Icon(Glyphs.Flask, 16), Strong("Test against recent mail")));
        Grid.SetColumn(_testRing, 1);
        head.Children.Add(_testRing);
        var sp = new StackPanel { Spacing = 10 };
        sp.Children.Add(head);
        sp.Children.Add(_testBody);
        _testPanel = CardBorder(sp);
        WithId(_testPanel, "rule-test", "Test against recent mail");
        AutomationProperties.SetLiveSetting(_testBody, Microsoft.UI.Xaml.Automation.Peers.AutomationLiveSetting.Polite);
        RenderTest();
    }

    private void StopTest()
    {
        _testTimer?.Stop();
        _testCts?.Cancel();
    }

    /// <summary>Starts the test again when the rule changed in a way that matters to it.</summary>
    private void ScheduleTest()
    {
        var req = RuleModel.Testable(_d) ? RuleModel.TestRequestFromDraft(_d).ToJsonString() : null;
        if (_testScheduled && req == _lastRequest) return;
        _testScheduled = true;
        _lastRequest = req;
        StopTest();
        if (req is null)
        {
            _result = null;
            _testError = null;
            _testBusy = false;
            RenderTest();
            return;
        }
        _testBusy = true;
        _testRing.Visibility = Visibility.Visible;
        if (_testTimer is null)
        {
            _testTimer = new DispatcherTimer { Interval = TimeSpan.FromMilliseconds(450) };
            _testTimer.Tick += (s, e) =>
            {
                _testTimer.Stop();
                _ = RunTestAsync();
            };
        }
        _testTimer.Start();
    }

    private async Task RunTestAsync()
    {
        var req = _lastRequest;
        if (req is null) return;
        var cts = new CancellationTokenSource();
        _testCts = cts;
        try
        {
            var r = await Ctx.Api.SendJsonAsync(HttpMethod.Post, "/api/v1/rules/test", JsonNode.Parse(req), cts.Token);
            if (cts.IsCancellationRequested) return;
            _result = r as JsonObject ?? new JsonObject();
            _testError = null;
            if (_test.Count > 0)
            {
                _test = [];
                RefreshView();
            }
        }
        catch (Exception e)
        {
            if (cts.IsCancellationRequested) return;
            if (SettingsText.ParseFieldError(e) is { } fe)
            {
                _test = new Dictionary<string, string> { [RuleModel.FieldKeyForPath(_d, fe.Path)] = fe.Message };
                _testError = "Fix the marked field to see what the rule catches.";
                RefreshView();
            }
            else
            {
                _testError = SettingsText.ErrorText(e, "The test didn't run. Try again.");
            }
        }
        finally
        {
            if (!cts.IsCancellationRequested)
            {
                _testBusy = false;
                RenderTest();
            }
        }
    }

    private void RenderTest()
    {
        _testRing.Visibility = _testBusy ? Visibility.Visible : Visibility.Collapsed;
        _testBody.Children.Clear();
        if (_testError is not null)
        {
            var e = Text(_testError);
            e.Foreground = Res("SystemFillColorCriticalBrush");
            WithId(e, "rule-test-error");
            _testBody.Children.Add(e);
            return;
        }
        if (!RuleModel.Testable(_d))
        {
            _testBody.Children.Add(Caption("Add a condition to see which of your recent messages it catches. Nothing is changed."));
            return;
        }
        if (_result is null)
        {
            _testBody.Children.Add(Caption("Checking your recent mail…"));
            return;
        }
        var messages = RuleModel.ObjList(_result["messages"]);
        if (messages.Count == 0)
        {
            var n = (long)(RuleModel.Num(_result["count"]) ?? 0);
            _testBody.Children.Add(BigCount(n));
            _testBody.Children.Add(Caption(SettingsText.Plural(n, "{n} conversation matches.", "{n} conversations match.")));
            return;
        }
        var matched = messages.Where(m => RuleModel.Bool(m, "matched", false)).ToList();
        var undecided = messages.Count(m => RuleModel.Bool(m, "undecided", false));
        var scanned = (long)(RuleModel.Num(_result["scanned"]) ?? messages.Count);
        _testBody.Children.Add(BigCount(matched.Count));
        _testBody.Children.Add(Caption($"of your last {SettingsText.Count(scanned)} messages match. Nothing was changed."));
        if (undecided > 0)
            _testBody.Children.Add(Caption(SettingsText.Plural(undecided, "{n} message needs its text to decide, which didn't load in time.", "{n} messages need their text to decide, which didn't load in time.")));
        var shown = _showAll ? messages : matched;
        if (shown.Count > 0)
        {
            var list = new StackPanel { Spacing = 10, Margin = new Thickness(0, 4, 0, 0) };
            WithId(list, "rule-test-messages");
            foreach (var m in shown) list.Children.Add(Sample(m));
            _testBody.Children.Add(list);
        }
        var toggle = Link(_showAll ? "Show only matches" : $"Show all {SettingsText.Count(messages.Count)} messages", () =>
        {
            _showAll = !_showAll;
            RenderTest();
        }, "rule-test-toggle");
        _testBody.Children.Add(toggle);
    }

    private static TextBlock BigCount(long n)
    {
        var t = Text(SettingsText.Count(n), "TitleLargeTextBlockStyle", wrap: false);
        WithId(t, "rule-test-count");
        return t;
    }

    /// <summary>One recent message: sender, date, subject, and what would happen to it.</summary>
    private static StackPanel Sample(JsonObject m)
    {
        var isMatch = RuleModel.Bool(m, "matched", false);
        var sp = new StackPanel { Spacing = 1, Opacity = isMatch ? 1 : 0.6 };
        var from = m["from"] as JsonObject;
        var who = RuleModel.Str(from, "name") is { Length: > 0 } n ? n : RuleModel.Str(from, "email");
        var top = new Grid { ColumnSpacing = 8 };
        top.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        top.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        top.Children.Add(Text(who, "BodyStrongTextBlockStyle", wrap: false));
        var date = Caption(SettingsText.Date(m["date"]) is { } d ? SettingsText.ListDate(d) : "");
        date.TextWrapping = TextWrapping.NoWrap;
        Grid.SetColumn(date, 1);
        top.Children.Add(date);
        sp.Children.Add(top);
        var subject = RuleModel.Str(m, "subject");
        sp.Children.Add(Text(subject.Length > 0 ? subject : "(no subject)", "BodyTextBlockStyle", wrap: false));
        if (isMatch)
        {
            foreach (var a in RuleModel.ObjList(m["actions"]))
            {
                var skipped = RuleModel.Str(a, "outcome") == "skipped";
                var line = "· " + RuleModel.Str(a, "summary");
                if (skipped) line += " · " + (RuleModel.Str(a, "detail") is { Length: > 0 } det ? det : "skipped");
                var t = Caption(line);
                if (skipped) t.Opacity = 0.7;
                sp.Children.Add(t);
            }
        }
        else
        {
            sp.Children.Add(Caption(RuleModel.Bool(m, "undecided", false) ? "Can't tell yet" : "No match"));
        }
        AutomationProperties.SetName(sp, $"{who}, {subject}");
        return sp;
    }
}
