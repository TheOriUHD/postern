using System.Globalization;
using System.Net;
using System.Text;
using System.Text.Json;
using Postern.Core.Api;
using Postern.Core.Compose;
using Postern.Core.Json;
using Postern.Core.Models;

namespace Postern.Core.Tests;

public class FeatureRulesTests
{
    private static readonly string[] All =
        [Caps.SendAndArchive, Caps.ReadReceipts, Caps.TemplateAttachments, Caps.Nudges, Caps.ThreadCleanup, Caps.Reactions, Caps.CloudLinks, Caps.ProviderContacts, Caps.SharedMailboxes, Caps.AliasDiscovery];

    [Fact]
    public void SendAndArchiveOnlyForRepliesWithTheSettingAndCapability()
    {
        Assert.True(FeatureRules.SendAndArchiveShown(All, true, "reply"));
        Assert.True(FeatureRules.SendAndArchiveShown(All, true, "forward"));
        Assert.False(FeatureRules.SendAndArchiveShown(All, true, null));
        Assert.False(FeatureRules.SendAndArchiveShown(All, false, "reply"));
        Assert.False(FeatureRules.SendAndArchiveShown([], true, "reply"));
    }

    [Fact]
    public void ReactNotForListMailOwnMailOrOlderHubs()
    {
        var m = new Message { From = new Address { Email = "anna@example.com" } };
        Assert.True(FeatureRules.CanReact(All, m, ["me@example.org"]));
        Assert.False(FeatureRules.CanReact([], m, ["me@example.org"]));
        Assert.False(FeatureRules.CanReact(All, m, ["ANNA@example.com"]));
        Assert.False(FeatureRules.CanReact(All, m with { ListUnsubscribe = new ListUnsubscribe { Url = "https://x" } }, []));
        Assert.False(FeatureRules.CanReact(All, m with { IsReaction = true }, []));
    }

    [Fact]
    public void ReactionMailsAreFolded()
    {
        var list = new List<Message> { new() { Id = "a" }, new() { Id = "b", IsReaction = true }, new() { Id = "c" } };
        Assert.Equal(["a", "c"], FeatureRules.Visible(list).Select(m => m.Id));
        Assert.Single(FeatureRules.Visible([new Message { Id = "r", IsReaction = true }]));
    }

    [Fact]
    public void ReactionChipCountsAndNames()
    {
        var (label, names) = FeatureRules.ReactionChip(new MessageReaction { Emoji = "👍", Count = 3, Mine = true, From = [new Address { Name = "Anna", Email = "a@x" }] });
        Assert.Equal("👍 3", label);
        Assert.Equal("Anna, you, 1 other", names);
        Assert.Equal("🎉", FeatureRules.ReactionChip(new MessageReaction { Emoji = "🎉", Count = 1, From = [new Address { Email = "b@x" }] }).Label);
    }

    [Fact]
    public void CleanUpFromThreeMessages()
    {
        Assert.False(FeatureRules.CanCleanUp(All, 2));
        Assert.True(FeatureRules.CanCleanUp(All, 3));
        Assert.False(FeatureRules.CanCleanUp([], 5));
    }

    [Fact]
    public void NudgesOnlyInTheUnfilteredInbox()
    {
        Assert.True(FeatureRules.NudgesShown(All, true, "inbox", false));
        Assert.False(FeatureRules.NudgesShown(All, true, "inbox", true));
        Assert.False(FeatureRules.NudgesShown(All, true, "sent", false));
        Assert.False(FeatureRules.NudgesShown(All, false, "inbox", false));
        var now = new DateTimeOffset(2026, 12, 19, 12, 0, 0, TimeSpan.Zero);
        Assert.Equal("Sent 4 days ago", FeatureRules.SentAgo(now.AddDays(-4), now));
        Assert.Equal("Sent yesterday", FeatureRules.SentAgo(now.AddDays(-1), now));
    }

    [Fact]
    public void CloudLinkOfferFollowsTheMailboxExtras()
    {
        var mb = new Mailbox { Provider = "microsoft", Grants = new MailboxExtras { Available = [MailboxExtra.CloudFiles], Granted = [] } };
        Assert.Equal(FeatureRules.CloudOffer.Allow, FeatureRules.CloudLinkOffer(All, mb));
        Assert.Equal(FeatureRules.CloudOffer.Share, FeatureRules.CloudLinkOffer(All, mb with { Grants = new MailboxExtras { Available = [MailboxExtra.CloudFiles], Granted = [MailboxExtra.CloudFiles] } }));
        Assert.Equal(FeatureRules.CloudOffer.None, FeatureRules.CloudLinkOffer([], mb));
        Assert.Equal(FeatureRules.CloudOffer.None, FeatureRules.CloudLinkOffer(All, mb with { Grants = null }));
        Assert.Equal("Allow OneDrive links…", FeatureRules.AllowCloudLabel(mb));
    }

    [Fact]
    public void CloudLinkParagraph()
    {
        var link = new CloudLink { Url = "https://1drv.ms/x?a=1&b=2", Filename = "Plan <final>.pdf", Size = 1, Scope = "organization" };
        Assert.Equal("<p><a href=\"https://1drv.ms/x?a=1&amp;b=2\">Plan &lt;final&gt;.pdf</a> (40 MB) – only people in your organization can open it</p>", FeatureRules.CloudLinkHtml(link, "40 MB"));
        Assert.Equal("<p><a href=\"u\">f</a> (1 KB)</p>", FeatureRules.CloudLinkHtml(new CloudLink { Url = "u", Filename = "f", Scope = "anyone" }, "1 KB"));
    }

    [Fact]
    public void ExtrasAndDelegation()
    {
        var mb = new Mailbox { Id = "m1", Email = "me@contoso.com", Provider = "microsoft", Grants = new MailboxExtras { Available = MailboxExtra.All.ToList(), Granted = [MailboxExtra.Contacts] } };
        Assert.Equal([MailboxExtra.Contacts, MailboxExtra.SharedMailboxes], FeatureRules.ExtrasWith(mb, MailboxExtra.SharedMailboxes));
        Assert.Equal("OneDrive links for large files", FeatureRules.ExtraLabel(MailboxExtra.CloudFiles, "microsoft"));
        Assert.True(FeatureRules.DelegationApplies(All, mb, "sales@contoso.com"));
        Assert.False(FeatureRules.DelegationApplies(All, mb, "ME@contoso.com"));
        Assert.True(FeatureRules.DelegationApplies(All, new Mailbox { Provider = "microsoft", Email = "s@c", SharedVia = "m1" }, "s@c"));
        Assert.False(FeatureRules.DelegationApplies([], mb, "sales@contoso.com"));
        Assert.Equal("Shared · via me@contoso.com", FeatureRules.SharedSubtitle(new Mailbox { SharedVia = "m1" }, [mb]));
        Assert.Equal("Sales (on behalf)", FeatureRules.FromLabel("Sales", "onBehalf"));
        Assert.Equal("Sales", FeatureRules.FromLabel("Sales", "sendAs"));
    }

    [Fact]
    public void PersonCardText()
    {
        Assert.Equal("From your Google contacts", FeatureRules.SourceLabel("google"));
        Assert.Equal("Collected from mail", FeatureRules.SourceLabel("mail"));
        var en = CultureInfo.GetCultureInfo("en-US");
        Assert.Equal("April 2", FeatureRules.Birthday("--04-02", en));
        Assert.Contains("1990", FeatureRules.Birthday("1990-04-02", en));
        Assert.Equal("AS", FeatureRules.Initials("Anna Schmidt", "a@x"));
        Assert.Equal("Z", FeatureRules.Initials(null, "zed@x"));
    }

    [Fact]
    public void NewFieldsDecode()
    {
        var mb = JsonSerializer.Deserialize("""{"id":"m","grants":{"available":["contacts","cloudFiles"],"granted":["contacts"]},"contacts":{"count":12,"syncedAt":"2026-12-19T10:00:00Z"},"sharedVia":"p"}""", PosternJsonContext.Default.Mailbox)!;
        Assert.Equal(["contacts"], mb.Grants!.Granted);
        Assert.Equal(12, mb.Contacts!.Count);
        Assert.Equal("p", mb.SharedVia);
        var msg = JsonSerializer.Deserialize("""{"id":"x","reactions":[{"emoji":"👍","from":[{"email":"a@x"}],"count":1,"mine":false}],"isReaction":false}""", PosternJsonContext.Default.Message)!;
        Assert.Equal("👍", msg.Reactions![0].Emoji);
        var body = JsonSerializer.Deserialize("""{"messageId":"x","remoteContent":"none","trackersBlocked":0,"readReceipt":{"to":"a@x","state":"pending"}}""", PosternJsonContext.Default.MessageBody)!;
        Assert.Equal("pending", body.ReadReceipt!.State);
        var card = JsonSerializer.Deserialize("""{"contact":{"id":"c","name":"Anna","emails":["a@x","anna@y"],"vip":false,"blocked":false,"allowImages":false,"screening":"none","messageCount":2,"sentCount":1,"sources":["google","mail"],"phones":[{"label":"mobile","number":"+49 1"}],"addresses":[{"text":"Hauptstr. 1"}],"birthday":"--04-02","webUrl":"https://contacts.google.com/x"},"recentThreads":[],"recentFiles":[{"attachment":{"id":"f","filename":"a.pdf","contentType":"application/pdf","size":3,"inline":false},"messageId":"m","threadId":"t","date":"2026-12-01T00:00:00Z","fromMe":true}]}""", PosternJsonContext.Default.PersonCard)!;
        Assert.Equal(["a@x", "anna@y"], card.Contact.AllEmails());
        Assert.Equal("a.pdf", card.RecentFiles![0].Attachment.Filename);
    }

    private sealed class Stub(HttpStatusCode status, string body) : HttpMessageHandler
    {
        public List<(string Method, string Path, string Body)> Seen { get; } = [];

        protected override async Task<HttpResponseMessage> SendAsync(HttpRequestMessage request, CancellationToken cancellationToken)
        {
            Seen.Add((request.Method.Method, request.RequestUri!.PathAndQuery, request.Content is null ? "" : await request.Content.ReadAsStringAsync(cancellationToken)));
            return new HttpResponseMessage(status) { Content = new StringContent(body, Encoding.UTF8, "application/json") };
        }
    }

    [Fact]
    public async Task ClientCallsTheNewEndpoints()
    {
        var stub = new Stub(HttpStatusCode.OK, """{"messageIds":["a","b"]}""");
        var api = new PosternApiClient(new HttpClient(stub), new Uri("http://127.0.0.1:1"), "t");
        Assert.Equal(["a", "b"], await api.CleanUpThreadAsync("t1", dryRun: true));
        Assert.Equal(("POST", "/api/v1/threads/t1/cleanup"), (stub.Seen[0].Method, stub.Seen[0].Path));
        Assert.Contains("\"dryRun\":true", stub.Seen[0].Body);

        var notFound = new Stub(HttpStatusCode.NotFound, """{"error":{"code":"not_found","message":"no"}}""");
        var api2 = new PosternApiClient(new HttpClient(notFound), new Uri("http://127.0.0.1:1"), "t");
        Assert.Null(await api2.LookupContactAsync("a@x"));
        Assert.Equal("/api/v1/contacts/lookup?email=a%40x", notFound.Seen[0].Path);

        var consent = new Stub(HttpStatusCode.OK, """{"authUrl":"https://login.example/x"}""");
        var api3 = new PosternApiClient(new HttpClient(consent), new Uri("http://127.0.0.1:1"), "t");
        var url = await api3.StartExtrasConsentAsync(new Mailbox { Id = "m", Provider = "gmail", Email = "a@gmail.com" }, ["contacts", "cloudFiles"]);
        Assert.Equal("https://login.example/x", url);
        Assert.Contains("\"grants\":[\"contacts\",\"cloudFiles\"]", consent.Seen[0].Body);
        Assert.Contains("\"mailboxId\":\"m\"", consent.Seen[0].Body);
    }
}
