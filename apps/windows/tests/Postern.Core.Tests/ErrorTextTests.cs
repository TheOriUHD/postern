using System.Net;
using System.Text.Json;
using Postern.Core.Api;
using Postern.Core.Settings;
using Xunit;

namespace Postern.Core.Tests;

/// <summary>Which words of an error reach a person; the same cases as web, core and Swift.</summary>
public class ErrorTextTests
{
    private static JsonElement Cases()
    {
        var dir = new DirectoryInfo(AppContext.BaseDirectory);
        while (dir is not null && !File.Exists(Path.Combine(dir.FullName, "packages/protocol/testdata/error-text-cases.json"))) dir = dir.Parent;
        return JsonDocument.Parse(File.ReadAllText(Path.Combine(dir!.FullName, "packages/protocol/testdata/error-text-cases.json"))).RootElement;
    }

    [Fact]
    public void SentencesAreShownAndTechnicalTextIsNot()
    {
        foreach (var m in Cases().GetProperty("readable").EnumerateArray()) Assert.NotNull(SettingsText.Readable(m.GetString()));
        foreach (var m in Cases().GetProperty("technical").EnumerateArray()) Assert.Null(SettingsText.Readable(m.GetString()));
    }

    [Fact]
    public void AnswersFollowTheHubsFlag()
    {
        foreach (var c in Cases().GetProperty("answers").EnumerateArray())
        {
            var body = JsonSerializer.Serialize(new { error = new { code = c.GetProperty("code").GetString(), message = c.GetProperty("message").GetString(), userText = c.GetProperty("userText").GetBoolean() } });
            var error = PosternApiClient.ErrorFromBody((HttpStatusCode)c.GetProperty("status").GetInt32(), body);
            var text = SettingsText.ErrorText(error, "fallback");
            Assert.Equal(c.GetProperty("shown").GetBoolean(), text.StartsWith(c.GetProperty("message").GetString()!.TrimEnd('.'), StringComparison.Ordinal));
        }
    }
}
