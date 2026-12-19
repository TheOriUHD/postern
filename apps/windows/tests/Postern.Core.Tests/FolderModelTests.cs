using System.Net;
using System.Text.Json;
using Postern.Core.Api;
using Postern.Core.Json;
using Postern.Core.Models;
using Postern.Core.State;

namespace Postern.Core.Tests;

public class FolderModelTests
{
    private const string Mb = "mbx_1";

    private static Folder F(string id, string name, string? parent = null, string role = FolderRoles.Custom, string? path = null, bool hidden = false, bool favorite = false, int order = 0, string mailbox = Mb) =>
        new() { Id = id, MailboxId = mailbox, Name = name, Path = path ?? name, ParentId = parent, Role = role, Selectable = true, Hidden = hidden, Favorite = favorite, SortOrder = order };

    private static readonly Mailbox Imap = new() { Id = Mb, Email = "me@imap.test", Provider = "imap" };
    private static readonly Mailbox Gmail = new() { Id = Mb, Email = "me@gmail.test", Provider = "gmail", FolderDelete = "keep" };

    // Inbox, Sent, Trash; Clients › Acme › 2026; Archive-old; INBOX/Receipts.
    private static List<Folder> Tree() =>
    [
        F("in", "Inbox", role: FolderRoles.Inbox, path: "INBOX"),
        F("sent", "Sent", role: FolderRoles.Sent),
        F("trash", "Trash", role: FolderRoles.Trash),
        F("cl", "Clients"),
        F("acme", "Acme", "cl", path: "Clients/Acme"),
        F("y26", "2026", "acme", path: "Clients/Acme/2026"),
        F("old", "Archive-old", order: -1),
        F("rcpt", "Receipts", "in", path: "INBOX/Receipts"),
    ];

    [Fact]
    public void OnlyCustomFoldersChange_AndGmailCantNestUnderTheInbox()
    {
        var t = Tree();
        Assert.True(FolderModel.IsCustom(t.Single(f => f.Id == "cl")));
        Assert.False(FolderModel.IsCustom(t.Single(f => f.Id == "in")));
        Assert.True(FolderModel.CanHoldFolders(t.Single(f => f.Id == "in"), Imap));
        Assert.False(FolderModel.CanHoldFolders(t.Single(f => f.Id == "in"), Gmail));
        Assert.False(FolderModel.CanHoldFolders(t.Single(f => f.Id == "sent"), Imap));
    }

    [Fact]
    public void Subtree_HasTheFolderAndEverythingBelow()
    {
        Assert.True(FolderModel.SubtreeIds(Tree(), "cl").SetEquals(["cl", "acme", "y26"]));
        Assert.True(FolderModel.SubtreeIds(Tree(), "old").SetEquals(["old"]));
    }

    [Fact]
    public void Destinations_LeaveOutItselfItsSubfoldersAndItsParent()
    {
        var t = Tree();
        var acme = t.Single(f => f.Id == "acme");
        var d = FolderModel.Destinations(acme, t, Imap);
        Assert.True(d.TopLevel);
        Assert.Equal(["in", "old", "rcpt"], d.Parents.Select(f => f.Id));
        var top = FolderModel.Destinations(t.Single(f => f.Id == "cl"), t, Gmail);
        Assert.False(top.TopLevel); // already at the top
        Assert.Equal(["old", "rcpt"], top.Parents.Select(f => f.Id)); // no inbox on Gmail, no own subtree
    }

    [Fact]
    public void Destinations_HiddenOnlyWhenShown_AndOtherMailboxesNever()
    {
        var t = Tree();
        t.Add(F("hid", "Hidden", hidden: true));
        t.Add(F("else", "Elsewhere", mailbox: "mbx_2"));
        var acme = t.Single(f => f.Id == "acme");
        Assert.DoesNotContain(FolderModel.Destinations(acme, t, Imap).Parents, f => f.Id is "hid" or "else");
        Assert.Contains(FolderModel.Destinations(acme, t, Imap, showHidden: true).Parents, f => f.Id == "hid");
    }

    [Fact]
    public void CanNest_RulesForDraggingAFolder()
    {
        var t = Tree();
        Folder Get(string id) => t.Single(f => f.Id == id);
        Assert.True(FolderModel.CanNest(Get("old"), Get("cl"), t, Imap));
        Assert.False(FolderModel.CanNest(Get("cl"), Get("y26"), t, Imap)); // into its own subfolder
        Assert.False(FolderModel.CanNest(Get("acme"), Get("cl"), t, Imap)); // already there
        Assert.False(FolderModel.CanNest(Get("in"), Get("cl"), t, Imap)); // system folders stay
        Assert.False(FolderModel.CanNest(Get("old"), Get("sent"), t, Imap));
        Assert.False(FolderModel.CanNest(Get("old"), Get("in"), t, Gmail));
        Assert.True(FolderModel.CanNest(Get("acme"), null, t, Imap)); // to the top level
        Assert.False(FolderModel.CanNest(Get("cl"), null, t, Imap)); // there already
        Assert.False(FolderModel.CanNest(Get("old"), F("x", "X", mailbox: "mbx_2"), t, Imap));
    }

    [Fact]
    public void Names_TakenAndProblems()
    {
        var t = Tree();
        Assert.True(FolderModel.NameTaken(t, Mb, "cl", " acme "));
        Assert.False(FolderModel.NameTaken(t, Mb, "cl", "Acme", except: "acme"));
        Assert.False(FolderModel.NameTaken(t, Mb, null, "Acme"));
        Assert.True(FolderModel.NameTaken(t, Mb, null, "clients"));
        Assert.Equal("Enter a folder name.", FolderModel.NameProblem("  "));
        Assert.Equal("A folder name can't contain / or \\.", FolderModel.NameProblem("a/b"));
        Assert.Equal("That name is too long.", FolderModel.NameProblem(new string('x', 201)));
        Assert.Null(FolderModel.NameProblem("Receipts 2026"));
    }

    [Fact]
    public void DeleteQuestion_NamesTheFolderSubfoldersAndWhatHappensToTheMail()
    {
        var t = Tree();
        var q = FolderModel.DeleteQuestionFor(t.Single(f => f.Id == "cl"), t, Imap);
        Assert.Equal("Delete “Clients”?", q.Title);
        Assert.Equal(2, q.Subfolders);
        Assert.Equal("“Clients” and its 2 subfolders are deleted. Its mail moves to the trash.", q.Description);
        var one = FolderModel.DeleteQuestionFor(t.Single(f => f.Id == "acme"), t, Gmail);
        Assert.Equal("“Acme” and its 1 subfolder are deleted. Conversations keep their other labels and stay in All Mail.", one.Description);
        var leaf = FolderModel.DeleteQuestionFor(t.Single(f => f.Id == "y26"), t, null);
        Assert.Equal("“2026” is deleted. Its mail moves to the trash.", leaf.Description);
    }

    [Fact]
    public void Recents_NewestFirstOnceAtMostFive_AndOnlyMoveTargets()
    {
        List<string> r = [];
        foreach (var id in new[] { "a", "b", "c", "a", "d", "e", "f" }) r = FolderModel.PushRecent(r, id);
        Assert.Equal(["f", "e", "d", "a", "c"], r);
        var t = Tree();
        t.Add(F("h", "Hidden", hidden: true));
        var found = FolderModel.RecentTargets(["sent", "gone", "acme", "h", "in"], id => t.FirstOrDefault(f => f.Id == id));
        Assert.Equal(["acme", "in"], found.Select(f => f.Id));
    }

    [Fact]
    public void SidebarOrder_SystemFirstWithTheirChildren_ThenTheTree()
    {
        var rows = FolderModel.SidebarOrder(Tree());
        Assert.Equal(["in", "rcpt", "sent", "trash", "old", "cl", "acme", "y26"], rows.Select(r => r.Folder.Id));
        Assert.Equal([0, 1, 0, 0, 0, 0, 1, 2], rows.Select(r => r.Depth));
        // A folder whose parent is hidden (left out) shows at the top level.
        var shown = FolderModel.SidebarOrder(Tree().Where(f => f.Id != "cl"));
        Assert.Equal(0, shown.Single(r => r.Folder.Id == "acme").Depth);
    }

    [Fact]
    public void Favorites_InMailboxOrder_HiddenOnlyWhenShown()
    {
        Mailbox m1 = new() { Id = "m1" }, m2 = new() { Id = "m2" };
        List<Folder> t =
        [
            F("a", "A", favorite: true, mailbox: "m2"),
            F("b", "B", favorite: true, mailbox: "m1"),
            F("c", "C", favorite: true, hidden: true, mailbox: "m1"),
            F("d", "D", mailbox: "m1"),
            F("e", "E", favorite: true, mailbox: "m3"),
        ];
        Assert.Equal(["b", "a"], FolderModel.Favorites(t, [m1, m2], false).Select(f => f.Id));
        Assert.Equal(["b", "c", "a"], FolderModel.Favorites(t, [m1, m2], true).Select(f => f.Id));
    }

    [Fact]
    public void Follow_ARenamedFolderOrItsSubfolder()
    {
        var gone = F("y26", "2026", path: "Clients/Acme/2026");
        List<Folder> now = [F("new1", "Acme Inc", path: "Clients/Acme Inc"), F("new2", "2026", path: "Clients/Acme Inc/2026")];
        Assert.Equal("new2", FolderModel.Follow(gone, now, (Mb, "Clients/Acme", "Clients/Acme Inc"))?.Id);
        Assert.Null(FolderModel.Follow(gone, now));
        Assert.Null(FolderModel.Follow(gone, now, ("mbx_other", "Clients/Acme", "Clients/Acme Inc")));
    }

    [Fact]
    public void Colors_ThePalette()
    {
        Assert.Equal(["#3b6cf6", "#e5484d", "#30a46c", "#f5a524", "#8e4ec6", "#12a594", "#d6409f", "#6e56cf"], FolderModel.Colors.Select(c => c.Hex));
        Assert.True(FolderModel.SameColor(null, ""));
        Assert.True(FolderModel.SameColor("#3B6CF6", "#3b6cf6"));
        Assert.False(FolderModel.SameColor("#3b6cf6", null));
    }

    [Fact]
    public void FolderColorAndMailboxFolderDelete_Decode()
    {
        var f = JsonSerializer.Deserialize("""{"id":"f","mailboxId":"m","name":"N","path":"N","role":"custom","selectable":true,"unreadCount":0,"totalCount":0,"favorite":true,"hidden":false,"sortOrder":0,"color":"#e5484d"}""", PosternJsonContext.Default.Folder)!;
        Assert.Equal("#e5484d", f.Color);
        var m = JsonSerializer.Deserialize("""{"id":"m","email":"a@b.c","folderDelete":"keep"}""", PosternJsonContext.Default.Mailbox)!;
        Assert.Equal("keep", m.FolderDelete);
    }
}

public class FolderStateTests
{
    private static JsonElement Json(string s) => JsonDocument.Parse(s).RootElement.Clone();

    [Fact]
    public void FolderPrefChanges_UpdateTheFolder_AndDeletesRemoveIt()
    {
        var s = new MailState();
        s.UpsertFolder(new Folder { Id = "f1", MailboxId = "m", Name = "A", Path = "A", Role = FolderRoles.Custom, Selectable = true });
        s.UpsertFolder(new Folder { Id = "f2", MailboxId = "m", Name = "B", Path = "B", Role = FolderRoles.Custom, Selectable = true });
        var sum = s.Apply(new ChangesPage
        {
            Cursor = 5,
            Changes =
            [
                new Change { Seq = 1, Entity = "folderPref", Op = "upsert", Id = "f1", Data = Json("""{"id":"f1","mailboxId":"m","favorite":true,"hidden":true,"sortOrder":3,"color":"#30a46c"}""") },
                new Change { Seq = 2, Entity = "folder", Op = "delete", Id = "f2" },
            ],
        });
        Assert.True(sum.Navigation);
        var f1 = s.Folder("f1")!;
        Assert.True(f1.Favorite);
        Assert.True(f1.Hidden);
        Assert.Equal(3, f1.SortOrder);
        Assert.Equal("#30a46c", f1.Color);
        Assert.Null(s.Folder("f2"));
        Assert.Empty(s.FoldersOf("m"));
        Assert.Single(s.FoldersOf("m", includeHidden: true));
    }

    [Fact]
    public void RenameGivesANewId_TheOldOneGoes()
    {
        var s = new MailState();
        s.UpsertFolder(new Folder { Id = "old", MailboxId = "m", Name = "A", Path = "A", Role = FolderRoles.Custom });
        Assert.True(s.RemoveFolder("old"));
        s.UpsertFolder(new Folder { Id = "new", MailboxId = "m", Name = "B", Path = "B", Role = FolderRoles.Custom });
        Assert.Equal(["new"], s.AllFolders.Select(f => f.Id));
    }
}

public class FolderApiTests
{
    private static readonly Uri Engine = new("http://127.0.0.1:63009/");
    private const string FolderJson = """{"id":"fld_9","mailboxId":"mbx_1","name":"Acme","path":"Clients/Acme","parentId":"fld_1","role":"custom","selectable":true,"unreadCount":0,"totalCount":0,"favorite":false,"hidden":false,"sortOrder":0}""";

    private static (PosternApiClient Api, StubHandler H) Client(string body = FolderJson)
    {
        var h = new StubHandler(_ => new HttpResponseMessage(HttpStatusCode.OK) { Content = new StringContent(body) });
        return (new PosternApiClient(new HttpClient(h), Engine, "t"), h);
    }

    [Fact]
    public async Task Create_PostsMailboxNameAndParent()
    {
        var (api, h) = Client();
        var f = await api.CreateFolderAsync("mbx_1", " Acme ", "fld_1");
        Assert.Equal("fld_9", f.Id);
        Assert.Equal(HttpMethod.Post, h.Requests[0].Method);
        Assert.EndsWith("/api/v1/folders", h.Requests[0].RequestUri!.AbsoluteUri);
        Assert.Equal("""{"mailboxId":"mbx_1","name":"Acme","parentId":"fld_1"}""", h.Bodies[0]);
        await api.CreateFolderAsync("mbx_1", "Top");
        Assert.Equal("""{"mailboxId":"mbx_1","name":"Top"}""", h.Bodies[1]);
    }

    [Fact]
    public async Task Update_RenameAndMoveToTheTopSendsAnExplicitNull()
    {
        var (api, h) = Client();
        await api.UpdateFolderAsync("fld_9", name: "Acme Inc");
        await api.UpdateFolderAsync("fld_9", move: true, parentId: null);
        await api.UpdateFolderAsync("fld_9", move: true, parentId: "fld_2");
        Assert.All(h.Requests, r => Assert.Equal(HttpMethod.Put, r.Method));
        Assert.EndsWith("/api/v1/folders/fld_9", h.Requests[0].RequestUri!.AbsoluteUri);
        Assert.Equal("""{"name":"Acme Inc"}""", h.Bodies[0]);
        Assert.Equal("""{"parentId":null}""", h.Bodies[1]);
        Assert.Equal("""{"parentId":"fld_2"}""", h.Bodies[2]);
    }

    [Fact]
    public async Task Prefs_PatchOnlyWhatIsGiven()
    {
        var (api, h) = Client();
        await api.UpdateFolderPrefsAsync("fld_9", favorite: true);
        await api.UpdateFolderPrefsAsync("fld_9", color: "");
        await api.UpdateFolderPrefsAsync("fld_9", hidden: false, color: "#3b6cf6");
        Assert.All(h.Requests, r => Assert.Equal(HttpMethod.Patch, r.Method));
        Assert.Equal("""{"favorite":true}""", h.Bodies[0]);
        Assert.Equal("""{"color":""}""", h.Bodies[1]);
        Assert.Equal("""{"hidden":false,"color":"#3b6cf6"}""", h.Bodies[2]);
    }

    [Fact]
    public async Task Delete_ReturnsEveryDeletedId()
    {
        var (api, h) = Client("""{"deletedIds":["fld_9","fld_10"]}""");
        Assert.Equal(["fld_9", "fld_10"], await api.DeleteFolderAsync("fld_9"));
        Assert.Equal(HttpMethod.Delete, h.Requests[0].Method);
    }

    [Fact]
    public async Task Conflict_IsAPosternApiException()
    {
        var h = new StubHandler(_ => new HttpResponseMessage(HttpStatusCode.Conflict) { Content = new StringContent("""{"error":{"code":"conflict","message":"A folder with that name exists."}}""") });
        var api = new PosternApiClient(new HttpClient(h), Engine, "t");
        var e = await Assert.ThrowsAsync<PosternApiException>(() => api.CreateFolderAsync("mbx_1", "Acme"));
        Assert.Equal(HttpStatusCode.Conflict, e.Status);
    }
}
