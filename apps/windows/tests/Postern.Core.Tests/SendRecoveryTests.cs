using System.Text.Json.Nodes;
using Postern.Core.Compose;
using Xunit;

namespace Postern.Core.Tests;

public class SendRecoveryTests
{
    private static readonly JsonNode Outbox = JsonNode.Parse("""
        {"items":[{"draftId":"a","status":"canceled"},{"draftId":"b","status":"sent"},
        {"draftId":"c","status":"scheduled","isUndoWindow":false},{"draftId":"d","status":"scheduled","isUndoWindow":true}]}
        """)!;

    [Fact]
    public void FindsTheDraftInTheOutbox()
    {
        Assert.Null(SendRecovery.Item(Outbox, "a"));
        Assert.Null(SendRecovery.Item(Outbox, "x"));
        Assert.Equal("sent", (string?)SendRecovery.Item(Outbox, "b")?["status"]);
    }

    [Fact]
    public void SaysWhereTheMessageIs()
    {
        Assert.Equal("Compose_AlreadySent", SendRecovery.NoticeKey(SendRecovery.Item(Outbox, "b")!));
        Assert.Equal("Compose_EarlierScheduled", SendRecovery.EarlierKey(SendRecovery.Item(Outbox, "c")!));
        Assert.Equal("Compose_BeingSent", SendRecovery.NoticeKey(SendRecovery.Item(Outbox, "d")!));
    }
}
