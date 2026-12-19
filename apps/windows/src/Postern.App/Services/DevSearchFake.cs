using System.Net;
using System.Text;
using System.Text.Json.Nodes;

namespace Postern.App.Services;

/// <summary>
/// Debug only (--dev-fake-search): answers the search-depth endpoints a local dev Hub may not
/// have yet — /search/top, /search/server, saved searches (splits with placement "sidebar", kept in
/// memory), view "saved:&lt;id&gt;" and /attachments — from the dev Hub's own fake mail, so the
/// UI can be looked at and tested. Everything else goes to the engine unchanged. Release builds
/// never wrap the handler.
/// </summary>
internal static class DevSearchFake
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
        private static readonly List<JsonObject> Saved = [];
        private static int _next = 1;

        protected override async Task<HttpResponseMessage> SendAsync(HttpRequestMessage req, CancellationToken ct)
        {
            if (!DevOptions.FakeSearch || req.RequestUri is not { } uri) return await base.SendAsync(req, ct);
            var path = uri.AbsolutePath;
            var query = System.Web.HttpUtility.ParseQueryString(uri.Query);
            try
            {
                switch (path)
                {
                    case "/api/v1/search/top" when req.Method == HttpMethod.Get:
                    {
                        var page = await GetAsync(req, $"/api/v1/threads?view=search&limit=3&q={Esc(query["q"])}{Pass(query, "space", "mailbox")}", ct);
                        return Json(new JsonObject { ["threads"] = Take(page?["threads"], 3) });
                    }
                    case "/api/v1/search/server" when req.Method == HttpMethod.Post:
                    {
                        await Task.Delay(1500, ct);
                        var all = await GetAsync(req, "/api/v1/threads?view=all&limit=60", ct);
                        var threads = (all?["threads"] as JsonArray ?? []).Skip(40).Take(4);
                        var boxes = await GetAsync(req, "/api/v1/mailboxes", ct);
                        var ids = (boxes?["mailboxes"] as JsonArray ?? []).Select(m => (string?)m?["id"]).OfType<string>().ToList();
                        var status = new JsonArray();
                        for (var i = 0; i < ids.Count; i++)
                            status.Add(i == 0 ? new JsonObject { ["mailboxId"] = ids[i], ["status"] = "searched", ["matches"] = 4 }
                                : new JsonObject { ["mailboxId"] = ids[i], ["status"] = "unsupported" });
                        return Json(new JsonObject { ["threads"] = new JsonArray(threads.Select(t => t?.DeepClone()).ToArray()), ["mailboxes"] = status });
                    }
                    case "/api/v1/splits" when req.Method == HttpMethod.Get:
                    {
                        var real = await ForwardJsonAsync(req, ct) as JsonObject ?? [];
                        var list = real["splits"] as JsonArray ?? [];
                        foreach (var s in Saved) list.Add(s.DeepClone());
                        return Json(new JsonObject { ["splits"] = list.DeepClone() });
                    }
                    case "/api/v1/splits" when req.Method == HttpMethod.Post:
                    {
                        var body = JsonNode.Parse(await req.Content!.ReadAsStringAsync(ct)) as JsonObject ?? [];
                        if ((string?)body["placement"] != "sidebar") break;
                        var s = new JsonObject
                        {
                            ["id"] = "dev_saved_" + _next++, ["name"] = (string?)body["name"] ?? "", ["builtin"] = false, ["query"] = (string?)body["query"] ?? "",
                            ["enabled"] = true, ["sortOrder"] = 100 + Saved.Count, ["placement"] = "sidebar",
                        };
                        Saved.Add(s);
                        return Json(s.DeepClone());
                    }
                    case "/api/v1/counts" when req.Method == HttpMethod.Get:
                    {
                        var counts = await ForwardJsonAsync(req, ct) as JsonObject ?? [];
                        var splits = counts["splits"] as JsonObject ?? [];
                        foreach (var s in Saved.Where(s => (string?)s["placement"] == "sidebar"))
                        {
                            var unread = await GetAsync(req, $"/api/v1/threads?view=search&limit=200&q={Esc((string?)s["query"] + " is:unread")}", ct);
                            splits[(string)s["id"]!] = new JsonObject { ["total"] = 0, ["unread"] = (unread?["threads"] as JsonArray)?.Count ?? 0 };
                        }
                        counts["splits"] = splits.DeepClone();
                        return Json(counts);
                    }
                    case "/api/v1/threads" when req.Method == HttpMethod.Get && (query["view"] ?? "").StartsWith("saved:", StringComparison.Ordinal):
                    {
                        var s = Saved.FirstOrDefault(x => (string?)x["id"] == query["view"]![6..]);
                        if (s is null) return Error(HttpStatusCode.NotFound, "not_found");
                        return Json(await GetAsync(req, $"/api/v1/threads?view=search&q={Esc((string?)s["query"])}{Pass(query, "cursor", "limit")}", ct) ?? new JsonObject());
                    }
                    case "/api/v1/attachments" when req.Method == HttpMethod.Get:
                        return Json(await AttachmentsAsync(req, query, ct));
                }
                if (path.StartsWith("/api/v1/splits/dev_saved_", StringComparison.Ordinal))
                {
                    var id = path["/api/v1/splits/".Length..];
                    var s = Saved.FirstOrDefault(x => (string?)x["id"] == id);
                    if (s is null) return Error(HttpStatusCode.NotFound, "not_found");
                    if (req.Method == HttpMethod.Delete)
                    {
                        Saved.Remove(s);
                        return new HttpResponseMessage(HttpStatusCode.NoContent);
                    }
                    var change = JsonNode.Parse(await req.Content!.ReadAsStringAsync(ct)) as JsonObject ?? [];
                    foreach (var (k, v) in change) s[k] = v?.DeepClone();
                    return Json(s.DeepClone());
                }
            }
            catch (System.Text.Json.JsonException)
            {
                // Not JSON: let the engine answer.
            }
            return await base.SendAsync(req, ct);
        }

        /// <summary>Files of the newest conversations with attachments, as GET /attachments would list them.</summary>
        private async Task<JsonObject> AttachmentsAsync(HttpRequestMessage req, System.Collections.Specialized.NameValueCollection query, CancellationToken ct)
        {
            var q = "has:attachment" + (query["from"] is { Length: > 0 } from ? " from:" + from : "");
            var page = await GetAsync(req, $"/api/v1/threads?view=search&limit=15&q={Esc(q)}", ct);
            var items = new JsonArray();
            var kind = query["kind"];
            var name = query["q"];
            foreach (var t in (page?["threads"] as JsonArray ?? []).OfType<JsonObject>())
            {
                var detail = await GetAsync(req, "/api/v1/threads/" + Uri.EscapeDataString((string?)t["id"] ?? ""), ct);
                foreach (var m in (detail?["messages"] as JsonArray ?? []).OfType<JsonObject>())
                    foreach (var a in (m["attachments"] as JsonArray ?? []).OfType<JsonObject>())
                    {
                        if ((bool?)a["inline"] == true) continue;
                        var fn = (string?)a["filename"] ?? "";
                        var k = KindOf((string?)a["contentType"] ?? "", fn);
                        if (kind is { Length: > 0 } && kind != "all" && kind != k) continue;
                        if (name is { Length: > 0 } && !fn.Contains(name, StringComparison.OrdinalIgnoreCase)) continue;
                        var item = (JsonObject)a.DeepClone();
                        item["kind"] = k;
                        item["messageId"] = m["id"]?.DeepClone();
                        item["threadId"] = t["id"]?.DeepClone();
                        item["mailboxId"] = m["mailboxId"]?.DeepClone();
                        item["from"] = m["from"]?.DeepClone();
                        item["subject"] = m["subject"]?.DeepClone() ?? t["subject"]?.DeepClone();
                        item["date"] = m["date"]?.DeepClone() ?? t["lastMessageAt"]?.DeepClone();
                        items.Add(item);
                    }
            }
            return new JsonObject { ["attachments"] = items, ["nextCursor"] = null };
        }

        private static string KindOf(string type, string name)
        {
            var ext = Path.GetExtension(name).ToLowerInvariant();
            if (type.StartsWith("image/", StringComparison.OrdinalIgnoreCase)) return "image";
            if (type.Contains("pdf", StringComparison.OrdinalIgnoreCase) || ext == ".pdf") return "pdf";
            if (ext is ".doc" or ".docx" or ".odt" or ".rtf" or ".txt") return "document";
            if (ext is ".xls" or ".xlsx" or ".ods" or ".csv") return "spreadsheet";
            if (ext is ".ppt" or ".pptx" or ".odp" or ".key") return "presentation";
            if (ext is ".zip" or ".7z" or ".rar" or ".gz" or ".tar") return "archive";
            return "other";
        }

        private async Task<JsonNode?> GetAsync(HttpRequestMessage like, string pathAndQuery, CancellationToken ct)
        {
            using var r = new HttpRequestMessage(HttpMethod.Get, new Uri(like.RequestUri!, pathAndQuery));
            r.Headers.Authorization = like.Headers.Authorization;
            foreach (var h in like.Headers.Where(h => h.Key.StartsWith("X-MC-", StringComparison.OrdinalIgnoreCase))) r.Headers.TryAddWithoutValidation(h.Key, h.Value);
            using var res = await base.SendAsync(r, ct);
            if (!res.IsSuccessStatusCode) return null;
            return JsonNode.Parse(await res.Content.ReadAsStringAsync(ct));
        }

        private async Task<JsonNode?> ForwardJsonAsync(HttpRequestMessage req, CancellationToken ct)
        {
            using var res = await base.SendAsync(req, ct);
            return res.IsSuccessStatusCode ? JsonNode.Parse(await res.Content.ReadAsStringAsync(ct)) : null;
        }

        private static JsonArray Take(JsonNode? a, int n) => new((a as JsonArray ?? []).Take(n).Select(x => x?.DeepClone()).ToArray());

        private static string Esc(string? v) => Uri.EscapeDataString(v ?? "");

        private static string Pass(System.Collections.Specialized.NameValueCollection q, params string[] keys) =>
            string.Concat(keys.Where(k => !string.IsNullOrEmpty(q[k])).Select(k => "&" + k + "=" + Esc(q[k])));

        private static HttpResponseMessage Json(JsonNode node) =>
            new(HttpStatusCode.OK) { Content = new StringContent(node.ToJsonString(), Encoding.UTF8, "application/json") };

        private static HttpResponseMessage Error(HttpStatusCode status, string code) =>
            new(status) { Content = new StringContent(new JsonObject { ["error"] = new JsonObject { ["code"] = code, ["message"] = code } }.ToJsonString(), Encoding.UTF8, "application/json") };
    }
#endif
}
