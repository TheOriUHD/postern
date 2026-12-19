using System.Text.Json;
using Postern.Core.Commands;
using Postern.Core.Compose;
using Postern.Core.Desktop;
using Postern.Core.Display;
using Postern.Core.Json;
using Postern.Core.Models;
using Postern.Core.Rendering;

namespace Postern.Core.Tests;

/// <summary>Batches 2E (safety and trust) and 2K (notifications): the shared rules behind the new UI.</summary>
public class SafetyAndNotifyTests
{
    // ───────────────────────────── link tracking ──

    [Theory]
    [InlineData("https://example.com/a?utm_source=x&id=7&utm_medium=mail#top", "https://example.com/a?id=7#top")]
    [InlineData("https://example.com/?fbclid=abc", "https://example.com/")]
    [InlineData("https://example.com/?UTM_Campaign=a&B=2&GCLID=1", "https://example.com/?B=2")]
    [InlineData("http://shop.example/p?mc_eid=1&mc_cid=2&color=red&size=m", "http://shop.example/p?color=red&size=m")]
    [InlineData("https://example.com/p?_hsenc=x&__hstc=y&_hsmi=z&q=1&trk_sid=9", "https://example.com/p?q=1")]
    [InlineData("https://example.com/p?id=1", "https://example.com/p?id=1")]
    [InlineData("https://example.com/p?utm=1&utmost=2", "https://example.com/p?utm=1&utmost=2")]
    [InlineData("https://example.com/p#x?utm_source=1", "https://example.com/p#x?utm_source=1")]
    [InlineData("mailto:ada@example.com?utm_source=x", "mailto:ada@example.com?utm_source=x")]
    [InlineData("ftp://example.com/?utm_source=x", "ftp://example.com/?utm_source=x")]
    [InlineData("https://example.com/p?b=2&a=1&utm_x=", "https://example.com/p?b=2&a=1")]
    [InlineData("https://example.com/p?utm%5Fsource=1&k=v", "https://example.com/p?k=v")]
    public void LinkTracking_StripsOnlyTrackingParameters(string input, string expected) =>
        Assert.Equal(expected, LinkTracking.Strip(input));

    [Fact]
    public void LinkTracking_CountsCleanedLinks() =>
        Assert.Equal(2, LinkTracking.CountCleaned(["https://a.example/?utm_source=1", "https://b.example/?id=1", "https://c.example/?fbclid=1"]));

    // ───────────────────────────── trackers line ──

    [Fact]
    public void TrackerLine_NamesCompaniesWithProperPlurals()
    {
        Assert.Null(TrackerText.Line(0, null, null));
        Assert.Equal("Blocked 1 tracker: Mailchimp", TrackerText.Line(1, ["Mailchimp"], null));
        Assert.Equal("Blocked 3 trackers: Mailchimp, HubSpot", TrackerText.Line(3, ["Mailchimp", "HubSpot", "Mailchimp"], 0));
        Assert.Equal("Blocked 2 trackers", TrackerText.Line(2, [], null));
        Assert.Equal("Blocked 1 tracker · 2 links cleaned", TrackerText.Line(1, null, 2));
        Assert.Equal("1 link cleaned", TrackerText.Line(0, null, 1));
    }

    [Fact]
    public void TrackerLine_German()
    {
        var saved = Localization.Loc.Resolver;
        try
        {
            Localization.Loc.Resolver = k => Strings.German.GetValueOrDefault(k);
            Assert.Equal("3 Tracker blockiert: Mailchimp, HubSpot · 2 Links bereinigt", TrackerText.Line(3, ["Mailchimp", "HubSpot"], 2));
            Assert.Equal("1 Tracker blockiert", TrackerText.Line(1, null, null));
        }
        finally { Localization.Loc.Resolver = saved; }
    }

    // ───────────────────────────── recipient checks ──

    private static Address A(string email) => new() { Email = email };
    private static List<Address> Many(int n, string domain) => [.. Enumerable.Range(1, n).Select(i => A($"p{i}@{domain}"))];

    [Fact]
    public void RegistrableDomain_KeepsPublicMailServices()
    {
        Assert.Equal("example.co.uk", SenderDomain.Registrable("ada@mail.example.co.uk"));
        Assert.Equal("gmail.com", SenderDomain.Registrable("bob@gmail.com"));
        Assert.Null(SenderDomain.Site("bob@gmail.com"));
        Assert.Equal("example.com", RecipientChecks.OrgDomain("me@team.example.com"));
        Assert.Null(RecipientChecks.OrgDomain("me@gmx.de"));
    }

    [Fact]
    public void External_IsAnotherOrganisation_UnlessSendingFromFreemail()
    {
        var r = RecipientChecks.Check("me@example.com", [A("ann@example.com"), A("bob@sales.example.com"), A("cy@other.org")], [A("dee@gmail.com")], [], true, false, ["me@example.com"]);
        Assert.Equal("example.com", r.OrgDomain);
        Assert.Equal(2, r.External.Count);
        Assert.True(r.IsExternal("CY@other.org"));
        Assert.False(r.IsExternal("bob@sales.example.com"));
        Assert.Equal(["2 recipients are outside example.com"], r.Notes());

        var off = RecipientChecks.Check("me@example.com", [A("cy@other.org")], [], [], false, false, []);
        Assert.Empty(off.External);
        var free = RecipientChecks.Check("me@gmail.com", [A("cy@other.org")], [], [], true, false, []);
        Assert.Empty(free.External);
        Assert.Equal(["1 recipient is outside example.com"], RecipientChecks.Check("me@example.com", [A("x@y.de")], [], [], true, false, []).Notes());
    }

    [Fact]
    public void ReplyAll_ToManyPeople()
    {
        var r = RecipientChecks.Check("me@example.com", Many(6, "example.com"), Many(4, "example.com"), [], true, true, ["me@example.com"],
            ([A("me@example.com")], []));
        Assert.True(r.ManyReplyAll);
        Assert.Contains("You're replying to 10 people", r.Notes());
        Assert.False(RecipientChecks.Check("me@example.com", Many(9, "example.com"), [], [], true, true, []).ManyReplyAll);
        Assert.False(RecipientChecks.Check("me@example.com", Many(12, "example.com"), [], [], true, false, []).ManyReplyAll);
    }

    [Fact]
    public void ReplyAll_AfterBcc()
    {
        var bcc = RecipientChecks.Check("me@example.com", [A("a@b.de")], [], [], true, true, ["me@example.com", "Alias@Example.com"], ([A("a@b.de")], [A("c@d.de")]));
        Assert.True(bcc.WasBcc);
        Assert.StartsWith("You were Bcc'd", bcc.Notes()[0]);
        var cc = RecipientChecks.Check("me@example.com", [A("a@b.de")], [], [], true, true, ["me@example.com", "alias@example.com"], ([A("a@b.de")], [A("ALIAS@example.com")]));
        Assert.False(cc.WasBcc);
        Assert.False(RecipientChecks.Check("me@example.com", [A("a@b.de")], [], [], true, false, ["me@example.com"], ([A("a@b.de")], [])).WasBcc);
    }

    [Fact]
    public void BccHint_ForBigOpenListsOutsideTheOrganisation()
    {
        Assert.True(RecipientChecks.Check("me@example.com", Many(16, "other.org"), [], [], true, false, []).SuggestBcc);
        Assert.False(RecipientChecks.Check("me@example.com", Many(15, "other.org"), [], [], true, false, []).SuggestBcc);
        Assert.False(RecipientChecks.Check("me@example.com", Many(30, "example.com"), [], [], true, false, []).SuggestBcc);
        Assert.False(RecipientChecks.Check("me@example.com", [], [], Many(30, "other.org"), true, false, []).SuggestBcc);
        Assert.True(RecipientChecks.Check("me@gmail.com", Many(10, "a.org"), Many(6, "b.org"), [], true, false, []).SuggestBcc);
    }

    [Fact]
    public void ConfirmText_ListsCounts()
    {
        var r = RecipientChecks.Check("me@example.com", [A("a@example.com"), A("b@other.org")], [A("c@example.com")], [A("d@x.org")], true, false, []);
        Assert.Equal("To: 2 · Cc: 1 · Bcc: 1\n2 recipients are outside example.com", r.ConfirmText());
    }

    // ───────────────────────────── commands ──

    [Fact]
    public void NewCommands_WireForm()
    {
        var n = MailCommand.NotifyReplies(["thr_1"], true).ToJson();
        Assert.Equal("thread.notifyReplies", (string?)n["type"]);
        Assert.True((bool)n["notifyReplies"]!);
        var p = MailCommand.ReportPhishing(["thr_1", "thr_2"]).ToJson();
        Assert.Equal("thread.reportPhishing", (string?)p["type"]);
        Assert.Equal(2, p["threadIds"]!.AsArray().Count);
    }

    private sealed class Ctx(ThreadSummary t, List<Folder> folders) : ICommandContext
    {
        public ThreadSummary? Thread(string id) => id == t.Id ? t : null;
        public Message? Message(string id) => null;
        public Folder? Folder(string id) => folders.FirstOrDefault(f => f.Id == id);
        public IEnumerable<Folder> Folders => folders;
    }

    [Fact]
    public void ReportPhishing_MovesToSpam_UndoBringsItBack()
    {
        List<Folder> folders = [new() { Id = "in", MailboxId = "mb", Role = FolderRoles.Inbox }, new() { Id = "sp", MailboxId = "mb", Role = FolderRoles.Spam }];
        var t = new ThreadSummary { Id = "t1", MailboxIds = ["mb"], FolderIds = ["in"], InInbox = true };
        var c = new Ctx(t, folders);
        var cmd = MailCommand.ReportPhishing(["t1"]);
        var after = CommandLogic.Apply(cmd, t, c)!;
        Assert.False(after.InInbox);
        Assert.Equal(["sp"], after.FolderIds);
        var undo = Assert.Single(CommandLogic.Inverse(cmd, c)!);
        Assert.Equal("thread.moveToInbox", undo.Type);
    }

    [Fact]
    public void NotifyReplies_AppliesAndUndoes()
    {
        var t = new ThreadSummary { Id = "t1" };
        var c = new Ctx(t, []);
        var cmd = MailCommand.NotifyReplies(["t1"], true);
        Assert.True(CommandLogic.Apply(cmd, t, c)!.NotifyReplies);
        var undo = Assert.Single(CommandLogic.Inverse(cmd, c)!);
        Assert.Equal(false, undo.Value);
        Assert.Empty(CommandLogic.Inverse(cmd, new Ctx(t with { NotifyReplies = true }, []))!);
    }

    // ───────────────────────────── models ──

    [Fact]
    public void NewFields_Decode_AndAreOptional()
    {
        var o = PosternJsonContext.Default.Options;
        var m = JsonSerializer.Deserialize("""{"id":"m1","brand":{"logo":"/api/v1/proxy/bimi?u=x&s=y","verified":true},"warnings":[{"kind":"impersonation","message":"x"},{"kind":"something_new","message":"y"},{"kind":"first_time_sender","message":"z"}]}""", PosternJsonContext.Default.Message)!;
        Assert.True(m.Brand!.Verified);
        Assert.StartsWith("/api/v1/proxy/bimi", m.Brand.Logo);
        Assert.Equal(2, m.DangerWarnings.Count());
        Assert.Null(JsonSerializer.Deserialize("""{"id":"m1"}""", PosternJsonContext.Default.Message)!.Brand);
        var b = JsonSerializer.Deserialize("""{"messageId":"m1","trackersBlocked":2,"trackers":["Mailchimp"],"linksCleaned":3}""", PosternJsonContext.Default.MessageBody)!;
        Assert.Equal(["Mailchimp"], b.Trackers);
        Assert.Equal(3, b.LinksCleaned);
        var mb = JsonSerializer.Deserialize("""{"id":"mb","notify":"people","sound":"chime"}""", PosternJsonContext.Default.Mailbox)!;
        Assert.Equal("chime", mb.Sound);
        Assert.True(JsonSerializer.Deserialize("""{"id":"f","notify":true}""", PosternJsonContext.Default.Folder)!.Notify);
        Assert.True(JsonSerializer.Deserialize("""{"id":"t","notifyReplies":true}""", PosternJsonContext.Default.ThreadSummary)!.NotifyReplies);
        _ = o;
    }

    // ───────────────────────────── notifications ──

    [Fact]
    public void Toasts_TagIsTheMessage_GroupIsTheConversation()
    {
        var a = new MailNotification { Id = "n1", Kind = "mail", ThreadId = "thr_1", MessageId = "msg_1", MessageIdHeader = "<a@b>" };
        var b = a with { Id = "n2", MessageId = "msg_2", MessageIdHeader = "<c@d>" };
        Assert.NotEqual(NotificationRules.Tag(a), NotificationRules.Tag(b));
        Assert.Equal(NotificationRules.Group(a), NotificationRules.Group(b));
        Assert.Equal("thr_1", NotificationRules.Group(a));
        Assert.Equal("<a@b>", NotificationRules.Tag(a with { MessageId = null }));
        Assert.True(NotificationRules.Tag(a with { MessageId = new string('x', 100) }).Length <= 64);
    }

    [Fact]
    public void Toasts_SummaryReplacesTheOlderSummary()
    {
        var s = new MailNotification { Id = "n9", Kind = "mail", Count = 12, Title = "12 more new messages" };
        Assert.True(NotificationRules.IsSummary(s));
        Assert.Equal("summary", NotificationRules.Tag(s));
        Assert.Equal("summary", NotificationRules.Group(s));
        Assert.False(NotificationRules.IsSummary(s with { ThreadId = "t" }));
    }

    [Fact]
    public void Toasts_SoundFollowsMailboxAndDevice()
    {
        Assert.Equal("chime.wav", NotificationRules.SoundFile("chime", true));
        Assert.Equal("", NotificationRules.SoundFile("default", true));
        Assert.Equal("", NotificationRules.SoundFile(null, true));
        Assert.Null(NotificationRules.SoundFile("none", true));
        Assert.Null(NotificationRules.SoundFile("bell", false));
        Assert.Equal("", NotificationRules.SoundFile("weird", true));
    }
}

public class QuickReplyTests
{
    [Fact]
    public void Input_PutsTheTextAboveSignatureAndQuote()
    {
        var prefill = System.Text.Json.Nodes.JsonNode.Parse("""
            {"identityId":"idn_1","to":[{"email":"ada@example.com"}],"cc":[],"bcc":[],"subject":"Re: Hi","replyMode":"reply",
             "inReplyToMessageId":"msg_1","html":"<p><br></p><div data-signature=\"1\">-- Me</div><div data-quote=\"1\"><blockquote>old</blockquote></div>",
             "somethingElse":1}
            """)!.AsObject();
        var o = Postern.Core.Compose.QuickReply.Input(prefill, " Thanks <3\n\nBye ");
        var html = (string)o["html"]!;
        Assert.StartsWith("<p>Thanks &lt;3</p><p>Bye</p>", html);
        Assert.Contains("old", html);
        Assert.Equal("msg_1", (string?)o["inReplyToMessageId"]);
        Assert.Null(o["somethingElse"]);
        Assert.Equal("reply", (string?)o["replyMode"]);
        Assert.NotNull(o["attachmentIds"]);
    }
}
