using System.Text.Json.Nodes;
using System.Text.RegularExpressions;
using Postern.Core.Localization;
using Postern.Core.State;

namespace Postern.Core.Settings;

/// <summary>One condition row of the rule editor: a local key (so its error stays with it) and the protocol JSON.</summary>
public sealed class ConditionItem(string key, JsonObject c)
{
    public string Key { get; } = key;
    public JsonObject C { get; set; } = c;
}

/// <summary>One "Then" row: an older action ({type:"archive"}, {type:"addTag",tagId}) or a newer step (RuleStep JSON).</summary>
public sealed class ThenItem(string key, JsonObject a)
{
    public string Key { get; } = key;
    public JsonObject A { get; set; } = a;
    public string Type => RuleModel.Str(A, "type");
}

/// <summary>The rule editor's state (web: features/settings/ruleModel.ts RuleDraft).</summary>
public sealed class RuleDraft
{
    public string Name { get; set; } = "";
    public bool Enabled { get; set; } = true;
    public string Query { get; set; } = "";
    public List<string> MailboxIds { get; set; } = [];
    public List<ConditionItem> Conditions { get; set; } = [];
    public List<ConditionItem> Exceptions { get; set; } = [];
    /// <summary>"all" | "any"</summary>
    public string Match { get; set; } = "all";
    /// <summary>"live" | "test"</summary>
    public string Mode { get; set; } = "live";
    /// <summary>Live or Test was picked by hand: adding a sending step no longer changes it.</summary>
    public bool ModeTouched { get; set; }
    public List<ThenItem> Then { get; set; } = [];
    public bool StopProcessing { get; set; }
    /// <summary>"newMail" | "periodic" | "manual" | "send".</summary>
    public string Trigger { get; set; } = "newMail";
    /// <summary>periodic: minutes between runs (15–10080).</summary>
    public int IntervalMinutes { get; set; } = 60;
    /// <summary>periodic: the folders it looks in (empty = each mailbox's Inbox).</summary>
    public List<string> FolderIds { get; set; } = [];
    /// <summary>manual: a button in the reading toolbar.</summary>
    public bool QuickToolbar { get; set; }
    /// <summary>manual: Ctrl+Shift+1–9, or null.</summary>
    public int? QuickShortcut { get; set; }
    /// <summary>manual: one of <see cref="RuleModel.QuickStepIcons"/>, or null.</summary>
    public string? QuickIcon { get; set; }
}

/// <summary>
/// The rule builder's model, a port of apps/web/src/features/settings/ruleModel.ts. Conditions and
/// steps stay protocol JSON (packages/protocol RuleCondition / RuleStep), so nothing the editor does
/// not know is dropped. The older actions (archive, tag, move…) and the newer steps are shown in one
/// list; on the wire older actions go into `actions`, steps into `steps` in the order shown.
/// </summary>
public static class RuleModel
{
    public const string DefaultRedirectPrefix = "[REDIR]";
    public static readonly string[] SendingSteps = ["redirect", "forward", "reply"];
    public static readonly string[] TerminalSteps = ["redirect", "capture", "delete"];
    private static readonly string[] LegacyTypes = ["archive", "markRead", "flag", "trash", "spam", "addTag", "move", "category", "notify", "color"];
    private static readonly string[] LegacyLocation = ["archive", "trash", "spam", "move"];
    /// <summary>Kinds that may appear more than once (one row per tag).</summary>
    private static readonly string[] Repeatable = ["addTag", "copy", "forward", "webhook"];

    public static readonly string[] ConditionKinds = ["address", "text", "header", "has_attachments", "size", "received_time", "age", "date_range", "is_reply", "is_automated"];

    public static readonly string[] Triggers = ["newMail", "periodic", "manual", "send"];
    /// <summary>"Every …" choices in minutes: 15 min … 1 week.</summary>
    public static readonly int[] Intervals = [15, 30, 60, 120, 360, 720, 1440, 10080];
    /// <summary>packages/protocol QUICK_STEP_ICONS.</summary>
    public static readonly string[] QuickStepIcons = ["bolt", "archive", "folder", "tag", "flag", "read", "unread", "trash", "forward", "reply", "check", "star", "person", "clock"];
    public static readonly string[] AgeUnits = ["hours", "days", "weeks", "months"];

    /// <summary>The "Add a step" menu, grouped as in the web app.</summary>
    public static readonly (string Label, string[] Types)[] AddGroups =
    [
        (Loc.Get("RuleGroup_AddMove"), ["archive", "move", "copy", "spam", "delete", "capture"]),
        (Loc.Get("RuleGroup_AddMark"), ["markRead", "markUnread", "flag", "unflag", "color", "addTag", "category"]),
        (Loc.Get("RuleGroup_AddTell"), ["notify", "notifyMessage", "webhook"]),
        (Loc.Get("RuleGroup_AddSend"), ["redirect", "forward", "reply"]),
    ];

    /// <summary>Hub-only steps: devices never run them while the Hub is away.</summary>
    public static readonly string[] HubOnly = ["redirect", "forward", "reply", "capture", "webhook", "notifyMessage"];

    public static readonly string[] HeaderSuggestions = ["List-Id", "List-Unsubscribe", "Auto-Submitted", "Precedence", "X-Spam-Flag", "X-Mailer", "Authentication-Results"];

    private static int _keySeq;
    public static string NewKey() => "k" + Interlocked.Increment(ref _keySeq);

    public static bool IsLegacy(JsonObject a) => LegacyTypes.Contains(Str(a, "type"));
    public static bool IsStep(JsonObject a) => !IsLegacy(a);
    public static bool IsTerminal(JsonObject a) => IsLegacy(a) ? LegacyLocation.Contains(Str(a, "type")) : TerminalSteps.Contains(Str(a, "type"));
    public static bool IsSending(JsonObject a) => IsStep(a) && SendingSteps.Contains(Str(a, "type"));

    /// <summary>
    /// What a rule did, from the activity log or a test run. The Hub writes these lines in English:
    /// in another language (and for colors, always) they are said again in the app's words.
    /// </summary>
    public static string ActionSummary(string action, string summary)
    {
        if (action == "color")
        {
            var i = Array.IndexOf(ColorWords, summary.StartsWith("Color ", StringComparison.Ordinal) ? summary[6..] : "");
            return i >= 0 ? Loc.Format("RuleThen_colorNamed", FlagColors.Name(i)) : ThenLabel(action);
        }
        if (Loc.Culture.TwoLetterISOLanguageName == "en") return summary;
        switch (action)
        {
            case "archive" or "markRead" or "markUnread" or "flag" or "unflag" or "trash" or "spam" or "move" or "copy" or "addTag" or "category" or "reply" or "capture" or "notifyMessage":
                return ThenLabel(action);
            case "delete":
                return summary == "Delete permanently" ? Loc.Get("RuleRun_DeletePermanent") : ThenLabel("trash");
            case "notify":
                return $"{ThenLabel(action)}: {Loc.Get(summary == "Don't notify" ? "RuleEditor_Never" : "RuleEditor_Always")}";
            case "redirect" or "forward":
            {
                // "Redirect to a@b.de" / "Forward as attachment to …": keep the addresses.
                var at = summary.IndexOf(" to ", StringComparison.Ordinal);
                if (at < 0) return ThenLabel(action);
                var to = summary[(at + 4)..];
                const string original = " from the original sender";
                if (to.EndsWith(original, StringComparison.Ordinal)) to = to[..^original.Length];
                return $"{ThenLabel(action)}: {to}";
            }
            case "webhook":
                return $"{ThenLabel(action)}: {summary.Split(' ')[^1]}";
            default:
                return summary;
        }
    }

    /// <summary>The Hub's color names in FlagColors order (rulematch/summary.go).</summary>
    private static readonly string[] ColorWords = ["red", "orange", "yellow", "green", "blue", "purple", "gray"];

    // ───────────────────────────── from and to the wire ──

    /// <summary>The editor state for a rule (GET /rules item), or a new rule with one empty "From contains" row.</summary>
    public static RuleDraft FromRule(JsonObject? rule)
    {
        if (rule is null)
        {
            return new RuleDraft { Conditions = [new(NewKey(), DefaultCondition("address"))] };
        }
        var d = new RuleDraft
        {
            Name = Str(rule, "name"),
            Enabled = Bool(rule, "enabled", true),
            Query = Str(rule, "query"),
            MailboxIds = StrList(rule["mailboxIds"]),
            Conditions = ObjList(rule["conditions"]).Select(c => new ConditionItem(NewKey(), c)).ToList(),
            Exceptions = ObjList(rule["exceptions"]).Select(c => new ConditionItem(NewKey(), c)).ToList(),
            Match = Str(rule, "match") is "any" ? "any" : "all",
            Mode = Str(rule, "mode") is "test" ? "test" : "live",
            ModeTouched = true,
            StopProcessing = Bool(rule, "stopProcessing", false),
            Trigger = Str(rule, "trigger") is { Length: > 0 } t ? t : "newMail",
            IntervalMinutes = Num(rule["intervalMinutes"]) is { } iv ? (int)iv : 60,
            FolderIds = StrList(rule["folderIds"]),
        };
        if (rule["quickStep"] is JsonObject qs)
        {
            d.QuickToolbar = Bool(qs, "toolbar", false);
            d.QuickShortcut = Num(qs["shortcut"]) is { } n && n is >= 1 and <= 9 ? (int)n : null;
            d.QuickIcon = Str(qs, "icon") is { Length: > 0 } ic ? ic : null;
        }
        d.Then.AddRange(LegacyItems(rule["actions"] as JsonObject));
        d.Then.AddRange(ObjList(rule["steps"]).Select(s => new ThenItem(NewKey(), s)));
        return d;
    }

    private static IEnumerable<ThenItem> LegacyItems(JsonObject? a)
    {
        if (a is null) yield break;
        if (Bool(a, "archive", false)) yield return Item(new() { ["type"] = "archive" });
        if (Str(a, "moveToFolderId") is { Length: > 0 } f) yield return Item(new() { ["type"] = "move", ["folderId"] = f });
        if (Bool(a, "trash", false)) yield return Item(new() { ["type"] = "trash" });
        if (Bool(a, "spam", false)) yield return Item(new() { ["type"] = "spam" });
        if (Bool(a, "markRead", false)) yield return Item(new() { ["type"] = "markRead" });
        if (Bool(a, "flag", false)) yield return Item(new() { ["type"] = "flag" });
        foreach (var t in StrList(a["addTagIds"])) yield return Item(new() { ["type"] = "addTag", ["tagId"] = t });
        if (Str(a, "category") is { Length: > 0 } c) yield return Item(new() { ["type"] = "category", ["category"] = c });
        if (Str(a, "notify") is { Length: > 0 } n) yield return Item(new() { ["type"] = "notify", ["notify"] = n });
        if (Num(a["color"]) is { } color) yield return Item(new() { ["type"] = "color", ["color"] = (int)color });
    }

    private static ThenItem Item(JsonObject a) => new(NewKey(), a);

    /// <summary>The colour 0–6 of a "color" row.</summary>
    public static int ColorOf(JsonObject a) => FlagColors.Clamp((int)(Num(a["color"]) ?? 0));

    /// <summary>"Color: Red" for a "color" row, else the step's name.</summary>
    public static string ThenSummary(JsonObject a) => Str(a, "type") == "color"
        ? Loc.Format("RuleThen_colorNamed", FlagColors.Name(ColorOf(a)))
        : ThenLabel(Str(a, "type"));

    /// <summary>RuleActions from the older rows.</summary>
    public static JsonObject ActionsFromDraft(RuleDraft d)
    {
        var a = new JsonObject();
        var tags = new List<string>();
        foreach (var i in d.Then)
        {
            if (!IsLegacy(i.A)) continue;
            switch (i.Type)
            {
                case "addTag":
                    var t = Str(i.A, "tagId");
                    if (t.Length > 0 && !tags.Contains(t)) tags.Add(t);
                    break;
                case "move":
                    if (Str(i.A, "folderId") is { Length: > 0 } f) a["moveToFolderId"] = f;
                    break;
                case "category":
                    a["category"] = Str(i.A, "category");
                    break;
                case "notify":
                    a["notify"] = Str(i.A, "notify");
                    break;
                case "color":
                    a["color"] = ColorOf(i.A);
                    break;
                default:
                    a[i.Type] = true;
                    break;
            }
        }
        if (tags.Count > 0) a["addTagIds"] = new JsonArray([.. tags.Select(x => (JsonNode)x)]);
        return a;
    }

    public static JsonArray StepsFromDraft(RuleDraft d) =>
        new([.. d.Then.Where(i => IsStep(i.A)).Select(i => (JsonNode)CleanStep(i.A))]);

    /// <summary>Trims what was typed; leaves out optional fields that are empty.</summary>
    public static JsonObject CleanStep(JsonObject s)
    {
        var type = Str(s, "type");
        switch (type)
        {
            case "redirect":
            {
                var o = new JsonObject { ["type"] = "redirect", ["to"] = CleanList(s["to"]) };
                if (s["subjectPrefix"] is not null) o["subjectPrefix"] = Str(s, "subjectPrefix");
                // Who it comes from: absent (or anything else) is the mailbox's own address.
                if (Str(s, "from") == "original") o["from"] = "original";
                return o;
            }
            case "forward":
            {
                var o = new JsonObject { ["type"] = "forward", ["to"] = CleanList(s["to"]) };
                var comment = Str(s, "comment").Trim();
                if (comment.Length > 0) o["comment"] = comment;
                if (Bool(s, "asAttachment", false)) o["asAttachment"] = true;
                if (!Bool(s, "keepSentCopy", true)) o["keepSentCopy"] = false;
                return o;
            }
            case "reply":
            {
                var o = new JsonObject { ["type"] = "reply", ["text"] = Str(s, "text").Trim() };
                if (!Bool(s, "keepSentCopy", true)) o["keepSentCopy"] = false;
                return o;
            }
            case "webhook":
                return new JsonObject { ["type"] = "webhook", ["url"] = Str(s, "url").Trim() };
            case "notifyMessage":
            {
                var o = new JsonObject { ["type"] = "notifyMessage" };
                var m = Str(s, "message").Trim();
                if (m.Length > 0) o["message"] = m;
                if (Bool(s, "alertChannels", false)) o["alertChannels"] = true;
                return o;
            }
            case "delete":
                return Bool(s, "permanent", false) ? new JsonObject { ["type"] = "delete", ["permanent"] = true } : new JsonObject { ["type"] = "delete" };
            default:
                return (JsonObject)s.DeepClone();
        }
    }

    private static JsonArray CleanList(JsonNode? to) => new([.. StrList(to).Select(x => x.Trim()).Where(x => x.Length > 0).Select(x => (JsonNode)x)]);

    public static JsonObject CleanCondition(JsonObject c)
    {
        var o = (JsonObject)c.DeepClone();
        switch (Str(c, "kind"))
        {
            case "address":
            case "text":
                o["value"] = Str(c, "value").Trim();
                break;
            case "header":
                var op = Str(c, "op");
                o = new JsonObject { ["kind"] = "header", ["name"] = Str(c, "name").Trim(), ["op"] = op };
                if (op is not ("exists" or "not_exists")) o["value"] = Str(c, "value").Trim();
                break;
            case "received_time":
                o["days"] = new JsonArray([.. IntList(c["days"]).Order().Select(x => (JsonNode)x)]);
                break;
        }
        return o;
    }

    /// <summary>What is sent to the Hub when the rule is saved (RuleInput).</summary>
    public static JsonObject InputFromDraft(RuleDraft d)
    {
        var o = BaseInput(d);
        o["trigger"] = d.Trigger;
        if (d.Trigger == "periodic")
        {
            o["intervalMinutes"] = d.IntervalMinutes;
            o["folderIds"] = new JsonArray([.. d.FolderIds.Select(x => (JsonNode)x)]);
        }
        if (d.Trigger == "manual")
        {
            var q = new JsonObject { ["toolbar"] = d.QuickToolbar };
            if (d.QuickShortcut is { } n) q["shortcut"] = n;
            if (d.QuickIcon is { Length: > 0 } i) q["icon"] = i;
            o["quickStep"] = q;
        }
        return o;
    }

    private static JsonObject BaseInput(RuleDraft d) => new()
    {
        ["name"] = d.Name.Trim(),
        ["enabled"] = d.Enabled,
        ["query"] = d.Query.Trim(),
        ["mailboxIds"] = new JsonArray([.. d.MailboxIds.Select(x => (JsonNode)x)]),
        ["conditions"] = new JsonArray([.. d.Conditions.Select(x => (JsonNode)CleanCondition(x.C))]),
        ["exceptions"] = new JsonArray([.. d.Exceptions.Select(x => (JsonNode)CleanCondition(x.C))]),
        ["match"] = d.Match,
        ["mode"] = d.Mode,
        ["actions"] = ActionsFromDraft(d),
        ["steps"] = StepsFromDraft(d),
        ["stopProcessing"] = d.StopProcessing,
    };

    /// <summary>What "Test against recent mail" sends: rows that aren't filled in yet are left out, so the test still runs.</summary>
    public static JsonObject TestRequestFromDraft(RuleDraft d)
    {
        var problems = Problems(d).Keys.ToList();
        var copy = Clone(d);
        copy.Then = [.. d.Then.Where(i => !problems.Any(k => k == "then." + i.Key || k.StartsWith("then." + i.Key + ".", StringComparison.Ordinal)))];
        var input = InputFromDraft(copy);
        input.Remove("name");
        input.Remove("enabled");
        // The test only needs the trigger (it decides whether "older than" may be tried).
        input.Remove("intervalMinutes");
        input.Remove("folderIds");
        input.Remove("quickStep");
        return input;
    }

    private static RuleDraft Clone(RuleDraft d) => new()
    {
        Name = d.Name, Enabled = d.Enabled, Query = d.Query, MailboxIds = [.. d.MailboxIds], Conditions = [.. d.Conditions], Exceptions = [.. d.Exceptions],
        Match = d.Match, Mode = d.Mode, ModeTouched = d.ModeTouched, Then = [.. d.Then], StopProcessing = d.StopProcessing,
        Trigger = d.Trigger, IntervalMinutes = d.IntervalMinutes, FolderIds = [.. d.FolderIds], QuickToolbar = d.QuickToolbar, QuickShortcut = d.QuickShortcut, QuickIcon = d.QuickIcon,
    };

    /// <summary>
    /// Picks when the rule runs. A rule run by hand needs no condition, so condition rows that were
    /// never filled in go; a new rule run by hand starts Live (the user starts it).
    /// </summary>
    public static void SetTrigger(RuleDraft d, string trigger)
    {
        d.Trigger = trigger;
        if (trigger != "manual") return;
        d.Conditions.RemoveAll(c => Str(c.C, "kind") is "address" or "text" && Str(c.C, "value").Trim().Length == 0);
        if (!d.ModeTouched) d.Mode = "live";
    }

    /// <summary>Why a step doesn't run with the rule's trigger (a note on its row), or null.</summary>
    public static string? NotRunNote(string trigger, JsonObject a)
    {
        var type = Str(a, "type");
        var permanent = type == "delete" && Bool(a, "permanent", false);
        return trigger switch
        {
            "periodic" when type is "redirect" or "forward" or "reply" or "webhook" or "notifyMessage" or "capture" || permanent => Loc.Get("RuleEditor_NotPeriodic"),
            "periodic" when IsLegacy(a) && type is "category" or "notify" => Loc.Get("RuleEditor_OnlyArriving"),
            "send" when type is "redirect" or "reply" or "capture" || permanent => Loc.Get("RuleEditor_NotOnSent"),
            "send" when IsLegacy(a) && type is "category" or "notify" => Loc.Get("RuleEditor_OnlyArriving"),
            _ => null,
        };
    }

    /// <summary>The short label of a rule's trigger for the list ("Every 2 h", "Quick Step"); null for new mail (the usual case).</summary>
    public static string? TriggerBadge(JsonObject rule) => Str(rule, "trigger") switch
    {
        "periodic" => IntervalLabel(Num(rule["intervalMinutes"]) is { } n ? (int)n : 60),
        "manual" => rule["quickStep"] is JsonObject ? Loc.Get("RuleTrigger_QuickStep") : Loc.Get("RuleTrigger_Manual"),
        "send" => Loc.Get("RuleTrigger_Send"),
        _ => null,
    };

    public static string TriggerLabel(string trigger) => trigger switch
    {
        "periodic" => Loc.Get("RuleTrigger_Periodic"),
        "manual" => Loc.Get("RuleTrigger_Manual"),
        "send" => Loc.Get("RuleTrigger_Send"),
        _ => Loc.Get("RuleTrigger_NewMail"),
    };

    /// <summary>"Every 15 min", "Every hour", "Every 2 h", "Every day", "Every week", or "Every 90 min" for an interval that isn't one of the choices.</summary>
    public static string IntervalLabel(int minutes) => minutes switch
    {
        10080 => Loc.Get("RuleInterval_Week"),
        60 => Loc.Get("RuleInterval_Hour"),
        _ when minutes % 1440 == 0 => Loc.Plural("RuleInterval_Days", minutes / 1440),
        _ when minutes % 60 == 0 => Loc.Format("RuleInterval_Hours", minutes / 60),
        _ => Loc.Format("RuleInterval_Minutes", minutes),
    };

    // ───────────────────────────── defaults ──

    /// <param name="trigger">Age starts as "older than 30 days" on rules that look at mail already there, "newer than" otherwise.</param>
    public static JsonObject DefaultCondition(string kind, string trigger = "newMail") => kind switch
    {
        "age" => new() { ["kind"] = kind, ["op"] = trigger is "periodic" or "manual" ? "older" : "newer", ["count"] = 30, ["unit"] = "days" },
        "date_range" => new() { ["kind"] = kind, ["from"] = DateTime.Today.AddDays(-30).ToString("yyyy-MM-dd", System.Globalization.CultureInfo.InvariantCulture) },
        "address" => new() { ["kind"] = kind, ["part"] = "from", ["op"] = "contains", ["value"] = "" },
        "text" => new() { ["kind"] = kind, ["part"] = "subject", ["op"] = "contains", ["value"] = "" },
        "header" => new() { ["kind"] = kind, ["name"] = "", ["op"] = "contains", ["value"] = "" },
        "size" => new() { ["kind"] = kind, ["op"] = "gt", ["kb"] = 1024 },
        "received_time" => new() { ["kind"] = kind, ["days"] = new JsonArray(1, 2, 3, 4, 5), ["from"] = "18:00", ["to"] = "08:00" },
        _ => new() { ["kind"] = kind, ["value"] = true },
    };

    public static JsonObject DefaultAction(string type, string? tagId = null, string? folderId = null) => type switch
    {
        "addTag" => new() { ["type"] = type, ["tagId"] = tagId ?? "" },
        "move" or "copy" => new() { ["type"] = type, ["folderId"] = folderId ?? "" },
        "category" => new() { ["type"] = type, ["category"] = "notifications" },
        "notify" => new() { ["type"] = type, ["notify"] = "always" },
        "redirect" => new() { ["type"] = type, ["to"] = new JsonArray(""), ["subjectPrefix"] = DefaultRedirectPrefix },
        "forward" => new() { ["type"] = type, ["to"] = new JsonArray("") },
        "reply" => new() { ["type"] = type, ["text"] = "" },
        "webhook" => new() { ["type"] = type, ["url"] = "" },
        "color" => new() { ["type"] = type, ["color"] = 0 },
        _ => new() { ["type"] = type },
    };

    /// <summary>Why a step can't be added now: null (it can), "already" (left out of the menu), "terminal" or "conflict".</summary>
    public static string? CannotAdd(RuleDraft d, string type)
    {
        var types = d.Then.Select(i => i.Type).ToList();
        if (!Repeatable.Contains(type) && types.Contains(type)) return "already";
        if (IsTerminal(DefaultAction(type)) && d.Then.Any(i => IsTerminal(i.A))) return "terminal";
        if ((type == "markRead" && types.Contains("markUnread")) || (type == "markUnread" && types.Contains("markRead"))) return "conflict";
        if ((type == "flag" && types.Contains("unflag")) || (type == "unflag" && types.Contains("flag"))) return "conflict";
        return null;
    }

    public static ThenItem? TerminalItem(RuleDraft d) => d.Then.FirstOrDefault(i => IsTerminal(i.A));

    public static bool HasSendingStep(RuleDraft d) => d.Then.Any(i => IsSending(i.A));

    /// <summary>Adds a step. The first step that sends mail switches the rule to Test, unless the mode was picked by hand.</summary>
    public static void AddAction(RuleDraft d, JsonObject a)
    {
        var firstSend = IsSending(a) && !d.Then.Any(i => IsSending(i.A));
        d.Then.Add(new ThenItem(NewKey(), a));
        if (firstSend && !d.ModeTouched) d.Mode = "test";
    }

    // ───────────────────────────── problems, by field ──

    /// <summary>
    /// Everything that keeps the rule from being saved, keyed by field: "name", "conditions", "then",
    /// "conditions.&lt;key&gt;.value", "then.&lt;key&gt;.to", … (&lt;key&gt; is the row's local key).
    /// </summary>
    public static Dictionary<string, string> Problems(RuleDraft d)
    {
        var o = new Dictionary<string, string>();
        if (d.Name.Trim().Length == 0) o["name"] = Loc.Get("Rule_NeedName");
        if (d.Query.Trim().Length == 0 && d.Conditions.Count == 0 && d.Trigger != "manual") o["conditions"] = Loc.Get("Rule_NeedCondition");
        if (d.Trigger == "periodic" && d.IntervalMinutes is < 15 or > 10080) o["intervalMinutes"] = Loc.Get("Rule_IntervalRange");
        if (d.Trigger == "periodic" && d.FolderIds.Count > 50) o["folderIds"] = Loc.Get("Rule_TooManyFolders");
        if (d.Trigger is "newMail" or "send")
            foreach (var c in d.Conditions.Where(c => Str(c.C, "kind") == "age" && Str(c.C, "op") == "older"))
                o[$"conditions.{c.Key}.op"] = Loc.Get("Rule_OlderNeedsPeriodic");
        if (d.Conditions.Count > 20) o["conditions"] = Loc.Get("Rule_TooManyConditions");
        if (d.Exceptions.Count > 20) o["exceptions"] = Loc.Get("Rule_TooManyExceptions");
        foreach (var c in d.Conditions) ConditionProblems("conditions", c, o);
        foreach (var c in d.Exceptions) ConditionProblems("exceptions", c, o);
        if (d.Then.Count == 0) o["then"] = Loc.Get("Rule_NeedStep");
        else if (StepsFromDraft(d).Count > 10) o["then"] = Loc.Get("Rule_TooManySteps");
        foreach (var i in d.Then) ActionProblems(i, o);
        var terminals = d.Then.Where(i => IsTerminal(i.A)).ToList();
        var counted = terminals.Count(i => IsStep(i.A)) + (terminals.Any(i => IsLegacy(i.A)) ? 1 : 0);
        if (counted > 1) o["then"] = Loc.Format("Rule_OnlyOneTerminal", string.Join(", ", terminals.Select(i => ThenLabel(i.Type))));
        var types = d.Then.Select(i => i.Type).ToList();
        if (types.Contains("markRead") && types.Contains("markUnread")) o["then"] = Loc.Get("Rule_ReadConflict");
        if (types.Contains("flag") && types.Contains("unflag")) o["then"] = Loc.Get("Rule_StarConflict");
        return o;
    }

    private static readonly Regex TimeRe = new(@"^\d\d:\d\d$");
    private static readonly Regex UrlRe = new(@"^https?://\S+$", RegexOptions.IgnoreCase);

    private static bool RegexOk(string v)
    {
        try
        {
            _ = new Regex(v, RegexOptions.IgnoreCase, TimeSpan.FromMilliseconds(100));
            return true;
        }
        catch (ArgumentException)
        {
            return false;
        }
    }

    private static void ConditionProblems(string list, ConditionItem item, Dictionary<string, string> o)
    {
        var p = $"{list}.{item.Key}";
        var c = item.C;
        switch (Str(c, "kind"))
        {
            case "address":
            case "text":
            {
                var v = Str(c, "value");
                if (v.Trim().Length == 0) o[p + ".value"] = Loc.Get("Rule_NeedValue");
                else if (v.Length > 500) o[p + ".value"] = Loc.Get("Rule_ValueTooLong");
                else if (Str(c, "op") == "regex" && !RegexOk(v)) o[p + ".value"] = Loc.Get("Rule_BadPattern");
                break;
            }
            case "header":
            {
                if (Str(c, "name").Trim().Length == 0) o[p + ".name"] = Loc.Get("Rule_NeedHeaderName");
                var op = Str(c, "op");
                if (op is not ("exists" or "not_exists"))
                {
                    var v = Str(c, "value");
                    if (v.Trim().Length == 0) o[p + ".value"] = Loc.Get("Rule_NeedValue");
                    else if (op == "regex" && !RegexOk(v)) o[p + ".value"] = Loc.Get("Rule_BadPattern");
                }
                break;
            }
            case "size":
            {
                var kb = Num(c["kb"]) ?? double.NaN;
                if (!(kb >= 1 && kb <= 1_000_000)) o[p + ".kb"] = Loc.Get("Rule_SizeRange");
                break;
            }
            case "age":
            {
                var n = Num(c["count"]) ?? double.NaN;
                if (!(n >= 1 && n <= 1000 && n == Math.Floor(n))) o[p + ".count"] = Loc.Get("Rule_AgeRange");
                break;
            }
            case "date_range":
            {
                var from = Str(c, "from");
                var to = Str(c, "to");
                if (from.Length == 0 && to.Length == 0) o[p + ".from"] = Loc.Get("Rule_NeedDate");
                else if (from.Length > 0 && to.Length > 0 && string.CompareOrdinal(to, from) < 0) o[p + ".to"] = Loc.Get("Rule_DateOrder");
                break;
            }
            case "received_time":
                if (IntList(c["days"]).Count == 0) o[p + ".days"] = Loc.Get("Rule_NeedDay");
                if (!TimeRe.IsMatch(Str(c, "from"))) o[p + ".from"] = Loc.Get("Rule_NeedTime");
                if (!TimeRe.IsMatch(Str(c, "to"))) o[p + ".to"] = Loc.Get("Rule_NeedTime");
                break;
        }
    }

    private static void ActionProblems(ThenItem item, Dictionary<string, string> o)
    {
        var p = "then." + item.Key;
        var a = item.A;
        switch (item.Type)
        {
            case "redirect":
            case "forward":
            {
                var to = StrList(a["to"]).Select(x => x.Trim()).Where(x => x.Length > 0).ToList();
                if (to.Count == 0) o[p + ".to"] = Loc.Get("Rule_NeedAddress");
                else if (to.Count > 5) o[p + ".to"] = Loc.Get("Rule_TooManyAddresses");
                else if (to.FirstOrDefault(x => !SettingsValidation.IsValidEmail(x)) is { } bad) o[p + ".to"] = Loc.Format("Rule_BadEmail", bad);
                break;
            }
            case "reply":
            {
                var t = Str(a, "text");
                if (t.Trim().Length == 0) o[p + ".text"] = Loc.Get("Rule_NeedReplyText");
                else if (t.Length > 10_000) o[p + ".text"] = Loc.Get("Rule_ReplyTooLong");
                break;
            }
            case "webhook":
                if (!UrlRe.IsMatch(Str(a, "url").Trim())) o[p + ".url"] = Loc.Get("Rule_NeedUrl");
                break;
            case "copy":
            case "move":
                if (Str(a, "folderId").Length == 0) o[p + ".folderId"] = Loc.Get("Rule_NeedFolder");
                break;
            case "addTag":
                if (Str(a, "tagId").Length == 0) o[p + ".tagId"] = Loc.Get("Rule_NeedTag");
                break;
        }
    }

    /// <summary>The condition rows are complete enough to try the rule on recent mail.</summary>
    public static bool Testable(RuleDraft d)
    {
        if (d.Query.Trim().Length == 0 && d.Conditions.Count == 0 && d.Trigger != "manual") return false;
        return !Problems(d).Keys.Any(k => k.StartsWith("conditions.", StringComparison.Ordinal) || k.StartsWith("exceptions.", StringComparison.Ordinal));
    }

    /// <summary>
    /// The on-screen field for a Hub error path. Steps are numbered among steps only; unknown or
    /// out-of-range paths fall back to the section ("conditions", "then", …) or "form".
    /// </summary>
    public static string FieldKeyForPath(RuleDraft d, string path)
    {
        var parts = path.Split('.');
        var head = parts[0];
        var idx = parts.Length > 1 ? parts[1] : null;
        var tail = parts.Length > 2 ? "." + string.Join('.', parts[2..]) : "";
        if (head is "conditions" or "exceptions")
        {
            var list = head == "conditions" ? d.Conditions : d.Exceptions;
            return int.TryParse(idx, out var n) && n >= 0 && n < list.Count ? $"{head}.{list[n].Key}{tail}" : head;
        }
        if (head == "steps")
        {
            var steps = d.Then.Where(i => IsStep(i.A)).ToList();
            return int.TryParse(idx, out var n) && n >= 0 && n < steps.Count ? $"then.{steps[n].Key}{tail}" : "then";
        }
        if (head == "actions") return "then";
        if (head is "name" or "query" or "mailboxIds" or "match" or "mode" or "intervalMinutes" or "folderIds" or "quickStep" or "trigger") return head;
        return "form";
    }

    /// <summary>First error for a row or field: the exact key, then anything under it.</summary>
    public static string? ErrorAt(IReadOnlyDictionary<string, string> errors, string key)
    {
        if (errors.TryGetValue(key, out var e)) return e;
        var k = errors.Keys.FirstOrDefault(x => x.StartsWith(key + ".", StringComparison.Ordinal));
        return k is null ? null : errors[k];
    }

    // ───────────────────────────── words ──

    public static readonly (string Value, string Label)[] AddressParts = [("from", Loc.Get("RulePart_From")), ("to", Loc.Get("RulePart_To")), ("cc", Loc.Get("RulePart_Cc")), ("reply_to", Loc.Get("RulePart_ReplyTo")), ("any_recipient", Loc.Get("RulePart_AnyRecipient"))];
    public static readonly (string Value, string Label)[] AddressOps = [("contains", Loc.Get("RuleOp_Contains")), ("not_contains", Loc.Get("RuleOp_NotContains")), ("equals", Loc.Get("RuleOp_Equals")), ("domain", Loc.Get("RuleOp_Domain")), ("regex", Loc.Get("RuleOp_Regex"))];
    public static readonly (string Value, string Label)[] TextParts = [("subject", Loc.Get("RulePart_Subject")), ("body", Loc.Get("RulePart_Body")), ("attachment_name", Loc.Get("RulePart_AttachmentName"))];
    public static readonly (string Value, string Label)[] TextOps = [("contains", Loc.Get("RuleOp_Contains")), ("not_contains", Loc.Get("RuleOp_NotContains")), ("equals", Loc.Get("RuleOp_Equals")), ("starts_with", Loc.Get("RuleOp_StartsWith")), ("ends_with", Loc.Get("RuleOp_EndsWith")), ("regex", Loc.Get("RuleOp_Regex"))];
    public static readonly (string Value, string Label)[] HeaderOps = [("exists", Loc.Get("RuleOp_Exists")), ("not_exists", Loc.Get("RuleOp_NotExists")), ("contains", Loc.Get("RuleOp_Contains")), ("equals", Loc.Get("RuleOp_Equals")), ("regex", Loc.Get("RuleOp_Regex"))];
    public static readonly string[] Weekdays = [Loc.Get("Weekday_Sun"), Loc.Get("Weekday_Mon"), Loc.Get("Weekday_Tue"), Loc.Get("Weekday_Wed"), Loc.Get("Weekday_Thu"), Loc.Get("Weekday_Fri"), Loc.Get("Weekday_Sat")];

    public static string ConditionLabel(string kind) => kind switch
    {
        "address" => Loc.Get("RuleCond_address"),
        "text" => Loc.Get("RuleCond_text"),
        "header" => Loc.Get("RuleCond_header"),
        "has_attachments" => Loc.Get("RuleCond_has_attachments"),
        "size" => Loc.Get("RuleCond_size"),
        "received_time" => Loc.Get("RuleCond_received_time"),
        "is_reply" => Loc.Get("RuleCond_is_reply"),
        "is_automated" => Loc.Get("RuleCond_is_automated"),
        "age" => Loc.Get("RuleCond_age"),
        "date_range" => Loc.Get("RuleCond_date_range"),
        _ => kind,
    };

    public static string AgeUnitLabel(string unit) => unit switch
    {
        "hours" => Loc.Get("RuleUnit_hours"),
        "weeks" => Loc.Get("RuleUnit_weeks"),
        "months" => Loc.Get("RuleUnit_months"),
        _ => Loc.Get("RuleUnit_days"),
    };

    /// <summary>"2025-03-01" in the language's short date, or the text as it is.</summary>
    public static string DayText(string ymd) =>
        DateOnly.TryParseExact(ymd, "yyyy-MM-dd", System.Globalization.CultureInfo.InvariantCulture, System.Globalization.DateTimeStyles.None, out var d)
            ? d.ToString("d", Loc.Culture) : ymd;

    /// <summary>The yes/no wording of a boolean condition.</summary>
    public static (string Yes, string No) YesNoWords(string kind) => kind switch
    {
        "has_attachments" => (Loc.Get("RuleYes_HasAttachments"), Loc.Get("RuleNo_HasAttachments")),
        "is_reply" => (Loc.Get("RuleYes_IsReply"), Loc.Get("RuleNo_IsReply")),
        _ => (Loc.Get("RuleYes_IsAutomated"), Loc.Get("RuleNo_IsAutomated")),
    };

    public static string ThenLabel(string type) => type switch
    {
        "archive" => Loc.Get("RuleThen_archive"),
        "move" => Loc.Get("RuleThen_move"),
        "copy" => Loc.Get("RuleThen_copy"),
        "trash" => Loc.Get("RuleThen_trash"),
        "spam" => Loc.Get("RuleThen_spam"),
        "delete" => Loc.Get("RuleThen_delete"),
        "capture" => Loc.Get("RuleThen_capture"),
        "markRead" => Loc.Get("RuleThen_markRead"),
        "markUnread" => Loc.Get("RuleThen_markUnread"),
        "flag" => Loc.Get("RuleThen_flag"),
        "unflag" => Loc.Get("RuleThen_unflag"),
        "color" => Loc.Get("RuleThen_color"),
        "addTag" => Loc.Get("RuleThen_addTag"),
        "category" => Loc.Get("RuleThen_category"),
        "notify" => Loc.Get("RuleThen_notify"),
        "notifyMessage" => Loc.Get("RuleThen_notifyMessage"),
        "redirect" => Loc.Get("RuleThen_redirect"),
        "forward" => Loc.Get("RuleThen_forward"),
        "reply" => Loc.Get("RuleThen_reply"),
        "webhook" => Loc.Get("RuleThen_webhook"),
        _ => type,
    };

    public static string? ThenHint(string type) => type switch
    {
        "archive" => Loc.Get("RuleHint_archive"),
        "capture" => Loc.Get("RuleHint_capture"),
        "delete" => Loc.Get("RuleHint_delete"),
        "redirect" => Loc.Get("RuleHint_redirect"),
        "forward" => Loc.Get("RuleHint_forward"),
        "reply" => Loc.Get("RuleHint_reply"),
        "webhook" => Loc.Get("RuleHint_webhook"),
        "notifyMessage" => Loc.Get("RuleHint_notifyMessage"),
        "notify" => Loc.Get("RuleHint_notify"),
        "category" => Loc.Get("RuleHint_category"),
        _ => null,
    };

    private static string Label((string Value, string Label)[] list, string v) => list.FirstOrDefault(x => x.Value == v).Label ?? v;

    /// <summary>One condition as a short phrase: "From is at domain “acme.com”".</summary>
    public static string ConditionText(JsonObject c)
    {
        static string Q(string v) => Loc.Format("Rule_Quoted", v);
        switch (Str(c, "kind"))
        {
            case "address": return $"{Label(AddressParts, Str(c, "part"))} {Label(AddressOps, Str(c, "op"))} {Q(Str(c, "value"))}";
            case "text": return $"{Label(TextParts, Str(c, "part"))} {Label(TextOps, Str(c, "op"))} {Q(Str(c, "value"))}";
            case "header":
            {
                var op = Str(c, "op");
                return op is "exists" or "not_exists" ? $"{Str(c, "name")} {Label(HeaderOps, op)}" : $"{Str(c, "name")} {Label(HeaderOps, op)} {Q(Str(c, "value"))}";
            }
            case "has_attachments": return Bool(c, "value", true) ? Loc.Get("RuleYes_HasAttachments") : Loc.Get("RuleNo_HasAttachments");
            case "size":
            {
                var kb = c["kb"]?.ToString() ?? "";
                return Loc.Format(Str(c, "op") == "gt" ? "RuleText_Larger" : "RuleText_Smaller", kb);
            }
            case "received_time":
            {
                var days = IntList(c["days"]);
                var dayText = days.Count == 7 ? Loc.Get("RuleText_AnyDay") : string.Join(", ", days.Where(x => x is >= 0 and <= 6).Select(x => Weekdays[x]));
                return Loc.Format("RuleText_Received", dayText, Str(c, "from"), Str(c, "to"));
            }
            case "is_reply": return Bool(c, "value", true) ? Loc.Get("RuleYes_IsReply") : Loc.Get("RuleNo_IsReply");
            case "is_automated": return Bool(c, "value", true) ? Loc.Get("RuleCond_is_automated") : Loc.Get("RuleCondText_NotAutomated");
            case "age":
            {
                var n = (long)(Num(c["count"]) ?? 0);
                var unit = Str(c, "unit") is { Length: > 0 } u ? u : "days";
                var span = unit switch
                {
                    "hours" => Loc.Plural("RuleAgo_hours", n),
                    "weeks" => Loc.Plural("RuleAgo_weeks", n),
                    "months" => Loc.Plural("RuleAgo_months", n),
                    _ => Loc.Plural("RuleAgo_days", n),
                };
                return Loc.Format(Str(c, "op") == "older" ? "RuleText_Older" : "RuleText_Newer", span);
            }
            case "date_range":
            {
                var from = Str(c, "from");
                var to = Str(c, "to");
                if (from.Length > 0 && to.Length > 0) return Loc.Format("RuleText_Between", DayText(from), DayText(to));
                return from.Length > 0 ? Loc.Format("RuleText_OnOrAfter", DayText(from)) : Loc.Format("RuleText_OnOrBefore", DayText(to));
            }
            default: return Str(c, "kind");
        }
    }

    private static string InPhrase(JsonObject c)
    {
        var s = ConditionText(c);
        // English phrases continue a sentence in lower case; German nouns keep their capital.
        return Str(c, "kind") == "header" || s.Length == 0 || Loc.Culture.TwoLetterISOLanguageName != "en" ? s : char.ToLowerInvariant(s[0]) + s[1..];
    }

    /// <summary>The line under a rule in the list: what it matches.</summary>
    public static string MatchText(JsonObject rule)
    {
        var conds = ObjList(rule["conditions"]);
        var query = Str(rule, "query").Trim();
        var parts = new List<string>();
        if (conds.Count > 0) parts.Add(string.Join(" " + Loc.Get(Str(rule, "match") == "any" ? "RuleText_Or" : "RuleText_And") + " ", conds.Select((c, i) => i == 0 ? ConditionText(c) : InPhrase(c))));
        if (query.Length > 0) parts.Add(conds.Count > 0 ? Loc.Format("RuleText_Search", query) : query);
        var s = string.Join(" " + Loc.Get("RuleText_And") + " ", parts);
        var ex = ObjList(rule["exceptions"]);
        if (ex.Count > 0) s = Loc.Format("RuleText_Except", s, string.Join(" " + Loc.Get("RuleText_Or") + " ", ex.Select(InPhrase)));
        return s;
    }

    public static string OutcomeLabel(string outcome) => outcome switch
    {
        "done" => Loc.Get("RuleOutcome_done"),
        "simulated" => Loc.Get("RuleOutcome_simulated"),
        "skipped" => Loc.Get("RuleOutcome_skipped"),
        "failed" => Loc.Get("RuleOutcome_failed"),
        _ => outcome,
    };

    /// <summary>The condition needs the message body, so the rule may run a little later.</summary>
    public static bool NeedsBody(JsonObject c)
    {
        var kind = Str(c, "kind");
        if (kind == "text") return Str(c, "part") != "subject";
        if (kind != "header") return false;
        var name = Str(c, "name").Trim();
        if (name.Length == 0) name = "list-";
        return !Regex.IsMatch(name, "^(list-|auto-submitted|precedence|x-auto-response-suppress|authentication-results|from|to|cc|reply-to|subject|message-id)", RegexOptions.IgnoreCase);
    }

    // ───────────────────────────── JSON helpers ──

    public static string Str(JsonNode? o, string key) =>
        o is JsonObject obj && obj[key] is JsonValue v && v.TryGetValue<string>(out var s) ? s : "";

    public static bool Bool(JsonNode? o, string key, bool fallback) =>
        o is JsonObject obj && obj[key] is JsonValue v && v.TryGetValue<bool>(out var b) ? b : fallback;

    public static List<string> StrList(JsonNode? n) =>
        n is JsonArray a ? [.. a.Select(x => x is JsonValue v && v.TryGetValue<string>(out var s) ? s : null).Where(s => s is not null).Cast<string>()] : [];

    public static List<int> IntList(JsonNode? n) =>
        n is JsonArray a ? [.. a.Select(x => Num(x)).Where(x => x.HasValue).Select(x => (int)x!.Value)] : [];

    /// <summary>A number, whether parsed from JSON or set from code (int, long, double).</summary>
    public static double? Num(JsonNode? n)
    {
        if (n is not JsonValue v) return null;
        if (v.TryGetValue<double>(out var d)) return d;
        if (v.TryGetValue<int>(out var i)) return i;
        if (v.TryGetValue<long>(out var l)) return l;
        if (v.TryGetValue<float>(out var f)) return f;
        if (v.TryGetValue<decimal>(out var m)) return (double)m;
        return double.TryParse(v.ToJsonString(), System.Globalization.NumberStyles.Float, System.Globalization.CultureInfo.InvariantCulture, out d) ? d : null;
    }

    public static List<JsonObject> ObjList(JsonNode? n) =>
        n is JsonArray a ? [.. a.OfType<JsonObject>().Select(x => (JsonObject)x.DeepClone())] : [];
}
