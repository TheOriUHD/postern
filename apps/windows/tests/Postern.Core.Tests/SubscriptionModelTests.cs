using System.Text.Json;
using System.Text.Json.Nodes;
using Postern.Core.Settings;

namespace Postern.Core.Tests;

/// <summary>Settings → Subscriptions and what an unsubscribe says (web: subscriptionModel.ts).</summary>
public class SubscriptionModelTests
{
    private static JsonElement Data(string json) => JsonDocument.Parse(json).RootElement.Clone();

    [Fact]
    public void OutcomeFollowsTheMethod()
    {
        Assert.Equal(new UnsubscribeOutcome(UnsubscribeOutcome.Done), UnsubscribeOutcome.From(Data("""{"method":"oneclick"}""")));
        Assert.Equal(new UnsubscribeOutcome(UnsubscribeOutcome.Done), UnsubscribeOutcome.From(null));
        var mail = UnsubscribeOutcome.From(Data("""{"method":"mailto_sent","to":"leave@x.test"}"""));
        Assert.Equal(UnsubscribeOutcome.Emailed, mail.Kind);
        Assert.Equal("Unsubscribe email sent to leave@x.test. You shouldn't get more mail from this list.", mail.Text(archived: false));
        Assert.Equal("Unsubscribe email sent to leave@x.test. Archived.", mail.Text(archived: true));
        Assert.Equal("Unsubscribe email sent. Archived.", UnsubscribeOutcome.From(Data("""{"method":"mailto_sent"}""")).Text(true));

        var page = UnsubscribeOutcome.From(Data("""{"method":"url","url":"https://shop.test/u?x=1"}"""));
        Assert.Equal(new Uri("https://shop.test/u?x=1"), page.Page);
        Assert.Contains("unsubscribe page is open", page.Text(false));
        // Only https pages open; anything else is not handed to the browser.
        Assert.Null(UnsubscribeOutcome.From(Data("""{"method":"url","url":"http://shop.test/u"}""")).Page);
        Assert.Null(UnsubscribeOutcome.From(Data("""{"method":"url","url":"javascript:alert(1)"}""")).Page);
    }

    private static List<JsonObject> Sample() =>
    [
        JsonNode.Parse("""{"id":"list:news.shop","name":"Shop News","email":"news@shop.test","listId":"news.shop","mailboxIds":["mbx_1","mbx_2"],"recentCount":4,"lastDate":"2026-12-18T09:00:00Z","threadId":"thr_1","unsubscribe":"oneclick","inboxThreadIds":["thr_1","thr_2"],"blocked":false}""")!.AsObject(),
        JsonNode.Parse("""{"id":"from:digest@blog.test","name":"","email":"digest@blog.test","mailboxIds":["mbx_1"],"recentCount":1,"lastDate":"2026-12-01T09:00:00Z","threadId":"thr_3","unsubscribe":"mailto","inboxThreadIds":["thr_2"],"blocked":true,"unsubscribedAt":"2026-12-02T00:00:00Z"}""")!.AsObject(),
        JsonNode.Parse("""{"id":"from:promo@deals.test","name":"Deals","email":"promo@deals.test","mailboxIds":[],"recentCount":0,"lastDate":"2026-06-01T09:00:00Z","inboxThreadIds":[]}""")!.AsObject(),
    ];

    [Fact]
    public void FiltersSearchesAndPlans()
    {
        var all = Sample();
        Assert.Equal("digest@blog.test", SubscriptionModel.Name(all[1]));
        Assert.Equal(3, SubscriptionModel.Visible(all).Count);
        Assert.Equal(["list:news.shop", "from:promo@deals.test"], SubscriptionModel.Visible(all, filter: "active").Select(s => RuleModel.Str(s, "id")));
        Assert.Single(SubscriptionModel.Visible(all, filter: "unsubscribed"));
        Assert.Single(SubscriptionModel.Visible(all, "shop news"));
        Assert.Single(SubscriptionModel.Visible(all, "news.shop"));
        Assert.False(SubscriptionModel.CanUnsubscribe(all[2]));

        var plan = SubscriptionModel.PlanFor(all);
        Assert.Equal(2, plan.Unsubscribe.Count);
        Assert.Equal(["thr_1", "thr_2"], plan.Archive);
        Assert.Equal(["news@shop.test", "promo@deals.test"], plan.Block);
    }

    [Fact]
    public void DetailsLine()
    {
        var all = Sample();
        var boxes = new Dictionary<string, string> { ["mbx_1"] = "me@home.test", ["mbx_2"] = "me@work.test" };
        var now = DateTimeOffset.Parse("2026-12-19T12:00:00Z");
        var d = SubscriptionModel.Details(all[0], boxes, now);
        Assert.StartsWith("4 mails in 30 days · last ", d);
        Assert.EndsWith(" · me@home.test, me@work.test", d);
        Assert.StartsWith("1 mail in 30 days · last ", SubscriptionModel.Details(all[1], boxes, now));
        Assert.DoesNotContain("Yesterday", SubscriptionModel.Details(all[0], boxes, now));
    }
}
