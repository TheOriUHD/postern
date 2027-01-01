using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Input;
using Postern.Core.Localization;

namespace Postern.App.Views;

/// <summary>
/// What gives way as the window gets small, so the mail never does: below
/// <see cref="FullSidebar"/> the sidebar is a rail of icons (the whole of it opens over the list),
/// below <see cref="TwoPanes"/> the list has the room and a conversation opens in its place, and a
/// low window drops the list header's extras. Only what is on screen changes: the stored settings
/// stay, and everything comes back as the window grows.
/// </summary>
public sealed partial class MailPage
{
    private const double FullSidebarWidth = 264, RailWidth = 56;
    /// <summary>The narrowest reading pane that can still be read.</summary>
    private const double MinReader = 400;
    /// <summary>Sidebar, a 380 list and a reader wider than <see cref="MinReader"/>.</summary>
    private const double FullSidebar = 1100;
    /// <summary>Rail, list and reader.</summary>
    private const double TwoPanes = 840;
    /// <summary>Lower than this, list above message leaves neither enough, and the header drops the unread bar.</summary>
    private const double LowPane = 600, LowList = 520;
    /// <summary>Under this the date can't share the sender's line; under <see cref="SlimReader"/> the reply buttons are icons.</summary>
    private const double CrowdedReader = 680, SlimReader = 520;
    /// <summary>How much of the reading pane's height subject, chips, summary and invite card may take.</summary>
    private const double ReaderHeadShare = 0.45, MinReaderHead = 90;
    /// <summary>Lower than this, the invite card keeps to title, time and answers.</summary>
    private const double LowReader = 520;
    /// <summary>Under this the signature badge would squeeze the sender's name, so it goes below it.</summary>
    private const double BadgeBelowReader = 860;
    private bool _badgeBelow, _lowReader;

    private bool _rail, _onePane, _low, _shortWindow;
    private bool _sidebarOpen, _sidebarHidden;
    private string _paneSetting = "right";

    private bool Rail => _rail && !_sidebarOpen;

    private void InitAdaptive()
    {
        InitDivider();
        RootGrid.SizeChanged += (_, e) => Adapt(e.NewSize.Width, e.NewSize.Height);
        ListHeader.SizeChanged += (_, e) => { if (e.NewSize.Width != e.PreviousSize.Width) FitListHeader(); };
        ReaderPane.SizeChanged += (_, e) =>
        {
            AdaptReader(e.NewSize.Width);
            ReaderHead.MaxHeight = Math.Max(MinReaderHead, e.NewSize.Height * ReaderHeadShare);
            _lowReader = e.NewSize.Height < LowReader;
            ApplyInviteCompact();
        };
    }

    private bool _slimReader, _crowdedReader;

    /// <summary>
    /// A reading pane short of room: the date moves under the sender, so name and address keep their
    /// line; slimmer still, Reply all and Forward are icons, so "Reply…" keeps its words.
    /// </summary>
    private void AdaptReader(double width)
    {
        if (width <= 0) return;
        PlaceSignatureBadge(width < BadgeBelowReader);
        var (slim, crowded) = (width < SlimReader, width < CrowdedReader);
        if (crowded != _crowdedReader && MsgReply.Parent is StackPanel actions)
        {
            _crowdedReader = crowded;
            if (crowded)
            {
                actions.Children.Remove(MsgDate);
                MsgPeople.Children.Insert(Math.Min(2, MsgPeople.Children.Count), MsgDate);
            }
            else
            {
                MsgPeople.Children.Remove(MsgDate);
                var at = _detailsButton is null ? actions.Children.IndexOf(MsgReply) : actions.Children.IndexOf(_detailsButton);
                actions.Children.Insert(Math.Max(0, at), MsgDate);
            }
        }
        if (slim == _slimReader) return;
        _slimReader = slim;
        // Replying to this message stays in its menu and in the bar below.
        MsgReply.Visibility = slim ? Visibility.Collapsed : Visibility.Visible;
        var text = slim ? Visibility.Collapsed : Visibility.Visible;
        ReplyBarAltText.Visibility = ReplyBarForwardText.Visibility = ReplyBarKeys.Visibility = text;
        ToolTipService.SetToolTip(ReplyBarAlt, slim ? ReplyBarAltText.Text : null);
        ToolTipService.SetToolTip(ReplyBarForward, slim ? ReplyBarForwardText.Text : null);
    }

    private void PlaceSignatureBadge(bool below)
    {
        if (below == _badgeBelow || _sigHost is null || MsgReply.Parent is not StackPanel actions) return;
        _badgeBelow = below;
        if (below)
        {
            actions.Children.Remove(_sigHost);
            _sigHost.HorizontalAlignment = HorizontalAlignment.Left;
            MsgPeople.Children.Add(_sigHost);
        }
        else
        {
            MsgPeople.Children.Remove(_sigHost);
            actions.Children.Insert(0, _sigHost);
        }
    }

    /// <summary>The list has little height: its header keeps to title, buttons and filters.</summary>
    private bool ShortList => _shortWindow || _paneMode == "bottom" && RootGrid.ActualHeight < 900;

    private string EffectivePane(string setting) => setting != "off" && (_onePane || setting == "bottom" && _low) ? "off" : setting;

    private void Adapt(double width, double height)
    {
        if (width <= 0) return;
        DispatcherQueue.TryEnqueue(SizePanes);
        var (rail, narrow, low, shortWindow) = (width < FullSidebar, width < TwoPanes, height < LowPane, height < LowList);
        if (shortWindow != _shortWindow)
        {
            _shortWindow = shortWindow;
            UpdateListChrome();
        }
        if (narrow != _onePane || low != _low)
        {
            (_onePane, _low) = (narrow, low);
            ApplyPaneMode(_paneSetting);
        }
        if (rail != _rail)
        {
            _rail = rail;
            _sidebarOpen = false;
            ApplySidebar();
        }
    }

    /// <summary>The sidebar as it should be now: whole, a rail, open over the list, or hidden.</summary>
    private void ApplySidebar()
    {
        var rail = Rail;
        var width = _sidebarHidden ? 0 : _rail ? RailWidth : FullSidebarWidth;
        RootGrid.ColumnDefinitions[0].Width = new GridLength(width);
        SizeListColumn();
        NavPane.Visibility = _sidebarHidden && !_sidebarOpen ? Visibility.Collapsed : Visibility.Visible;
        Grid.SetColumnSpan(NavPane, _sidebarOpen ? 3 : 1);
        NavPane.Width = _sidebarOpen ? FullSidebarWidth : double.NaN;
        NavPane.HorizontalAlignment = _sidebarOpen ? HorizontalAlignment.Left : HorizontalAlignment.Stretch;
        Canvas.SetZIndex(NavPane, _sidebarOpen ? 10 : 0);
        NavOverlayBack.Visibility = NavScrim.Visibility = _sidebarOpen ? Visibility.Visible : Visibility.Collapsed;

        var text = rail ? Visibility.Collapsed : Visibility.Visible;
        SidebarButton.Visibility = _rail ? Visibility.Visible : Visibility.Collapsed;
        var toggle = Loc.Get("MailNav_SidebarToggle");
        Microsoft.UI.Xaml.Automation.AutomationProperties.SetName(SidebarButton, toggle);
        ToolTipService.SetToolTip(SidebarButton, toggle);
        NewMessageText.Visibility = RuleQueueText.Visibility = RuleQueueCount.Visibility = UpdateText.Visibility = AccountText.Visibility = text;
        SyncStatusText.Visibility = SyncStatusPercent.Visibility = text;
        NewMessageButton.Padding = rail ? new Thickness(0, 7, 0, 7) : new Thickness(12, 7, 12, 7);
        NewMessageButton.Margin = new Thickness(rail ? 2 : 4, 0, rail ? 2 : 4, 8);
        ToolTipService.SetToolTip(NewMessageButton, rail ? NewMessageText.Text : null);
        RuleQueueLink.Padding = UpdateLink.Padding = rail ? new Thickness(12, 7, 0, 7) : new Thickness(12, 7, 10, 7);
        AccountButton.Padding = rail ? new Thickness(8, 8, 0, 8) : new Thickness(10, 8, 10, 8);
        SyncStatus.Margin = rail ? new Thickness(10, 8, 10, 2) : new Thickness(12, 8, 12, 2);
        foreach (var i in _nav) i.SetCompact(rail);
    }

    /// <summary>View → sidebar (and its shortcut): opens it over the list where only the rail fits.</summary>
    private void ToggleSidebar()
    {
        if (_rail) _sidebarOpen = !_sidebarOpen;
        else _sidebarHidden = !_sidebarHidden;
        if (_rail) _sidebarHidden = false;
        ApplySidebar();
    }

    private void CloseSidebar()
    {
        if (!_sidebarOpen) return;
        _sidebarOpen = false;
        ApplySidebar();
    }

    private void OnSidebarButton(object sender, RoutedEventArgs e) => ToggleSidebar();

    private void OnNavScrim(object sender, TappedRoutedEventArgs e) => CloseSidebar();
}
