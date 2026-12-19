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
}
