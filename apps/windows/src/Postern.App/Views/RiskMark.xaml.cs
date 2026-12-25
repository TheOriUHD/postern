using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Postern.Core.Localization;
using Postern.Core.Models;

namespace Postern.App.Views;

public sealed partial class RiskMark : UserControl
{
    public static readonly DependencyProperty LevelProperty =
        DependencyProperty.Register(nameof(Level), typeof(string), typeof(RiskMark), new PropertyMetadata(null, (d, _) => ((RiskMark)d).Update()));
    public static readonly DependencyProperty IsWordProperty =
        DependencyProperty.Register(nameof(IsWord), typeof(bool), typeof(RiskMark), new PropertyMetadata(false, (d, _) => ((RiskMark)d).Update()));

    public RiskMark()
    {
        InitializeComponent();
        Update();
    }

    /// <summary><see cref="RiskLevel"/>, or null (nothing shown).</summary>
    public string? Level
    {
        get => (string?)GetValue(LevelProperty);
        set => SetValue(LevelProperty, value);
    }

    public bool IsWord
    {
        get => (bool)GetValue(IsWordProperty);
        set => SetValue(IsWordProperty, value);
    }

    /// <summary>"Possible scam" / "Suspicious"; empty without a risk.</summary>
    public static string Word(string? level) => level switch
    {
        RiskLevel.Dangerous => Loc.Get("MailRisk_WordDangerous"),
        RiskLevel.Suspicious => Loc.Get("MailRisk_WordSuspicious"),
        _ => "",
    };

    private void Update()
    {
        var danger = Level == RiskLevel.Dangerous;
        var suspicious = Level == RiskLevel.Suspicious;
        Visibility = danger || suspicious ? Visibility.Visible : Visibility.Collapsed;
        Danger.Visibility = danger && !IsWord ? Visibility.Visible : Visibility.Collapsed;
        Suspicious.Visibility = suspicious && !IsWord ? Visibility.Visible : Visibility.Collapsed;
        DangerWord.Visibility = danger && IsWord ? Visibility.Visible : Visibility.Collapsed;
        SuspiciousWord.Visibility = suspicious && IsWord ? Visibility.Visible : Visibility.Collapsed;
        DangerWord.Text = Word(RiskLevel.Dangerous);
        SuspiciousWord.Text = Word(RiskLevel.Suspicious);
        ToolTipService.SetToolTip(this, Word(Level));
        AutomationProperties.SetName(this, Word(Level));
    }
}
