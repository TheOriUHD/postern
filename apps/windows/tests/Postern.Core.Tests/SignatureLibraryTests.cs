using System.Text.Json;
using System.Text.Json.Nodes;
using Postern.Core.Compose;
using Postern.Core.Json;
using Postern.Core.Models;

namespace Postern.Core.Tests;

public class SignatureLibraryTests
{
    private static Identity Address(string email, string newId, string replyId) =>
        JsonSerializer.Deserialize($$"""{"id":"idn_{{email}}","mailboxId":"mbx_1","email":"{{email}}","signatureNewId":"{{newId}}","signatureReplyId":"{{replyId}}"}""",
            PosternJsonContext.Default.Identity)!;

    private static readonly List<LibrarySignature> Library = [new("a", "Signature", "<p>A</p>"), new("b", "Company", "<p>B</p>", 1)];

    [Fact]
    public void Parse_KeepsTheOrder()
    {
        var list = SignatureLibrary.Parse(JsonNode.Parse("""{"signatures":[{"id":"b","name":"B","html":"x","sortOrder":2},{"id":"a","name":"A","html":"y","sortOrder":0}]}"""));
        Assert.Equal(["a", "b"], list.Select(s => s.Id));
    }

    [Fact]
    public void Choices_PutTheAssignedOneFirst()
    {
        var i = Address("x@y.test", "b", "");
        Assert.Equal(["b", "a"], SignatureLibrary.Choices(Library, i, reply: false).Select(s => s.Id));
        Assert.Equal(["a", "b"], SignatureLibrary.Choices(Library, i, reply: true).Select(s => s.Id));
    }

    [Fact]
    public void AssignmentPatch_ChangesOnlyWhatDiffers()
    {
        var i = Address("x@y.test", "b", "a");
        Assert.Null(SignatureLibrary.AssignmentPatch(i, "b", new SignatureUses(true, false)));
        // Not ticked for an address that uses another one: that one stays.
        Assert.Null(SignatureLibrary.AssignmentPatch(i, "c", new SignatureUses(false, false)));
        var p = SignatureLibrary.AssignmentPatch(i, "b", new SignatureUses(false, true))!;
        Assert.Equal("", (string?)p["signatureNewId"]);
        Assert.Equal("b", (string?)p["signatureReplyId"]);
    }

    [Fact]
    public void Users_AndStartingPoints()
    {
        var all = new[] { Address("one@y.test", "a", "b"), Address("two@y.test", "a", "a"), Address("three@y.test", "", "") };
        Assert.Equal(["one@y.test", "two@y.test"], SignatureLibrary.Users(all, "a").Select(i => i.Email));
        Assert.Equal("", SignatureLibrary.StartHtml(SignatureStart.Empty, "Ada"));
        Assert.Contains("Ada &lt;b&gt;", SignatureLibrary.StartHtml(SignatureStart.Closing, "Ada <b>"));
    }
}
