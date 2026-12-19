using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Postern.Core.Localization;

namespace Postern.App.Views;

/// <summary>Starting, signing out, or "couldn't open your mail" with Try again.</summary>
public sealed partial class StatusPage : UserControl
{
    public enum Mode { Starting, SigningOut, Failed }

    public event Action? RetryRequested;
    public event Action? SignOutRequested;

    public StatusPage(Mode mode, string hubName, (string Title, string Detail)? problem = null, string technical = "")
    {
        var panel = new StackPanel { MaxWidth = 460, Spacing = 12, HorizontalAlignment = HorizontalAlignment.Center, VerticalAlignment = VerticalAlignment.Center };
        if (mode != Mode.Failed)
        {
            panel.Children.Add(new ProgressRing { IsActive = true, Width = 40, Height = 40 });
            panel.Children.Add(new TextBlock
            {
                Text = mode == Mode.Starting
                    ? (string.IsNullOrEmpty(hubName) ? Loc.Get("Status_Opening") : Loc.Format("Status_OpeningFromHub", hubName))
                    : Loc.Get("Status_SigningOut"),
                Style = (Style)Application.Current.Resources["BodyStrongTextBlockStyle"],
                HorizontalAlignment = HorizontalAlignment.Center,
            });
        }
        else
        {
            var (title, detail) = problem ?? (Loc.Get("Status_FailedTitle"), Loc.Get("Status_FailedDetail"));
            panel.Children.Add(new TextBlock { Text = title, Style = (Style)Application.Current.Resources["SubtitleTextBlockStyle"], TextWrapping = TextWrapping.Wrap });
            panel.Children.Add(new TextBlock { Text = detail, TextWrapping = TextWrapping.Wrap });
            var buttons = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 8 };
            var retry = new Button { Content = Loc.Get("Status_TryAgain"), Style = (Style)Application.Current.Resources["AccentButtonStyle"] };
            retry.Click += (_, _) => RetryRequested?.Invoke();
            var signOut = new Button { Content = Loc.Get("Status_SignOutComputer") };
            signOut.Click += (_, _) => SignOutRequested?.Invoke();
            buttons.Children.Add(retry);
            buttons.Children.Add(signOut);
            panel.Children.Add(buttons);
            if (!string.IsNullOrWhiteSpace(technical))
            {
                panel.Children.Add(new Expander
                {
                    Header = Loc.Get("Status_Details"),
                    HorizontalAlignment = HorizontalAlignment.Stretch,
                    HorizontalContentAlignment = HorizontalAlignment.Stretch,
                    Content = new TextBlock
                    {
                        Text = technical,
                        IsTextSelectionEnabled = true,
                        TextWrapping = TextWrapping.Wrap,
                        FontFamily = new Microsoft.UI.Xaml.Media.FontFamily("Cascadia Mono, Consolas"),
                        FontSize = 12,
                    },
                });
            }
        }
        Content = panel;
    }
}
