using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Controls.Primitives;
using Postern.App.Services;
using Postern.Core.Api;
using Postern.Core.Compose;
using Postern.Core.Localization;
using Postern.Core.Models;

namespace Postern.App.Views;

/// <summary>The "Signed" toggle next to From (docs/dev/SMIME.md): shown only for an address with a certificate.</summary>
public sealed partial class ComposeWindow
{
    /// <summary>Settings added, changed or removed a certificate: open messages look again.</summary>
    internal static event Action<AppSession>? CertificatesChanged;

    internal static void NotifyCertificatesChanged(AppSession s) => CertificatesChanged?.Invoke(s);

    /// <summary>The person's choice for this message; null: the certificate of the From address decides.</summary>
    private bool? _sign;
    private List<SmimeCertificate>? _certificates;
    private readonly ToggleButton _signed = new() { Visibility = Visibility.Collapsed, VerticalAlignment = VerticalAlignment.Center, Padding = new Thickness(10, 4, 10, 5) };

    private ToggleButton BuildSignedToggle()
    {
        Id(_signed, "ComposeSigned", Loc.Get("Compose_Signed"));
        _signed.Click += (_, _) =>
        {
            _sign = _signed.IsChecked == true;
            UpdateSigned();
            Touch("sign");
        };
        void OnChanged(AppSession s)
        {
            if (s == _session) DispatcherQueue.TryEnqueue(() => _ = LoadCertificatesAsync());
        }
        CertificatesChanged += OnChanged;
        Closed += (_, _) => CertificatesChanged -= OnChanged;
        return _signed;
    }

    private async Task LoadCertificatesAsync()
    {
        try
        {
            _certificates = await Api.GetSmimeCertificatesAsync();
        }
        catch (PosternApiException e)
        {
            // An older Hub, or the Hub is away: no toggle, and the sending side decides.
            Log.Info("compose: certificates: " + e.Message);
        }
        UpdateSigned();
    }

    private void UpdateSigned()
    {
        var cert = Signing.For(_certificates, CurrentIdentity?.Email);
        _signed.Visibility = Signing.ToggleShown(cert, _sign) ? Visibility.Visible : Visibility.Collapsed;
        var on = Signing.ToggleOn(cert, _sign);
        _signed.IsChecked = on;
        _signed.Content = IconText(on ? "\uEA18" : "\uE785", Loc.Get(on ? "Compose_Signed" : "Compose_NotSigned"));
        var tip = Loc.Get(cert?.Expired == true ? "Compose_SignedExpiredTip" : on ? "Compose_SignedOnTip" : "Compose_SignedOffTip");
        ToolTipService.SetToolTip(_signed, tip);
        AutomationProperties.SetHelpText(_signed, tip);
    }
}
