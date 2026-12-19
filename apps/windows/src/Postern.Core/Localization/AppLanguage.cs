namespace Postern.Core.Localization;

/// <summary>
/// Which language the app shows. The account setting (AccountSettings.language, synced: "system",
/// "en", "de" or any BCP 47 tag) applies to every device; this computer can override it
/// ("account" = same as the account, the default).
/// </summary>
public static class AppLanguage
{
    /// <summary>The local choice that follows the account's language.</summary>
    public const string FollowAccount = "account";
    public const string System = "system";

    /// <summary>The local choices, in the order of the picker.</summary>
    public static readonly string[] LocalChoices = [FollowAccount, System, "en", "de"];

    /// <summary>The account choices, in the order of the picker.</summary>
    public static readonly string[] AccountChoices = [System, "en", "de"];

    /// <summary>
    /// The language to show: the local override unless it follows the account, else the account
    /// setting, else the system's. Returns "system" or a language tag.
    /// </summary>
    public static string Effective(string? local, string? account)
    {
        var l = Clean(local);
        if (l is not null && l != FollowAccount) return l;
        var a = Clean(account);
        return a is null || a == FollowAccount ? System : a;
    }

    /// <summary>
    /// The language Postern has text for: "en", "de", or "system" (which follows Windows and falls
    /// back to English). "de-AT" is German; a language without text follows the system.
    /// </summary>
    public static string Supported(string effective)
    {
        var t = (Clean(effective) ?? System).ToLowerInvariant();
        if (t == "en" || t.StartsWith("en-", StringComparison.Ordinal)) return "en";
        if (t == "de" || t.StartsWith("de-", StringComparison.Ordinal)) return "de";
        return System;
    }

    /// <summary>
    /// The culture dates and numbers use for a language ("en" or "de") on a system whose own culture
    /// is <paramref name="system"/> ("en-GB", "de-AT", "fr-FR"): the system's culture when it speaks
    /// that language, so a UK user keeps day-first dates and a 24-hour clock. Otherwise English is
    /// en-US only for US systems and en-GB everywhere else; German is de-DE.
    /// Mirrors the web app's englishLocaleFor.
    /// </summary>
    public static string FormatCulture(string lang, string? system)
    {
        var parts = (system ?? "").Replace('_', '-').Split('-', StringSplitOptions.RemoveEmptyEntries);
        var sysLang = parts.Length > 0 ? parts[0].ToLowerInvariant() : "";
        var region = parts.Skip(1).FirstOrDefault(p => p.Length == 2 && p.All(char.IsLetter))?.ToUpperInvariant();
        if (lang == "de") return sysLang == "de" && region is not null ? "de-" + region : "de-DE";
        if (sysLang == "en") return region is not null ? "en-" + region : "en-US";
        return region == "US" ? "en-US" : "en-GB";
    }

    /// <summary>A saved local choice: one of <see cref="LocalChoices"/>; anything else follows the account.</summary>
    public static string NormalizeLocal(string? v) => v is System or "en" or "de" ? v : FollowAccount;

    private static string? Clean(string? s) => string.IsNullOrWhiteSpace(s) ? null : s.Trim();
}
