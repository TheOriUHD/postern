using System.Net;
using System.Text.Json;
using Postern.Core.Api;
using Postern.Core.Json;
using Postern.Core.Models;

namespace Postern.Core.Tests;

public class ModelDecodingTests
{
    private static readonly PosternJsonContext Ctx = PosternJsonContext.Default;

    private static JsonElement Json(string name) => JsonDocument.Parse(Fixture.Text(name)).RootElement;

    [Fact]
    public void EngineInfo_DecodesEngineMode()
    {
        var info = Fixture.Decode("engine_info.json", Ctx.HubInfo);
        Assert.Equal("engine", info.Mode);
        Assert.Equal(1, info.ApiVersion);
        Assert.Equal("Dev Hub", info.Name);
        Assert.Equal("http://127.0.0.1:28080", info.HubUrl);
        Assert.True(info.HubOnline);
        Assert.Equal(0, info.PendingChanges);
        Assert.Contains("search", info.Capabilities);
        Assert.True(info.Auth.Password);
        Assert.Null(info.Auth.Oidc);
        Fixture.AssertModelCovers(Json("engine_info.json"), typeof(HubInfo));
    }

    [Fact]
    public void HubInfo_FromTheHubItself()
    {
        var info = Fixture.Decode("hub_info.json", Ctx.HubInfo);
        Assert.Null(info.Mode); // a Hub without the field is a Hub
        Assert.False(info.SetupRequired);
        Assert.Equal("invite", info.Auth.Registration);
        Fixture.AssertModelCovers(Json("hub_info.json"), typeof(HubInfo));
    }

    [Fact]
    public void AuthResult_HasTokenUserAndDevice()
    {
        var a = Fixture.Decode("auth_result.json", Ctx.AuthResult);
        Assert.Equal("test-token-not-real", a.Token);
        Assert.Equal("pat@example.test", a.User.Email);
        Assert.Equal("admin", a.User.Role);
        Assert.StartsWith("dev_", a.Device.Id);
        Assert.True(a.Device.Current);
        Assert.Null(a.EdgeHeaders);
        Fixture.AssertModelCovers(Json("auth_result.json"), typeof(AuthResult));
    }

    [Fact]
    public void Mailboxes_KeepTheirColours()
    {
        var list = Fixture.Decode("mailboxes.json", Ctx.MailboxList).Mailboxes;
        Assert.Equal(2, list.Count);
        var work = Assert.Single(list, m => m.Email == "you@work.test");
        Assert.Equal("#2f5fe8", work.Color);
        Assert.Equal("imap", work.Provider);
        Assert.Equal("IMAP", work.ProviderLabel);
        Assert.Equal("live", work.Status);
        Assert.True(work.Backfill.Done);
        Assert.Equal(1.0, work.Backfill.Progress);
        Assert.Equal(21143, work.Imap!.Port);
        Assert.Equal("none", work.Imap.Security);
        Assert.NotNull(work.LastSyncAt);
        Assert.Equal("#e8632f", list.Single(m => m.Email == "you@personal.test").Color);
        foreach (var m in Json("mailboxes.json").GetProperty("mailboxes").EnumerateArray()) Fixture.AssertModelCovers(m, typeof(Mailbox));
    }

    [Fact]
    public void Folders_HaveRolesAndCounts()
    {
        var folders = Fixture.Decode("folders.json", Ctx.FolderList).Folders;
        Assert.NotEmpty(folders);
        var roles = folders.Select(f => f.Role).ToHashSet();
        foreach (var r in new[] { FolderRoles.Inbox, FolderRoles.Sent, FolderRoles.Archive, FolderRoles.Trash, FolderRoles.Drafts }) Assert.Contains(r, roles);
        var inbox = folders.First(f => f.Role == FolderRoles.Inbox);
        Assert.StartsWith("fld_", inbox.Id);
        Assert.StartsWith("mbx_", inbox.MailboxId);
        Assert.True(inbox.Selectable);
        Assert.True(inbox.TotalCount > 0);
        foreach (var f in Json("folders.json").GetProperty("folders").EnumerateArray()) Fixture.AssertModelCovers(f, typeof(Folder));
    }

    [Fact]
    public void SpacesAndTags()
    {
        var space = Assert.Single(Fixture.Decode("spaces.json", Ctx.SpaceList).Spaces);
        Assert.Equal("Work", space.Name);
        Assert.Equal("#2f5fe8", space.Color);
        Assert.Empty(space.MailboxIds);
        Assert.Null(space.Icon);
        Assert.Empty(Fixture.Decode("tags.json", Ctx.TagList).Tags);
        Fixture.AssertModelCovers(Json("spaces.json").GetProperty("spaces")[0], typeof(Space));
    }

    [Fact]
    public void Counts_ViewsSplitsAndMailboxes()
    {
        var c = Fixture.Decode("counts.json", Ctx.Counts);
        Assert.Equal(177, c.Views["inbox"].Total);
        Assert.Equal(11, c.Views["inbox"].Unread);
        Assert.False(c.Views.ContainsKey("drafts")); // Partial<Record<…>>: absent views stay absent
        Assert.Equal(92, c.Splits["newsletters"].Total);
        Assert.Equal(6, c.Mailboxes["mbx_01m93facpbwzekxnc8vy71mkh0"].InboxUnread);
        Assert.Empty(c.Tags);
    }

    [Fact]
    public void ThreadPage_DecodesSummariesAndCursor()
    {
        var page = Fixture.Decode("threads_inbox.json", Ctx.ThreadPage);
        Assert.Equal(5, page.Threads.Count);
        Assert.False(string.IsNullOrEmpty(page.NextCursor));
        var t = page.Threads[0];
        Assert.StartsWith("thr_", t.Id);
        Assert.Equal("Aggregation theory, revisited", t.Subject);
        Assert.NotEmpty(t.MailboxIds);
        Assert.NotEmpty(t.FolderIds);
        Assert.False(string.IsNullOrEmpty(t.LastFrom.Email));
        Assert.True(t.InInbox);
        Assert.Contains(t.Category, new[] { "people", "notifications", "newsletters" });
        Assert.True(t.LastMessageAt > DateTimeOffset.UnixEpoch);
        foreach (var x in Json("threads_inbox.json").GetProperty("threads").EnumerateArray()) Fixture.AssertModelCovers(x, typeof(ThreadSummary));
        // Newest first, as the server orders them.
        var keys = page.Threads.Select(x => x.SortKey ?? x.LastMessageAt).ToList();
        Assert.Equal(keys.OrderByDescending(k => k), keys);
    }

    [Fact]
    public void ThreadDetail_MessagesOldestFirstWithNewestBody()
    {
        var d = Fixture.Decode("thread_detail.json", Ctx.ThreadDetail);
        Assert.NotEmpty(d.Messages);
        Assert.Equal(d.Thread.Id, d.Messages[0].ThreadId);
        Assert.Equal(d.Messages.OrderBy(m => m.Date).Select(m => m.Id), d.Messages.Select(m => m.Id));
        var newest = d.Messages[^1];
        Assert.NotNull(d.NewestBody);
        Assert.Equal(newest.Id, d.NewestBody!.MessageId);
        Assert.False(string.IsNullOrEmpty(newest.MessageIdHeader));
        Assert.Equal("available", newest.BodyState);
        Fixture.AssertModelCovers(Json("thread_detail.json"), typeof(ThreadDetail));
    }

    [Fact]
    public void ThreadDetail_WithAttachment()
    {
        var d = Fixture.Decode("thread_detail_attachment.json", Ctx.ThreadDetail);
        var att = d.Messages.SelectMany(m => m.Attachments).First();
        Assert.StartsWith("att_", att.Id);
        Assert.Equal("invite.ics", att.Filename);
        Assert.Equal("application/ics", att.ContentType);
        Assert.Equal(594, att.Size);
        Assert.False(att.Inline);
        Assert.Null(att.SizeEstimated);
        Fixture.AssertModelCovers(Json("thread_detail_attachment.json"), typeof(ThreadDetail));
    }

    [Fact]
    public void MessageBody_SanitisedHtml()
    {
        var b = Fixture.Decode("message_body.json", Ctx.MessageBody);
        Assert.StartsWith("msg_", b.MessageId);
        Assert.Contains("<table", b.Html);
        Assert.DoesNotContain("<script", b.Html, StringComparison.OrdinalIgnoreCase);
        Assert.Contains(b.RemoteContent, new[] { "none", "blocked", "loaded" });
        Fixture.AssertModelCovers(Json("message_body.json"), typeof(MessageBody));
    }

    [Fact]
    public void Bootstrap_PartsTheAppUses()
    {
        var b = Fixture.Decode("bootstrap.json", Ctx.Bootstrap);
        Assert.True(b.Cursor > 0);
        Assert.Equal("engine", b.Hub.Mode);
        Assert.Equal("pat@example.test", b.User.Email);
        Assert.Equal(2, b.Mailboxes.Count);
        Assert.NotEmpty(b.Folders);
        Assert.Single(b.Spaces);
        var root = Json("bootstrap.json");
        // The keys the app skips on purpose are still there (rules, drafts, settings …): only a subset is modelled.
        Assert.True(root.TryGetProperty("settings", out _));
        foreach (var m in root.GetProperty("mailboxes").EnumerateArray()) Fixture.AssertModelCovers(m, typeof(Mailbox));
        foreach (var f in root.GetProperty("folders").EnumerateArray()) Fixture.AssertModelCovers(f, typeof(Folder));
        Fixture.AssertModelCovers(root.GetProperty("hub"), typeof(HubInfo));
        Fixture.AssertModelCovers(root.GetProperty("user"), typeof(User));
        Fixture.AssertModelCovers(root.GetProperty("device"), typeof(Device));
    }

    [Fact]
    public void Changes_InitialAndLive()
    {
        var first = Fixture.Decode("changes_initial.json", Ctx.ChangesPage);
        Assert.True(first.HasMore);
        Assert.NotEmpty(first.Changes); // coalesced: one per entity+id
        Assert.All(first.Changes, c => Assert.Contains(c.Op, new[] { "upsert", "delete" }));
        Assert.Equal(first.Changes.OrderBy(c => c.Seq).Select(c => c.Seq), first.Changes.Select(c => c.Seq));
        var live = Fixture.Decode("changes_live.json", Ctx.ChangesPage);
        Assert.False(live.HasMore);
        var msg = live.Changes.Single(c => c.Entity == "message");
        var m = msg.Data!.Value.Deserialize(Ctx.Message)!;
        Assert.Equal("Fixture ping", m.Subject);
        Assert.Equal("jordan@example.test", m.From.Email);
        Fixture.AssertModelCovers(msg.Data.Value, typeof(Message));
        var thread = live.Changes.Single(c => c.Entity == "thread");
        Fixture.AssertModelCovers(thread.Data!.Value, typeof(ThreadSummary));
    }

    [Fact]
    public void Errors_MapToCodes()
    {
        var nf = PosternApiClient.ErrorFromBody(HttpStatusCode.NotFound, Fixture.Text("error_not_found.json"));
        Assert.Equal("not_found", nf.Code);
        Assert.Equal("Thread not found", nf.Message);
        var ua = PosternApiClient.ErrorFromBody(HttpStatusCode.Unauthorized, Fixture.Text("error_unauthorized.json"));
        Assert.True(ua.IsUnauthorized);
        var html = PosternApiClient.ErrorFromBody(HttpStatusCode.BadGateway, "<html>bad gateway</html>");
        Assert.Equal("http_502", html.Code);
    }

    [Fact]
    public void WebSocketMessages_ParseInOrder()
    {
        var msgs = File.ReadAllLines(Fixture.Path("ws_messages.jsonl")).Where(l => l.Length > 0).Select(ServerWsMessage.Parse).ToList();
        var hello = Assert.IsType<WsHello>(msgs[0]);
        Assert.Equal(347, hello.Cursor);
        Assert.StartsWith("dev_", hello.DeviceId);
        var status = Assert.IsType<WsEngineStatus>(msgs[1]);
        Assert.True(status.HubOnline);
        Assert.NotNull(status.LastSyncAt);
        Assert.Equal(348, Assert.IsType<WsChanges>(msgs[2]).Cursor);
        var n = Assert.IsType<WsNotification>(msgs[3]).Notification;
        Assert.Equal("mail", n.Kind);
        Assert.Equal("Fixture ping", n.Body);
        Assert.Equal("jordan@example.test", n.From!.Email);
        Assert.False(string.IsNullOrEmpty(n.MessageIdHeader));
        Assert.IsType<WsChanges>(msgs[4]);
        Assert.IsType<WsPong>(msgs[^1]);
    }

    [Fact]
    public void WebSocketMessages_UnknownAndGarbage()
    {
        Assert.Equal("future.thing", Assert.IsType<WsUnknown>(ServerWsMessage.Parse("""{"type":"future.thing","x":1}""")).Type);
        Assert.IsType<WsSessionRevoked>(ServerWsMessage.Parse("""{"type":"session.revoked"}"""));
        Assert.Equal("unauthorized", Assert.IsType<WsError>(ServerWsMessage.Parse("""{"type":"error","code":"unauthorized","message":"Sign in required"}""")).Code);
        Assert.Null(ServerWsMessage.Parse("not json"));
        Assert.Null(ServerWsMessage.Parse("[1,2]"));
        Assert.Null(ServerWsMessage.Parse("""{"no":"type"}"""));
    }
}
