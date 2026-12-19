using System.Net;
using System.Text.Json;
using Postern.Core.Api;
using Postern.Core.Json;
using Postern.Core.Models;
using Postern.Core.Search;

namespace Postern.Core.Tests;

/// <summary>Filter chips, top results, "Search on server", saved searches and the attachment list.</summary>
public class SearchDepthTests
{
    private static readonly DateOnly Today = new(2026, 12, 19);

    // ───────────────────────────────────── query edits for the chips ──

    [Theory]
    [InlineData("invoice", "from", "anna", "invoice from:anna")]
    [InlineData("from:bob invoice", "from", "anna", "from:anna invoice")]
    [InlineData("from:bob invoice from:carl", "from", "anna", "from:anna invoice")]
    [InlineData("from:bob invoice", "from", null, "invoice")]
    [InlineData("-from:bob invoice", "from", "anna", "-from:bob invoice from:anna")]
    [InlineData("", "to", "Anna Smith", "to:\"Anna Smith\"")]
    [InlineData("in:\"Old projects\" plan", "in", "sent", "in:sent plan")]
    [InlineData("in:\"Old projects\" plan", "in", "", "plan")]
    public void Set_ReplacesOrRemovesTheOperatorsToken(string q, string op, string? value, string expected)
    {
        Assert.Equal(expected, QueryEdit.Set(q, op, value));
    }

    [Fact]
    public void Value_ReadsPositiveTokensWithoutQuotes()
    {
        Assert.Equal("Old projects", QueryEdit.Folder("plan in:\"Old projects\""));
        Assert.Null(QueryEdit.From("-from:spam invoice"));
        Assert.Equal("me@work.test", QueryEdit.Mailbox("MAILBOX:me@work.test"));
        Assert.Null(QueryEdit.To(null));
    }

    [Fact]
    public void AttachmentChip_OwnsTheAttachmentKindsButNotInvitesOrLinks()
    {
        Assert.Equal("pdf", QueryEdit.Attachment("has:invite has:pdf report"));
        Assert.Equal("has:invite has:spreadsheet report", QueryEdit.WithAttachment("has:invite has:pdf report", "spreadsheet"));
        Assert.Equal("has:link report", QueryEdit.WithAttachment("has:link has:attachment report", null));
        Assert.Equal("report has:attachment", QueryEdit.WithAttachment("report", "attachment"));
        Assert.Null(QueryEdit.Attachment("has:invite"));
    }

    [Fact]
    public void UnreadChip_TogglesIsUnreadAndLeavesOtherIsTokens()
    {
        Assert.True(QueryEdit.Unread("is:starred is:unread"));
        Assert.False(QueryEdit.Unread("is:read"));
        Assert.Equal("is:starred plan is:unread", QueryEdit.WithUnread("is:starred plan", true));
        Assert.Equal("is:starred plan", QueryEdit.WithUnread("is:starred is:unread plan", false));
        Assert.Equal("is:unread plan", QueryEdit.WithUnread("is:read plan", true));
    }

    [Fact]
    public void DateChip_PresetsWriteAfterAndCustomRangesWriteBoth()
    {
        Assert.Equal("plan after:2026-12-12", QueryEdit.WithDate("plan", DateRange.PastWeek, Today));
        Assert.Equal("plan after:2026-11-19", QueryEdit.WithDate("plan newer_than:3d", DateRange.PastMonth, Today));
        Assert.Equal("plan after:2025-12-19", QueryEdit.WithDate("plan after:2020-01-01 before:2021-01-01", DateRange.PastYear, Today));
        Assert.Equal("plan after:2026-01-01 before:2026-02-01", QueryEdit.WithDate("plan", DateRange.Custom, Today, new DateOnly(2026, 1, 1), new DateOnly(2026, 1, 31)));
        Assert.Equal("plan", QueryEdit.WithDate("plan after:2026-01-01 before:2026-02-01 older_than:1y", DateRange.Any, Today));

        Assert.Equal(DateRange.Any, QueryEdit.Date("plan", Today));
        Assert.Equal(DateRange.PastWeek, QueryEdit.Date("plan after:2026-12-12", Today));
        Assert.Equal(DateRange.PastMonth, QueryEdit.Date("after:2026-11-19", Today));
        Assert.Equal(DateRange.PastYear, QueryEdit.Date("after:2025-12-19", Today));
        Assert.Equal(DateRange.Custom, QueryEdit.Date("after:2026-12-12 before:2026-12-15", Today));
        Assert.Equal(DateRange.Custom, QueryEdit.Date("newer_than:2w", Today));
        Assert.Equal(new DateOnly(2026, 1, 31), QueryEdit.Until("before:2026-02-01"));
    }

    [Theory]
    [InlineData("in:sent invoice", "invoice", true)]
    [InlineData("tag:\"Big clients\" is:starred invoice", "invoice", true)]
    [InlineData("is:unread invoice", "is:unread invoice", false)]
    [InlineData("in:sent", "", false)]
    [InlineData("-in:spam invoice", "-in:spam invoice", false)]
    public void Unscoped_LiftsThePlaceForSearchAllMail(string q, string unscoped, bool hasScope)
    {
        Assert.Equal(unscoped, QueryEdit.Unscoped(q));
        Assert.Equal(hasScope, QueryEdit.HasScope(q));
    }

    // ─────────────────────────────────────────── operators ──

    [Fact]
    public void Operators_IncludeBodyAndTheAttachmentKinds()
    {
        var ops = SearchModel.Operators.Select(o => o.Op).ToList();
        foreach (var op in new[] { "body:", "has:pdf", "has:document", "has:spreadsheet", "has:presentation", "has:image" })
            Assert.Contains(op, ops);
        Assert.Contains(SearchModel.LocalSuggestions("plan bo"), s => s.Insert == "body:");
        Assert.All(SearchModel.Operators, o => Assert.False(o.Description.StartsWith("SearchOp_", StringComparison.Ordinal), o.Op));
    }

    // ─────────────────────────────────────── results around the list ──

    [Theory]
    [InlineData("invoice", true)]
    [InlineData("\"next week\" from:anna", true)]
    [InlineData("from:anna is:unread", false)]
    [InlineData("-spam OR", false)]
    [InlineData("", false)]
    [InlineData(null, false)]
    public void HasFreeText_OnlyForPositiveWords(string? q, bool expected)
    {
        Assert.Equal(expected, SearchResults.HasFreeText(q));
    }

    [Fact]
    public void TopAndServerResults_AreDeduplicated()
    {
        ThreadSummary T(string id) => new() { Id = id };
        Assert.Equal(["a", "b", "c"], SearchResults.Top([T("a"), T("a"), T("b"), T("c"), T("d")]).Select(t => t.Id));
        Assert.Equal(["x", "z"], SearchResults.NewFromServer([T("a"), T("x"), T("x"), T("b"), T("z")], ["a", "b"]).Select(t => t.Id));
    }

    [Fact]
    public void ServerNotes_SayWhichMailboxesCouldNotSearch()
    {
        var r = new ServerSearchResult
        {
            Mailboxes =
            [
                new() { MailboxId = "m1", Status = "searched", Matches = 3 },
                new() { MailboxId = "m2", Status = "unsupported" },
                new() { MailboxId = "m3", Status = "failed", Error = "timeout" },
                new() { MailboxId = "m4", Status = "failed" },
            ],
        };
        var notes = SearchResults.ServerNotes(r, id => id == "m2" ? "two@x.test" : null);
        Assert.Equal(3, notes.Count);
        Assert.Contains("two@x.test", notes[0]);
        Assert.Contains("timeout", notes[1]);
        Assert.Contains("m4", notes[2]);
    }

    // ─────────────────────────────────────────── saved searches ──

    [Fact]
    public void Splits_SidebarOnesAreSavedSearchesNotInboxTabs()
    {
        var json = """
            {"splits":[
              {"id":"people","name":"People","builtin":true,"enabled":true,"sortOrder":0},
              {"id":"spl_2","name":"Invoices","builtin":false,"query":"invoice","enabled":true,"sortOrder":5,"placement":"sidebar"},
              {"id":"spl_1","name":"Boss","builtin":false,"query":"from:boss","enabled":true,"sortOrder":1,"placement":"sidebar"},
              {"id":"spl_3","name":"Off","builtin":false,"query":"x","enabled":false,"sortOrder":2},
              {"id":"spl_4","name":"Tab","builtin":false,"query":"y","sortOrder":3,"placement":"inbox"}
            ]}
            """;
        var list = JsonSerializer.Deserialize(json, PosternJsonContext.Default.SplitList)!.Splits;
        Assert.Equal(["spl_1", "spl_2"], SearchResults.SavedSearches(list).Select(s => s.Id));
        Assert.Equal(["people", "spl_4"], SearchResults.InboxSplits(list).Select(s => s.Id));
        Assert.Equal("saved:spl_1", SearchResults.SavedView("spl_1"));
        Assert.Equal("spl_1", SearchResults.SavedId("saved:spl_1"));
        Assert.Null(SearchResults.SavedId("inbox"));
    }

    [Fact]
    public void SuggestedName_UsesTheSearchWords()
    {
        Assert.Equal("budget next week", SearchResults.SuggestedName("budget from:anna \"next week\" has:pdf"));
        Assert.Equal("from:anna", SearchResults.SuggestedName("from:anna"));
    }

    // ─────────────────────────────────────────── attachments ──

    [Fact]
    public void AttachmentPage_DecodesAndQueryOmitsAll()
    {
        var json = """
            {"attachments":[{"id":"att_1","filename":"Q4.pdf","contentType":"application/pdf","size":2048,"inline":false,
              "kind":"pdf","messageId":"msg_1","threadId":"thr_1","mailboxId":"mbx_1","from":{"name":"Anna","email":"anna@x.test"},
              "subject":"Numbers","date":"2026-12-01T09:00:00Z"}],"nextCursor":"c2"}
            """;
        var page = JsonSerializer.Deserialize(json, PosternJsonContext.Default.AttachmentPage)!;
        var a = Assert.Single(page.Attachments);
        Assert.Equal("pdf", a.Kind);
        Assert.Equal("thr_1", a.ThreadId);
        Assert.Equal("Anna", a.From.Display);
        Assert.Equal("Q4.pdf", a.AsAttachment().Filename);
        Assert.Equal("c2", page.NextCursor);

        Assert.Equal("", new AttachmentQuery { Kind = "all" }.ToQueryString());
        Assert.Equal("kind=pdf&from=anna&q=q4%20report&cursor=c2&limit=50",
            new AttachmentQuery { Kind = "pdf", From = " anna ", Q = "q4 report", Cursor = "c2", Limit = 50 }.ToQueryString());
        Assert.Equal("Fwd: Q4.pdf", SearchResults.ForwardSubject("Q4.pdf"));
        Assert.Equal(8, AttachmentKinds.Filters.Count);
        Assert.All(AttachmentKinds.Filters, k => Assert.False(SearchResults.KindLabel(k).StartsWith("AttachmentsView_", StringComparison.Ordinal)));
    }

    // ─────────────────────────────────────────── API calls ──

    [Fact]
    public async Task Client_CallsTheSearchEndpoints()
    {
        var seen = new List<(string Method, string Path, string? Body)>();
        var http = new HttpClient(new Stub(async req =>
        {
            var body = req.Content is null ? null : await req.Content.ReadAsStringAsync();
            seen.Add((req.Method.Method, req.RequestUri!.PathAndQuery, body));
            var path = req.RequestUri!.AbsolutePath;
            var json = path switch
            {
                "/api/v1/search/top" => """{"threads":[{"id":"thr_1","subject":"Plan"}]}""",
                "/api/v1/search/server" => """{"threads":[{"id":"thr_9"}],"mailboxes":[{"mailboxId":"mbx_1","status":"searched","matches":1}]}""",
                "/api/v1/splits" when req.Method == HttpMethod.Post => """{"id":"spl_9","name":"Plans","builtin":false,"query":"plan","enabled":true,"sortOrder":9,"placement":"sidebar"}""",
                "/api/v1/attachments" => """{"attachments":[],"nextCursor":null}""",
                _ => "{}",
            };
            return new HttpResponseMessage(HttpStatusCode.OK) { Content = new StringContent(json) };
        }));
        var api = new PosternApiClient(http, new Uri("http://127.0.0.1:1"), "tok");

        var top = await api.GetTopResultsAsync("plan", space: "spc_1");
        Assert.Equal("thr_1", Assert.Single(top).Id);
        var server = await api.SearchServerAsync(new ServerSearchRequest { Q = "plan", Mailbox = "mbx_1" });
        Assert.Equal("searched", Assert.Single(server.Mailboxes).Status);
        var saved = await api.CreateSavedSearchAsync("Plans", "plan");
        Assert.True(saved.IsSavedSearch);
        await api.UpdateSplitAsync("spl_9", new System.Text.Json.Nodes.JsonObject { ["placement"] = "inbox" });
        await api.DeleteSplitAsync("spl_9");
        var page = await api.GetAttachmentsAsync(new AttachmentQuery { Kind = "image" });
        Assert.Null(page.NextCursor);

        Assert.Equal(("GET", "/api/v1/search/top?q=plan&space=spc_1&limit=3"), (seen[0].Method, seen[0].Path));
        Assert.Equal("POST", seen[1].Method);
        Assert.Contains("\"q\":\"plan\"", seen[1].Body);
        Assert.Contains("\"mailbox\":\"mbx_1\"", seen[1].Body);
        Assert.DoesNotContain("space", seen[1].Body);
        Assert.Contains("\"placement\":\"sidebar\"", seen[2].Body);
        Assert.Equal(("PATCH", "/api/v1/splits/spl_9"), (seen[3].Method, seen[3].Path));
        Assert.Equal(("DELETE", "/api/v1/splits/spl_9"), (seen[4].Method, seen[4].Path));
        Assert.Equal("/api/v1/attachments?kind=image", seen[5].Path);
    }

    private sealed class Stub(Func<HttpRequestMessage, Task<HttpResponseMessage>> f) : HttpMessageHandler
    {
        protected override Task<HttpResponseMessage> SendAsync(HttpRequestMessage request, CancellationToken cancellationToken) => f(request);
    }
}
