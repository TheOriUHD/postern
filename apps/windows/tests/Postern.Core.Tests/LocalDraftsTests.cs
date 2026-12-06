using System.Text.Json.Nodes;
using Postern.Core.Compose;
using Xunit;

namespace Postern.Core.Tests;

/// <summary>The copy of unsaved text kept on this computer (web localDrafts.ts and compose-store.test.ts).</summary>
public class LocalDraftsTests
{
    private DateTimeOffset _now = new(2026, 12, 6, 10, 0, 0, TimeSpan.Zero);

    private LocalDrafts Make(IDraftCopyStore store) => new(store, () => _now);

    private static JsonObject Copy(string id, string user, string body = "<p>Hi</p>", string quote = "") => new()
    {
        ["v"] = 1,
        ["id"] = id,
        ["userId"] = user,
        ["at"] = 0,
        ["onServer"] = false,
        ["fields"] = new JsonObject { ["identityId"] = null, ["to"] = new JsonArray(), ["cc"] = new JsonArray(), ["bcc"] = new JsonArray(), ["subject"] = "S", ["attachments"] = new JsonArray() },
        ["body"] = body,
        ["signature"] = null,
        ["signatureRemoved"] = false,
        ["quote"] = quote,
        ["showCc"] = false,
        ["touched"] = new JsonArray("body"),
        ["followUp"] = null,
    };

    [Fact]
    public void WritesStampsAndReadsBackOnlyForTheSamePerson()
    {
        var local = Make(new MemoryDraftCopyStore());
        Assert.True(local.Write(Copy("dr_1", "usr_1")));
        var back = local.Get("dr_1", "usr_1");
        Assert.NotNull(back);
        Assert.Equal(_now.ToUnixTimeMilliseconds(), (long)back!["at"]!);
        Assert.Equal("<p>Hi</p>", (string?)back["body"]);
        Assert.Null(local.Get("dr_1", "usr_2"));
        local.Remove("dr_1");
        Assert.Null(local.Get("dr_1", "usr_1"));
    }

    [Fact]
    public void ListsOnlyThisPersonsCopiesOldestFirst()
    {
        var local = Make(new MemoryDraftCopyStore());
        local.Write(Copy("b", "usr_1", "<p>second</p>"));
        _now = _now.AddMinutes(-5);
        local.Write(Copy("a", "usr_1", "<p>first</p>"));
        local.Write(Copy("x", "usr_2", "<p>someone else</p>"));
        Assert.Equal(["<p>first</p>", "<p>second</p>"], local.List("usr_1").Select(c => (string?)c["body"]));
        Assert.Single(local.List("usr_2"));
    }

    [Fact]
    public void CopiesOlderThanThirtyDaysAreThrownAwayUnseen()
    {
        var store = new MemoryDraftCopyStore();
        var local = Make(store);
        local.Write(Copy("old", "usr_1"));
        _now = _now.AddDays(30).AddMinutes(1);
        local.Write(Copy("new", "usr_1"));
        Assert.Equal(["new"], local.List("usr_1").Select(c => (string?)c["id"]));
        Assert.DoesNotContain(LocalDrafts.Prefix + "old", store.Keys());
    }

    [Fact]
    public void UnreadableCopiesAreRemoved()
    {
        var store = new MemoryDraftCopyStore();
        store.Set(LocalDrafts.Prefix + "broken", "{not json");
        store.Set(LocalDrafts.Prefix + "v2", "{\"v\":2,\"id\":\"v2\",\"userId\":\"usr_1\",\"body\":\"\",\"fields\":{}}");
        store.Set("something-else", "kept: not one of ours");
        var local = Make(store);
        Assert.Empty(local.List("usr_1"));
        Assert.Equal(["something-else"], store.Keys());
    }

    [Fact]
    public void ClearKeepsOnlyTheGivenPerson()
    {
        var local = Make(new MemoryDraftCopyStore());
        local.Write(Copy("a", "usr_1"));
        local.Write(Copy("b", "usr_2"));
        local.Clear(keepUserId: "usr_1");
        Assert.Single(local.List("usr_1"));
        Assert.Empty(local.List("usr_2"));
        local.Clear();
        Assert.Empty(local.List("usr_1"));
    }

    [Fact]
    public void TooBigDropsTheQuotedOriginalFirst()
    {
        var store = new MemoryDraftCopyStore { Limit = 900 };
        var local = Make(store);
        var big = new string('q', 2000);
        Assert.True(local.Write(Copy("a", "usr_1", quote: big)));
        var back = local.Get("a", "usr_1")!;
        Assert.Equal("", (string?)back["quote"]);
        Assert.True((bool)back["quoteDropped"]!);
        // Even without the quote it does not fit: not stored, and the caller is told.
        Assert.False(local.Write(Copy("b", "usr_1", body: new string('b', 2000))));
    }

    [Fact]
    public void NoStoreMeansNothingIsKept()
    {
        var local = new LocalDrafts(null);
        Assert.False(local.Write(Copy("a", "usr_1")));
        Assert.Empty(local.List("usr_1"));
    }

    [Fact]
    public void FolderStoreKeepsOneFilePerCopyAndSurvivesARestart()
    {
        var dir = Path.Combine(Path.GetTempPath(), "postern-local-drafts-" + Guid.NewGuid().ToString("N"));
        try
        {
            var local = Make(new FolderDraftCopyStore(dir));
            Assert.True(local.Write(Copy("local-1:x/y", "usr_1")));
            Assert.Single(Directory.GetFiles(dir, "*.json"));
            // A new start: a new store on the same folder.
            var again = Make(new FolderDraftCopyStore(dir));
            Assert.Equal(["local-1:x/y"], again.List("usr_1").Select(c => (string?)c["id"]));
            again.Remove("local-1:x/y");
            Assert.Empty(Directory.GetFiles(dir));
        }
        finally
        {
            if (Directory.Exists(dir)) Directory.Delete(dir, true);
        }
    }
}

/// <summary>Templates and the AI button in the composer (web Composer.tsx).</summary>
public class ComposeTemplateTests
{
    [Fact]
    public void ParsesAndSortsLikeTheWeb()
    {
        var answer = JsonNode.Parse("""{"templates":[{"id":"t2","name":"Later","html":"<p>b</p>","sortOrder":2},{"id":"t1","name":"Thanks","shortcut":"thx","subject":"Thank you","html":"<p>a</p>","sortOrder":1},{"name":"no id","html":""}]}""");
        var list = ComposeTemplates.Parse(answer);
        Assert.Equal(["t1", "t2"], list.Select(t => t.Id));
        Assert.Equal("thx", list[0].Shortcut);
        Assert.Equal(";thx", ComposeTemplates.MenuHint(list[0]));
        Assert.Null(ComposeTemplates.MenuHint(list[1]));
        Assert.Null(list[1].Subject);
    }

    [Fact]
    public void TheTemplateSubjectOnlyFillsAnEmptySubject()
    {
        var t = new ComposeTemplate("t1", "Thanks", "thx", "Thank you", "<p>a</p>", 0);
        Assert.Equal("Thank you", ComposeTemplates.SubjectAfter("", t));
        Assert.Equal("Mine", ComposeTemplates.SubjectAfter("Mine", t));
        Assert.Equal("", ComposeTemplates.SubjectAfter("", t with { Subject = null }));
    }

    [Theory]
    [InlineData(new[] { "ai" }, true, "thr_1", true)]
    [InlineData(new[] { "ai" }, false, "thr_1", false)]
    [InlineData(new string[0], true, "thr_1", false)]
    [InlineData(new[] { "ai" }, true, null, false)]
    public void AiDraftNeedsTheCapabilityTheSettingAndAConversation(string[] caps, bool enabled, string? threadId, bool shown) =>
        Assert.Equal(shown, ComposeRules.AiDraftAvailable(caps, enabled, threadId));
}
