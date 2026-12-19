using Postern.Core.Localization;

namespace Postern.Core.Tests;

public class AppLanguageTests
{
    [Theory]
    [InlineData("de", "en", "de")]          // this computer's choice wins
    [InlineData("system", "de", "system")]
    [InlineData("account", "de", "de")]     // same as the account
    [InlineData(null, "en", "en")]
    [InlineData("", "de", "de")]
    [InlineData("account", null, "system")] // nothing synced yet
    [InlineData("account", "", "system")]
    [InlineData("account", "system", "system")]
    [InlineData("account", "fr-CA", "fr-CA")]
    public void Effective(string? local, string? account, string expected) =>
        Assert.Equal(expected, AppLanguage.Effective(local, account));

    [Theory]
    [InlineData("en", "en")]
    [InlineData("en-GB", "en")]
    [InlineData("de", "de")]
    [InlineData("de-AT", "de")]
    [InlineData("DE", "de")]
    [InlineData("fr", "system")] // no French text: follows Windows (English fallback)
    [InlineData("system", "system")]
    public void Supported(string effective, string expected) =>
        Assert.Equal(expected, AppLanguage.Supported(effective));

    [Theory]
    [InlineData(null, "account")]      // never chosen: follows the account
    [InlineData("account", "account")]
    [InlineData("system", "system")]
    [InlineData("en", "en")]           // saved before the account setting: still an override
    [InlineData("de", "de")]
    [InlineData("klingon", "account")]
    public void NormalizeLocal(string? saved, string expected) =>
        Assert.Equal(expected, AppLanguage.NormalizeLocal(saved));

    // FEATURE-DEPTH bug 55: English must not force US dates on UK and EU users.
    [Theory]
    [InlineData("en", "en-GB", "en-GB")]
    [InlineData("en", "en-AU", "en-AU")]
    [InlineData("en", "en-US", "en-US")]
    [InlineData("en", "en", "en-US")]
    [InlineData("en", "de-DE", "en-GB")]   // English text on a German Windows: day-first, 24-hour
    [InlineData("en", "fr-FR", "en-GB")]
    [InlineData("en", "es-US", "en-US")]
    [InlineData("en", "", "en-GB")]
    [InlineData("de", "de-AT", "de-AT")]
    [InlineData("de", "de-CH", "de-CH")]
    [InlineData("de", "en-US", "de-DE")]
    [InlineData("de", "de", "de-DE")]
    public void FormatCulture(string lang, string system, string expected) =>
        Assert.Equal(expected, AppLanguage.FormatCulture(lang, system));
}
