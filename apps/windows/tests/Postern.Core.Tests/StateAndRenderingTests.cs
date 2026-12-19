using System.Text.Json;
using Postern.Core.Json;
using Postern.Core.Models;
using Postern.Core.Rendering;
using Postern.Core.State;

namespace Postern.Core.Tests;

public class MailStateTests
{
    private static MailState Booted()
    {
        var s = new MailState();
        s.ApplyBootstrap(Fixture.Decode("bootstrap.json", PosternJsonContext.Default.Bootstrap));
        return s;
    }

    [Fact]
    public void Bootstrap_NavigationData()
    {
        var s = Booted();
        Assert.Equal(["you@work.test", "you@personal.test"], s.Mailboxes.Select(m => m.Email));
        Assert.Equal("Work", Assert.Single(s.Spaces).Name);
        var work = s.Mailboxes[0];
        var folders = s.FoldersOf(work.Id);
        Assert.Equal(FolderRoles.Inbox, folders[0].Role);
        Assert.All(folders, f => Assert.Equal(work.Id, f.MailboxId));
        Assert.Equal(folders.Select(f => MailState.RoleOrder(f.Role)).Order(), folders.Select(f => MailState.RoleOrder(f.Role)));
        Assert.Equal("#2f5fe8", s.ColorFor([work.Id]));
        Assert.Null(s.ColorFor(["mbx_unknown"]));
        Assert.NotNull(s.DeviceId);
    }

    [Fact]
    public void LiveChanges_NewMailTouchesThreadsCountsAndTheInboxFolder()
    {
        var s = Booted();
        var page = Fixture.Decode("changes_live.json", PosternJsonContext.Default.ChangesPage);
        var sum = s.Apply(page);
        Assert.True(sum.Threads);
        Assert.True(sum.Counts);
        Assert.True(sum.Navigation); // the inbox folder's unread count changed
        Assert.Contains(page.Changes.Single(c => c.Entity == "thread").Id, sum.ThreadIds);
        Assert.Equal(354, s.Cursor);
        var folderChange = page.Changes.Single(c => c.Entity == "folder");
        var updated = folderChange.Data!.Value.Deserialize(PosternJsonContext.Default.Folder)!;
        Assert.Equal(updated.UnreadCount, s.Folder(folderChange.Id)!.UnreadCount);
    }

    [Fact]
    public void Deletes_RemoveMailboxesAndSignOutOnOwnDevice()
    {
        var s = Booted();
        var id = s.Mailboxes[1].Id;
        var sum = s.Apply(new ChangesPage
        {
            Cursor = 999,
            Changes = [new Change { Seq = 999, Entity = "mailbox", Op = "delete", Id = id }, new Change { Seq = 1000, Entity = "device", Op = "delete", Id = s.DeviceId! }],
        });
        Assert.True(sum.Navigation);
        Assert.True(sum.SignedOut);
        Assert.Single(s.Mailboxes);
        Assert.Null(s.Mailbox(id));
    }

    [Fact]
    public void SettingsChange_AsksForTheSettingsAgain()
    {
        var s = Booted();
        var sum = s.Apply(new ChangesPage { Cursor = 999, Changes = [new Change { Seq = 999, Entity = "settings", Op = "upsert", Id = "account" }] });
        Assert.True(sum.Settings);
        Assert.False(sum.Threads);
        Assert.False(s.Apply(new ChangesPage { Cursor = 1000 }).Settings);
    }

    [Fact]
    public void Cursor_NeverMovesBack()
    {
        var s = Booted();
        var before = s.Cursor;
        s.Apply(new ChangesPage { Cursor = 1 });
        Assert.Equal(before, s.Cursor);
    }
}

public class MailDocumentTests
{
    private static readonly Uri Engine = new("http://127.0.0.1:63009");

    [Fact]
    public void Csp_NoScriptsImagesOnlyFromTheEngine()
    {
        var csp = MailDocument.ContentSecurityPolicy(Engine);
        Assert.Contains("default-src 'none'", csp);
        Assert.Contains("script-src 'none'", csp);
        Assert.Contains("img-src data: http://127.0.0.1:63009", csp);
        Assert.Contains("form-action 'none'", csp);
        Assert.Contains("frame-src 'none'", csp);
        Assert.DoesNotContain("https:", csp);
    }

    [Fact]
    public void Build_WrapsTheSanitisedHtml()
    {
        var body = Fixture.Decode("message_body.json", PosternJsonContext.Default.MessageBody);
        var doc = MailDocument.Build(body, Engine)!;
        Assert.StartsWith("<!doctype html>", doc);
        Assert.Contains("http-equiv=\"Content-Security-Policy\"", doc);
        Assert.Contains("<meta name=\"referrer\" content=\"no-referrer\">", doc);
        Assert.Contains("Aggregation theory, revisited", doc);
    }

    [Fact]
    public void Build_PlainTextIsEscapedAndLinked()
    {
        var doc = MailDocument.Build(new MessageBody { Text = "Hi <script>alert(1)</script> see https://example.com/a?b=1." }, Engine)!;
        Assert.DoesNotContain("<script>", doc);
        Assert.Contains("&lt;script&gt;", doc);
        Assert.Contains("<a href=\"https://example.com/a?b=1\">", doc);
    }

    [Fact]
    public void Build_HtmlFoldsQuotedHistoryWithoutScript()
    {
        var doc = MailDocument.Build(new MessageBody { Html = "<div>Thanks!</div><div class=\"gmail_quote\">On Mon, Ann wrote:<blockquote>old</blockquote></div>" }, Engine)!;
        // A checkbox toggle and CSS; scripts stay off.
        Assert.Contains("<input type=\"checkbox\" id=\"mc-q\"", doc);
        Assert.Contains("#mc-q:not(:checked)~#mc-root :is(.gmail_quote,blockquote[type=cite],.moz-cite-prefix,#divRplyFwdMsg,#appendonsend):not(:first-child){display:none!important;}", doc);
        Assert.Contains("<label for=\"mc-q\" class=\"mc-qt\"", doc);
        Assert.Contains("script-src 'none'", doc);
        // Plain text that is only a quote has no fold.
        Assert.DoesNotContain("mc-q", MailDocument.Build(new MessageBody { Text = "> quoted" }, Engine)!);
    }

    [Fact]
    public void Build_TooLargeReturnsNull() =>
        Assert.Null(MailDocument.Build(new MessageBody { Html = new string('x', MailDocument.MaxDocumentChars) }, Engine));

    [Fact]
    public void AbsolutizeApiUrls_RelativeAndStalePorts()
    {
        var html = """<img src="/api/v1/proxy/image?u=1&sig=2"><div style="background:url('/api/v1/attachments/att_1?sig=3')"></div><img src="http://127.0.0.1:41000/api/v1/attachments/att_2?sig=4"><img src="https://cdn.example.com/x.png">""";
        var s = MailDocument.AbsolutizeApiUrls(html, Engine);
        Assert.Contains("""src="http://127.0.0.1:63009/api/v1/proxy/image?u=1&sig=2""", s);
        Assert.Contains("url('http://127.0.0.1:63009/api/v1/attachments/att_1?sig=3')", s);
        Assert.Contains("http://127.0.0.1:63009/api/v1/attachments/att_2", s);
        Assert.Contains("https://cdn.example.com/x.png", s); // not ours to rewrite; the CSP and request filter block it
    }

    [Theory]
    [InlineData("data:image/png;base64,AAAA", true)]
    [InlineData("http://127.0.0.1:63009/api/v1/proxy/image?url=x&sig=y", true)]
    [InlineData("http://127.0.0.1:63009/api/v1/attachments/att_1?exp=1&sig=2", true)]
    [InlineData("http://127.0.0.1:63009/api/v1/auth/logout", false)]
    [InlineData("http://127.0.0.1:63009/api/v1/attachments/../auth/logout", false)]
    [InlineData("http://127.0.0.1:63009/api/v1/attachments/%2e%2e/auth/logout", false)]
    [InlineData("http://127.0.0.1:63010/api/v1/proxy/image", false)]
    [InlineData("https://tracker.example.com/pixel.gif", false)]
    [InlineData("data:text/html,<script>", false)]
    [InlineData("file:///C:/Windows/win.ini", false)]
    public void IsAllowedResource(string uri, bool allowed) => Assert.Equal(allowed, MailDocument.IsAllowedResource(uri, Engine));

    [Theory]
    [InlineData("https://example.com", true)]
    [InlineData("mailto:a@example.com", true)]
    [InlineData("javascript:alert(1)", false)]
    [InlineData("file:///C:/x", false)]
    [InlineData("ms-settings:", false)]
    public void ExternalLinks(string uri, bool ok) => Assert.Equal(ok, MailDocument.IsExternalLink(uri));
}
