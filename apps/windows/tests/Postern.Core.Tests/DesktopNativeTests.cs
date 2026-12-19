using Postern.Core.Desktop;
using Postern.Core.Engine;

namespace Postern.Core.Tests;

/// <summary>Batch 3C: App Lock timing, the global shortcut, the jump list, shell previews, the encrypted local copy.</summary>
public class DesktopNativeTests
{
    private static readonly DateTimeOffset T0 = new(2026, 12, 19, 10, 0, 0, TimeSpan.Zero);

    [Fact]
    public void AppLock_LocksOnlyWhenOnAndAwayLongEnough()
    {
        Assert.False(AppLockRules.ShouldLock(false, false, T0, T0.AddHours(2), 60));
        Assert.False(AppLockRules.ShouldLock(true, false, null, T0.AddHours(2), 60));
        Assert.False(AppLockRules.ShouldLock(true, true, T0, T0.AddHours(2), 60));
        Assert.False(AppLockRules.ShouldLock(true, false, T0, T0.AddSeconds(59), 60));
        Assert.True(AppLockRules.ShouldLock(true, false, T0, T0.AddSeconds(60), 60));
        Assert.True(AppLockRules.ShouldLock(true, false, T0, T0, 0));
    }

    [Fact]
    public void AppLock_AfterIsOneOfTheChoices()
    {
        Assert.Equal(60, AppLockRules.NormalizeAfter(null));
        Assert.Equal(60, AppLockRules.NormalizeAfter(42));
        Assert.Equal(0, AppLockRules.NormalizeAfter(0));
        Assert.Equal(3600, AppLockRules.NormalizeAfter(3600));
        Assert.Equal([0, 60, 300, 900, 3600], AppLockRules.AfterChoices);
    }

    [Fact]
    public void GlobalHotkey_KnownChoicesOnly_AndNoneTypesACharacter()
    {
        Assert.Equal("win+alt+n", GlobalHotkey.Parse(null).Value);
        Assert.Equal("win+alt+n", GlobalHotkey.Parse("ctrl+alt+n").Value);
        Assert.Equal("ctrl+shift+alt+m", GlobalHotkey.Parse("CTRL+SHIFT+ALT+M").Value);
        Assert.Equal((uint)'N', GlobalHotkey.Parse("win+alt+n").Key);
        // Ctrl+Alt is AltGr: every choice adds the Windows key or Shift.
        Assert.All(GlobalHotkey.Choices, c => Assert.True((c.Modifiers & (GlobalHotkey.ModWin | GlobalHotkey.ModShift)) != 0));
        Assert.StartsWith("Win+", GlobalHotkey.Display("win+alt+n"));
        Assert.EndsWith("+Alt+N", GlobalHotkey.Display("win+alt+n"));
    }

    [Fact]
    public void RecentThreads_NewestFirst_NoDuplicates_Capped()
    {
        IReadOnlyList<RecentThreads.Entry> list = [];
        for (var i = 0; i < 10; i++) list = RecentThreads.Add(list, "t" + i, "Subject " + i);
        Assert.Equal(RecentThreads.Max, list.Count);
        Assert.Equal("t9", list[0].Id);
        list = RecentThreads.Add(list, "t7", "Again");
        Assert.Equal("t7", list[0].Id);
        Assert.Equal("Again", list[0].Title);
        Assert.Single(list, e => e.Id == "t7");
        Assert.Same(list, RecentThreads.Add(list, "--compose", "x"));
        Assert.True(RecentThreads.Add([], "a", new string('x', 200))[0].Title.Length <= 60);
    }

    [Fact]
    public void ParseLaunch_ThreadFromTheJumpList()
    {
        Assert.Equal("thr_01AB-c", DesktopRules.ParseLaunch(["--thread", "thr_01AB-c"]).ThreadId);
        Assert.Null(DesktopRules.ParseLaunch(["--thread", "--compose"]).ThreadId);
        Assert.True(DesktopRules.ParseLaunch(["--thread", "--compose"]).Compose);
        Assert.Null(DesktopRules.ParseLaunch(["--thread", "..\\evil"]).ThreadId);
        Assert.Null(DesktopRules.ParseLaunch(["--thread"]).ThreadId);
        Assert.False(DesktopRules.ParseLaunch(["--thread", "abc"]).IsEmpty);
    }

    [Theory]
    [InlineData("report.docx", ".docx")]
    [InlineData("Sheet.XLSX", ".xlsx")]
    [InlineData("notes.txt", ".txt")]
    [InlineData("photo.jpg", null)]
    [InlineData("invoice.pdf", null)]
    [InlineData("setup.exe", null)]
    [InlineData("page.html", null)]
    [InlineData("drawing.svg", null)]
    [InlineData("trick.docx.lnk", null)]
    [InlineData("noext", null)]
    [InlineData("", null)]
    public void ShellPreview_OfficeAndText_NeverProgramsOrWebPages(string name, string? ext) =>
        Assert.Equal(ext, ShellPreviewRules.Extension(name));

    [Fact]
    public void EngineEnvironment_CacheKeys()
    {
        var inherited = new Dictionary<string, string?> { ["POSTERN_CACHE_KEY"] = "stray", ["POSTERN_CACHE_KEY_PREVIOUS"] = "stray" };
        var k = Enumerable.Range(0, 32).Select(i => (byte)i).ToArray();
        var none = EngineProtocol.Environment(inherited, "t", null);
        Assert.False(none.ContainsKey(EngineProtocol.CacheKeyEnv));
        Assert.False(none.ContainsKey(EngineProtocol.CachePreviousKeyEnv));
        var on = EngineProtocol.Environment(inherited, "t", null, cache: new CacheKeys(k, []));
        Assert.Equal(Convert.ToBase64String(k), on[EngineProtocol.CacheKeyEnv]);
        Assert.False(on.ContainsKey(EngineProtocol.CachePreviousKeyEnv));
        var off = EngineProtocol.Environment(inherited, "t", null, cache: new CacheKeys(null, [k, new byte[5]]));
        Assert.False(off.ContainsKey(EngineProtocol.CacheKeyEnv));
        Assert.Equal(Convert.ToBase64String(k), off[EngineProtocol.CachePreviousKeyEnv]);
    }
}
