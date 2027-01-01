using System.Globalization;
using System.IO.Compression;
using System.Net;
using System.Text.Json.Nodes;
using Postern.Core.Api;
using Postern.Core.Settings;

namespace Postern.Core.Tests;

/// <summary>Settings: sections, words, validation, ids, senders, shortcuts, alert channels, QR codes.</summary>
public class SettingsModelTests
{
    [Fact]
    public void Sections_FindByIdAndAlias_AdminHiddenForMembers()
    {
        Assert.Equal("rule-queue", SettingsSections.Find("queue")!.Id);
        Assert.Equal("security", SettingsSections.Find("Security")!.Id);
        Assert.Null(SettingsSections.Find("nope"));
        Assert.DoesNotContain(SettingsSections.Visible(isAdmin: false), s => s.Id == "admin");
        Assert.Contains(SettingsSections.Visible(isAdmin: true), s => s.Id == "admin");
        Assert.Equal(27, SettingsSections.All.Count);
        Assert.Equal("signatures", SettingsSections.Find("signatures")!.Id);
        Assert.Equal("subscriptions", SettingsSections.Search("newsletters", false)[0].Id);
        Assert.Equal("updates", SettingsSections.Search("beta channel", false)[0].Id);
        Assert.Equal(SettingsSections.All.Count, SettingsSections.All.Select(s => s.Id).Distinct().Count());
    }

    [Fact]
    public void Sections_SearchMatchesKeywords_LabelHitsFirst()
    {
        var hits = SettingsSections.Search("vip", isAdmin: false);
        Assert.Equal("senders", hits[0].Id);
        Assert.Equal("security", SettingsSections.Search("passkeys", false)[0].Id);
        Assert.Empty(SettingsSections.Search("invites", false));
        Assert.Equal("admin", SettingsSections.Search("invites", true)[0].Id);
        Assert.Equal("tags", SettingsSections.Search("tag", false)[0].Id);
    }

    [Fact]
    public void ErrorText_HubAwayAndReadableMessages()
    {
        var away = new PosternApiException(HttpStatusCode.ServiceUnavailable, "provider_error", "hub unreachable: dial tcp 1.2.3.4");
        Assert.True(SettingsText.IsHubUnreachable(away));
        Assert.Equal("Your Hub can't be reached right now. Try again once it's back.", SettingsText.ErrorText(away));
        Assert.Equal("Wrong password.", SettingsText.ErrorText(new PosternApiException(HttpStatusCode.Forbidden, "forbidden", "wrong password")));
        Assert.Equal("Something went wrong. Try again.", SettingsText.ErrorText(new PosternApiException(HttpStatusCode.BadRequest, "http_400", "HTTP 400")));
        Assert.Equal("Something went wrong on your Hub. Try again in a moment.", SettingsText.ErrorText(new PosternApiException(HttpStatusCode.InternalServerError, "internal", "boom")));
        Assert.True(SettingsText.IsNotImplemented(new PosternApiException(HttpStatusCode.NotImplemented, "not_implemented", "x")));
        Assert.Null(SettingsText.Readable("imap: i/o timeout"));
    }

    [Fact]
    public void ParseFieldError_ReadsHubValidationPaths()
    {
        var e = new PosternApiException(HttpStatusCode.BadRequest, "invalid_request", "conditions.0.value: must not be empty");
        var fe = SettingsText.ParseFieldError(e);
        Assert.Equal("conditions.0.value", fe!.Value.Path);
        Assert.Equal("Must not be empty.", fe.Value.Message);
        Assert.Null(SettingsText.ParseFieldError(new PosternApiException(HttpStatusCode.Conflict, "conflict", "a: b")));
    }

    [Fact]
    public void UndoFailure_FinalOnConflict()
    {
        Assert.True(SettingsText.UndoFailure(new PosternApiException(HttpStatusCode.Conflict, "conflict", "x")).Final);
        Assert.False(SettingsText.UndoFailure(new PosternApiException(HttpStatusCode.BadGateway, "provider_error", "x")).Final);
    }

    [Fact]
    public void Words_CountsSizesLagUptime()
    {
        Assert.Equal("1 conversation", SettingsText.Plural(1, "{n} conversation", "{n} conversations"));
        Assert.Equal("under a minute", SettingsText.Lag(10));
        Assert.Equal("5 minutes", SettingsText.Lag(300));
        Assert.Equal("2 days", SettingsText.Lag(2 * 86400));
        Assert.Equal("3 days, 4 hours", SettingsText.Uptime(3 * 86400 + 4 * 3600 + 5));
        Assert.Equal("512 B", SettingsText.Bytes(512));
        Assert.Equal("JBSW Y3DP EHPK 3PXP", SettingsText.GroupSecret("JBSWY3DPEHPK3PXP"));
        Assert.Equal("Re  invoice.eml", SettingsText.EmlName("Re: invoice", "x").Replace(" ", " "));
        Assert.Equal("cus_1.eml", SettingsText.EmlName("  ", "cus_1"));
    }

    [Fact]
    public void MailboxStatus_PlainWordsAndDetails()
    {
        var s = SettingsText.MailboxStatus("backfilling", null, 0.426);
        Assert.Equal("Downloading mail, 43% done", s.Text);
        var e = SettingsText.MailboxStatus("auth_error", "imap: LOGIN failed", 0);
        Assert.Equal("error", e.Tone);
        Assert.Equal("imap: LOGIN failed", e.Details);
        Assert.Null(SettingsText.MailboxStatus("live", "old error", 1).Details);
    }

    [Fact]
    public void Dates_ListAndFuture()
    {
        var c = CultureInfo.GetCultureInfo("en-US");
        SettingsText.TimeFormat = "24h";
        try
        {
            var now = new DateTimeOffset(2026, 12, 5, 12, 0, 0, TimeZoneInfo.Local.GetUtcOffset(new DateTime(2026, 12, 5, 12, 0, 0)));
            Assert.Equal("09:30", SettingsText.ListDate(now.AddHours(-2.5), now, c));
            Assert.Equal("Yesterday", SettingsText.ListDate(now.AddDays(-1), now, c));
            Assert.Equal("Mar 5, 2024", SettingsText.ListDate(new DateTimeOffset(2024, 3, 5, 12, 0, 0, now.Offset), now, c));
            Assert.Equal("in 5 minutes", SettingsText.FutureDate(now.AddMinutes(5), now, c));
            Assert.Equal("tomorrow at 09:00", SettingsText.FutureDate(now.Date.AddDays(1).AddHours(9), now, c));
            SettingsText.TimeFormat = "12h";
            Assert.Equal("9:30 AM", SettingsText.ListDate(now.AddHours(-2.5), now, c));
        }
        finally
        {
            SettingsText.TimeFormat = "system";
        }
    }

    [Fact]
    public void Validation_EmailTimeTotpColor()
    {
        Assert.True(SettingsValidation.IsValidEmail(" pat@example.test "));
        Assert.False(SettingsValidation.IsValidEmail("pat@example"));
        Assert.False(SettingsValidation.IsValidEmail("pat example@x.de"));
        Assert.Equal(["a@b.de", "c@d.de"], SettingsValidation.SplitAddresses("a@b.de, c@d.de;"));
        Assert.Equal("“nope” isn't an email address.", SettingsValidation.RecipientsProblem(["a@b.de", "nope"]));
        Assert.True(SettingsValidation.IsTime("22:00"));
        Assert.False(SettingsValidation.IsTime("24:00"));
        Assert.Equal("123456", SettingsValidation.TotpCode("123 456"));
        Assert.Null(SettingsValidation.TotpCode("12345"));
        Assert.Equal("thanks", SettingsValidation.TemplateShortcut(";tha nks"));
        Assert.Equal("#aabbcc", SettingsValidation.HexColor("ABC"));
        Assert.Null(SettingsValidation.HexColor("#12"));
        Assert.False(SettingsValidation.IsPasswordLongEnough("short"));
    }

    [Fact]
    public void ClientIds_PrefixedSortableUlids()
    {
        var at = DateTimeOffset.FromUnixTimeMilliseconds(1_700_000_000_000);
        var a = ClientIds.New("tag", at);
        var b = ClientIds.New("tag", at);
        Assert.StartsWith("tag_", a);
        Assert.Equal(30, a.Length);
        Assert.True(string.CompareOrdinal(a, b) < 0, "ids of the same millisecond still sort");
        Assert.Matches("^[0-9a-hjkmnp-tv-z]{26}$", a[4..]);
        Assert.StartsWith("spc_", ClientIds.New("space"));
    }

    private static JsonObject Sender(string email, bool vip = false, bool blocked = false, bool images = false, string screening = "none") =>
        new() { ["id"] = "snd_" + email, ["email"] = email, ["vip"] = vip, ["blocked"] = blocked, ["allowImages"] = images, ["screening"] = screening, ["updatedAt"] = "2026-12-01T10:00:00Z" };

    [Fact]
    public void Senders_FilterCountAndUndo()
    {
        var all = new[] { Sender("b@x.de", vip: true), Sender("a@x.de", blocked: true, images: true), Sender("c@x.de"), Sender("d@y.de", screening: "allowed") };
        var visible = SenderModel.Visible(all);
        Assert.Equal(["a@x.de", "b@x.de", "d@y.de"], visible.Select(s => RuleModel.Str(s, "email")));
        Assert.Single(SenderModel.Visible(all, "y.de"));
        Assert.Equal(4, SenderModel.Visible(all, keep: new HashSet<string> { "snd_c@x.de" }).Count);
        var n = SenderModel.Counts(all);
        Assert.Equal(3, n["all"]);
        Assert.Equal(1, n["screened"]);
        Assert.Equal(new SenderModel.Change("vip", false), SenderModel.Inverse(new("vip", true), all[2]));
        Assert.Equal(new SenderModel.Change("screen", Decision: "allow"), SenderModel.Inverse(new("screen", Decision: "block"), all[3]));
        Assert.Null(SenderModel.Inverse(new("screen", Decision: "allow"), all[2]));
        Assert.Equal(2, SenderModel.Clear(all[1]).Count);
        Assert.Equal("Blocked a@x.de. Their mail goes to Spam from now on.", SenderModel.Message(new("blocked", true), "a@x.de"));
        var s = Sender("e@x.de");
        SenderModel.Apply(s, new("screen", Decision: "block"));
        Assert.Equal("blocked", RuleModel.Str(s, "screening"));
    }

    [Fact]
    public void Shortcuts_ConflictsCombosAndRecording()
    {
        Assert.Equal("thread.archive", ShortcutModel.FindConflict("thread.star", "e", null));
        Assert.Null(ShortcutModel.FindConflict("thread.star", "q", null));
        Assert.Equal("go.inbox", ShortcutModel.FindConflict("thread.star", "g", null)); // "g" starts "g i"
        Assert.Equal("fixed.enter", ShortcutModel.FindConflict("thread.star", "enter", null));
        var custom = new Dictionary<string, string> { ["thread.archive"] = "" };
        Assert.Null(ShortcutModel.FindConflict("thread.star", "e", custom));
        Assert.Equal("", ShortcutModel.Resolve(custom)["thread.archive"]);
        Assert.Equal("mod+k", ShortcutModel.Combo("K", ctrl: true, alt: false, shift: false));
        Assert.Equal("shift+i", ShortcutModel.Combo("I", false, false, shift: true));
        Assert.Equal("#", ShortcutModel.Combo("#", false, false, shift: true));
        Assert.Equal("\\", ShortcutModel.Combo("\\", ctrl: true, alt: true, shift: false, altGr: true));
        Assert.Equal("esc", ShortcutModel.Combo("Escape", false, false, false));
        Assert.Equal("cancel", ShortcutModel.Record(null, "esc").Kind);
        Assert.Equal("wait", ShortcutModel.Record(null, "g").Kind);
        Assert.Equal("g i", ShortcutModel.Record("g", "i").Keys);
        Assert.Equal("mod+k", ShortcutModel.Record(null, "mod+k").Keys);
        Assert.Equal("Ctrl+K", ShortcutModel.Display("mod+k"));
        Assert.Equal("G then I", ShortcutModel.Display("g i"));
        Assert.Equal("Ctrl+Enter", ShortcutModel.Display("mod+enter"));
        Assert.Equal("Ctrl++", ShortcutModel.Display("mod++"));
    }

    [Fact]
    public void AlertChannels_SecretsAreWriteOnly()
    {
        var channels = JsonNode.Parse("""{"ntfy":{"enabled":true,"server":"https://ntfy.sh","topic":"t","tokenConfigured":true},"discord":{"enabled":false,"webhookConfigured":false},"gotify":{"enabled":false,"server":"","tokenConfigured":false}}""")!.AsObject();
        var d = AlertChannelModel.Draft(channels, "ntfy");
        Assert.Equal(new ChannelDraft(true, "https://ntfy.sh", "t", "", false), d);
        Assert.True(AlertChannelModel.SecretConfigured(channels, "ntfy"));
        Assert.False(AlertChannelModel.Dirty(d, d));
        Assert.Equal("""{"ntfy":{"enabled":true,"server":"https://ntfy.sh","topic":"t"}}""", AlertChannelModel.Input("ntfy", d).ToJsonString());
        Assert.Equal("""{"ntfy":{"enabled":true,"server":"https://ntfy.sh","topic":"t","token":""}}""", AlertChannelModel.Input("ntfy", d with { ClearSecret = true }).ToJsonString());
        Assert.Equal("""{"discord":{"enabled":true,"webhookUrl":"https://discord.com/api/webhooks/1"}}""",
            AlertChannelModel.Input("discord", new ChannelDraft(true, "", "", " https://discord.com/api/webhooks/1 ", false)).ToJsonString());
    }

    [Theory]
    [InlineData("hello", 1)]
    [InlineData("otpauth://totp/Postern:pat@example.test?secret=JBSWY3DPEHPK3PXP&issuer=Postern", 5)]
    public void QrCode_PicksTheSmallestVersion(string text, int version)
    {
        var q = QrCode.Encode(text);
        Assert.Equal(version, q.Version);
        Assert.Equal(version * 4 + 17, q.Size);
        // Finder pattern corners and the always-dark module.
        Assert.True(q[0, 0] && q[6, 6] && !q[1, 1] && q[2, 2]);
        Assert.True(q[8, q.Size - 8]);
        MaybeWritePng(q, $"qr-v{version}.png");
    }

    [Fact]
    public void QrCode_LongPairingLinksFit()
    {
        var edge = Convert.ToBase64String(new byte[180]);
        var q = QrCode.Encode("postern://pair?hub=https%3A%2F%2Fmail.example.org&code=K7QF-2M9X&edge=" + edge);
        Assert.InRange(q.Version, 10, 14);
        MaybeWritePng(q, "qr-long.png");
    }

    /// <summary>With POSTERN_QR_PNG_DIR set, writes the code as a PNG (4 px per module, 4-module quiet zone) so a real decoder can check it.</summary>
    private static void MaybeWritePng(QrCode q, string name)
    {
        var dir = Environment.GetEnvironmentVariable("POSTERN_QR_PNG_DIR");
        if (string.IsNullOrEmpty(dir)) return;
        const int scale = 4, border = 4;
        var w = (q.Size + border * 2) * scale;
        var raw = new MemoryStream();
        for (var y = 0; y < w; y++)
        {
            raw.WriteByte(0);
            for (var x = 0; x < w; x++) raw.WriteByte(q[x / scale - border, y / scale - border] ? (byte)0 : (byte)255);
        }
        using var f = File.Create(Path.Combine(dir, name));
        f.Write([0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A]);
        void Chunk(string type, byte[] data)
        {
            var len = BitConverter.GetBytes(data.Length);
            Array.Reverse(len);
            f.Write(len);
            var td = System.Text.Encoding.ASCII.GetBytes(type).Concat(data).ToArray();
            f.Write(td);
            var crc = BitConverter.GetBytes(Crc32(td));
            Array.Reverse(crc);
            f.Write(crc);
        }
        var ihdr = new byte[13];
        var wb = BitConverter.GetBytes(w);
        Array.Reverse(wb);
        wb.CopyTo(ihdr, 0);
        wb.CopyTo(ihdr, 4);
        ihdr[8] = 8; // bit depth
        ihdr[9] = 0; // greyscale
        Chunk("IHDR", ihdr);
        var z = new MemoryStream();
        using (var zs = new ZLibStream(z, CompressionLevel.Optimal, leaveOpen: true)) zs.Write(raw.ToArray());
        Chunk("IDAT", z.ToArray());
        Chunk("IEND", []);
    }

    private static uint Crc32(byte[] data)
    {
        var c = 0xFFFFFFFFu;
        foreach (var b in data)
        {
            c ^= b;
            for (var k = 0; k < 8; k++) c = (c & 1) != 0 ? 0xEDB88320u ^ (c >> 1) : c >> 1;
        }
        return c ^ 0xFFFFFFFFu;
    }
}

public class UserTimeZoneTests
{
    [Fact]
    public void WindowsIdsBecomeIana()
    {
        var berlin = TimeZoneInfo.FindSystemTimeZoneById(OperatingSystem.IsWindows() ? "W. Europe Standard Time" : "Europe/Berlin");
        Assert.Equal("Europe/Berlin", UserTimeZone.IanaId(berlin));
    }

    [Fact]
    public void ReportsOnlyAChange()
    {
        var tokyo = TimeZoneInfo.FindSystemTimeZoneById(OperatingSystem.IsWindows() ? "Tokyo Standard Time" : "Asia/Tokyo");
        Assert.Equal("Asia/Tokyo", UserTimeZone.ToReport("", tokyo));
        Assert.Equal("Asia/Tokyo", UserTimeZone.ToReport("Europe/Berlin", tokyo));
        Assert.Null(UserTimeZone.ToReport("Asia/Tokyo", tokyo));
    }
}
