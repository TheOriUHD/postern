namespace Postern.Core.Rendering;

/// <summary>
/// Removes tracking parameters from a link before it opens (AccountSettings.stripLinkTracking):
/// the same list as the Hub's sanitizer, packages/core util/linkTracking.ts and PosternKit, so a
/// link opened from a plain-text message or one Postern linkified itself is as clean as the links
/// the Hub already cleaned in HTML mail. Only http(s) links; everything else (other parameters,
/// their order, the fragment) stays exactly as written.
/// </summary>
public static class LinkTracking
{
    private static readonly HashSet<string> Exact = new((
        "fbclid gclid gclsrc dclid gbraid wbraid msclkid mc_cid mc_eid _hsenc _hsmi __hstc __hssc __hsfp hsctatracking " +
        "mkt_tok yclid igshid _ga _gl oly_anon_id oly_enc_id rb_clickid s_cid vero_conv vero_id wickedid ttclid twclid " +
        "li_fat_id epik sc_cid ml_subscriber ml_subscriber_hash trk_contact trk_msg trk_module trk_sid"
    ).Split(' '), StringComparer.OrdinalIgnoreCase);

    /// <summary>Whether a query parameter name is a tracking parameter (case-insensitive).</summary>
    public static bool IsTrackingParam(string name)
    {
        var n = name;
        try
        {
            n = Uri.UnescapeDataString(name.Replace('+', ' '));
        }
        catch (UriFormatException)
        {
        }
        return n.StartsWith("utm_", StringComparison.OrdinalIgnoreCase) || Exact.Contains(n);
    }

    /// <summary>The link without tracking parameters; unchanged when it has none or is not an http(s) link.</summary>
    public static string Strip(string url)
    {
        if (string.IsNullOrEmpty(url)) return url;
        if (!url.StartsWith("http://", StringComparison.OrdinalIgnoreCase) && !url.StartsWith("https://", StringComparison.OrdinalIgnoreCase)) return url;
        var hash = url.IndexOf('#');
        var fragment = hash >= 0 ? url[hash..] : "";
        var beforeHash = hash >= 0 ? url[..hash] : url;
        var q = beforeHash.IndexOf('?');
        if (q < 0) return url;
        var path = beforeHash[..q];
        var query = beforeHash[(q + 1)..];
        var kept = new List<string>();
        var removed = 0;
        foreach (var p in query.Split('&'))
        {
            if (p.Length == 0) continue;
            var eq = p.IndexOf('=');
            if (IsTrackingParam(eq >= 0 ? p[..eq] : p)) removed++;
            else kept.Add(p);
        }
        if (removed == 0) return url;
        return path + (kept.Count > 0 ? "?" + string.Join('&', kept) : "") + fragment;
    }

    /// <summary>How many of these links lose a parameter.</summary>
    public static int CountCleaned(IEnumerable<string> urls) => urls.Count(u => Strip(u) != u);
}
