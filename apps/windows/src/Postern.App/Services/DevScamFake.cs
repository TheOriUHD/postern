using System.Net;
using System.Text;
using System.Text.Json.Nodes;

namespace Postern.App.Services;

/// <summary>
/// Debug only (--dev-fake-scam): what a Hub with "scamCheck", "aiScreening" and "listColumns" would
/// answer, laid over a local dev Hub's fake mail. Mail from the sample addresses below gets a risk,
/// warnings and an AI check; thread.markSafe, the new account settings and the AI endpoints are kept
/// here in memory. Release builds never wrap the handler.
/// </summary>
internal static class DevScamFake
{
    public static HttpMessageHandler Wrap(HttpMessageHandler inner)
    {
#if DEBUG
        return new Handler(inner);
#else
        return inner;
#endif
    }

#if DEBUG
    private sealed class Handler(HttpMessageHandler inner) : DelegatingHandler(inner)
    {
        private static readonly HashSet<string> Safe = [];
        private static readonly HashSet<string> Checked = [];
        private static JsonObject? _settings;

        private static bool German => Postern.Core.Localization.Loc.Get("MailRisk_WordSuspicious") != "Suspicious";

        private static JsonObject Settings => _settings ??= new JsonObject { ["listLayout"] = DevOptions.FakeScam, ["aiScreening"] = "off", ["aiEnabled"] = true };

        private sealed record Sample(string Risk, string Verdict, int Score, string En, string De, params (string Kind, string En, string De)[] Warnings);

        private static Sample? Of(string? email) => email switch
        {
            "service@dhl.paket-status.x7kqz2.top" => new("dangerous", "dangerous", 94,
                "The text pushes you to pay a fee through a link that has nothing to do with DHL.",
                "Der Text drängt zu einer Gebühr über einen Link, der nichts mit DHL zu tun hat.",
                ("brand_impersonation", "The sender calls itself DHL, but the address isn't DHL's.", "Der Absender nennt sich DHL, die Adresse gehört aber nicht DHL."),
                ("suspicious_domain", "The domain x7kqz2.top looks made up.", "Die Domain x7kqz2.top sieht erfunden aus."),
                ("suspicious_link", "A link leads to an address that imitates DHL.", "Ein Link führt zu einer Adresse, die DHL nachahmt."),
                ("first_time_sender", "You have never had mail from this address.", "Von dieser Adresse hattest du noch nie Post.")),
            "hinweis@paypa1-sicherheit.xyz" => new("suspicious", "suspicious", 61,
                "It asks you to confirm your account through a link.", "Die Mail fordert dazu auf, das Konto über einen Link zu bestätigen.",
                ("lookalike_domain", "paypa1-sicherheit.xyz looks like paypal.com, but isn't.", "paypa1-sicherheit.xyz sieht aus wie paypal.com, ist es aber nicht.")),
            "nina@weber-design.example" => new("", "legit", 4, "", ""),
            _ => null,
        };

        private static string? SenderDomain(string? email)
        {
            var at = email?.LastIndexOf('@') ?? -1;
            if (at < 0) return null;
            var labels = email![(at + 1)..].Split('.');
            return string.Join('.', labels.TakeLast(2));
        }

        protected override async Task<HttpResponseMessage> SendAsync(HttpRequestMessage req, CancellationToken ct)
        {
            if (DevOptions.FakeScam is null || req.RequestUri is not { } uri) return await base.SendAsync(req, ct);
            var path = uri.AbsolutePath;
            if (path == "/api/v1/ai/config")
                return Json(new JsonObject { ["provider"] = "openai-compatible", ["baseUrl"] = "https://api.openai.com", ["model"] = "gpt-4o-mini", ["hasKey"] = true });
            if (path == "/api/v1/ai/check" && req.Method == HttpMethod.Post)
            {
                await Task.Delay(800, ct);
                var id = (string?)JsonNode.Parse(await req.Content!.ReadAsStringAsync(ct))?["messageId"] ?? "";
                Checked.Add(id);
                return Json(Check("legit", 7, ""));
            }
            if (path == "/api/v1/commands" && req.Method == HttpMethod.Post) return await CommandsAsync(req, ct);
            if (path == "/api/v1/settings" && req.Method == HttpMethod.Patch)
            {
                var body = JsonNode.Parse(await req.Content!.ReadAsStringAsync(ct)) as JsonObject ?? [];
                if (body["account"] is JsonObject account)
                    foreach (var key in new[] { "listLayout", "listColumns", "aiScreening" })
                        if (account.ContainsKey(key))
                        {
                            Settings[key] = account[key]?.DeepClone();
                            account.Remove(key);
                        }
                req.Content = new StringContent(body.ToJsonString(), Encoding.UTF8, "application/json");
            }
            var response = await base.SendAsync(req, ct);
            var isThreads = path == "/api/v1/threads" && req.Method == HttpMethod.Get;
            var isThread = path.StartsWith("/api/v1/threads/", StringComparison.Ordinal) && path.LastIndexOf('/') == "/api/v1/threads".Length && req.Method == HttpMethod.Get;
            var isSettings = path == "/api/v1/settings";
            if (!response.IsSuccessStatusCode || !(isThreads || isThread || isSettings)) return response;
            if (JsonNode.Parse(await response.Content.ReadAsStringAsync(ct)) is not JsonObject json) return response;
            if (isSettings && json["account"] is JsonObject a)
                foreach (var (k, v) in Settings) a[k] = v?.DeepClone();
            if (isThreads)
            {
                var sent = uri.Query.Contains("view=sent", StringComparison.Ordinal);
                foreach (var t in (json["threads"] as JsonArray ?? []).OfType<JsonObject>())
                {
                    Decorate(t);
                    // A Hub without "sentTo" yet: sample recipients for the Sent view.
                    if (sent && t["sentTo"] is null)
                        t["sentTo"] = new JsonArray(new JsonObject { ["name"] = "Nina Weber", ["email"] = "nina@weber-design.example" },
                            new JsonObject { ["name"] = "Sam Chen", ["email"] = "sam.chen@work.test" });
                }
            }
            if (isThread)
            {
                if (json["thread"] is JsonObject thread) Decorate(thread);
                foreach (var m in (json["messages"] as JsonArray ?? []).OfType<JsonObject>()) DecorateMessage(m);
            }
            return Json(json);
        }

        private static void Decorate(JsonObject thread)
        {
            var s = Of((string?)thread["lastFrom"]?["email"]);
            if (s is { Risk.Length: > 0 } && !Safe.Contains((string?)thread["id"] ?? "")) thread["risk"] = s.Risk;
        }

        private static JsonObject Check(string verdict, int score, string reason) =>
            new() { ["verdict"] = verdict, ["score"] = score, ["reason"] = reason, ["checkedAt"] = DateTime.UtcNow.ToString("O") };

        private static void DecorateMessage(JsonObject m)
        {
            var email = (string?)m["from"]?["email"];
            m["senderDomain"] = SenderDomain(email);
            var id = (string?)m["id"] ?? "";
            if (Of(email) is not { } s)
            {
                if (Checked.Contains(id)) m["aiCheck"] = Check("legit", 7, "");
                return;
            }
            var safe = Safe.Contains((string?)m["threadId"] ?? "");
            // "Check with AI" on the harmless sample gives a new score, so the line is seen to change.
            m["aiCheck"] = s.Risk.Length == 0 && Checked.Contains(id) ? Check("legit", 7, "") : Check(s.Verdict, s.Score, German ? s.De : s.En);
            m["markedSafe"] = safe;
            if (s.Risk.Length > 0 && !safe) m["risk"] = s.Risk;
            m["warnings"] = new JsonArray(s.Warnings.Select(w => (JsonNode)new JsonObject { ["kind"] = w.Kind, ["message"] = German ? w.De : w.En }).ToArray());
        }

        private async Task<HttpResponseMessage> CommandsAsync(HttpRequestMessage req, CancellationToken ct)
        {
            var body = JsonNode.Parse(await req.Content!.ReadAsStringAsync(ct)) as JsonObject ?? [];
            var commands = body["commands"] as JsonArray ?? [];
            var mine = commands.OfType<JsonObject>().Where(c => (string?)c["type"] == "thread.markSafe").ToList();
            foreach (var c in mine)
            {
                foreach (var id in (c["threadIds"] as JsonArray ?? []).Select(x => (string?)x).OfType<string>())
                    if ((bool?)c["safe"] == false) Safe.Remove(id);
                    else Safe.Add(id);
                commands.Remove(c);
            }
            if (mine.Count > 0 && commands.Count == 0)
                return Json(new JsonObject { ["results"] = new JsonArray(mine.Select(c => (JsonNode)new JsonObject { ["id"] = (string?)c["id"], ["ok"] = true }).ToArray()), ["cursor"] = 0 });
            req.Content = new StringContent(body.ToJsonString(), Encoding.UTF8, "application/json");
            return await base.SendAsync(req, ct);
        }

        private static HttpResponseMessage Json(JsonNode node) =>
            new(HttpStatusCode.OK) { Content = new StringContent(node.ToJsonString(), Encoding.UTF8, "application/json") };
    }
#endif
}
