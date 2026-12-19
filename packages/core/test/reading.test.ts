import { describe, expect, it } from "vitest";
import { chunkRanges, importFormatOf, planImport, receivedFrom, runImport, type ImportProgress } from "../src/importer";
import { ApiError } from "../src/api";
import { crc32, uniqueNames, zipStore } from "../src/fake/zip";
import { hostParts, linkHost, linkMismatch, registrableDomain, shownDomain } from "../src/util/links";
import { splitTextQuote, textQuoteLine } from "../src/util/quote";
import { apiFor, setup } from "./helpers";
import { FakeHub } from "../src/fake";

describe("link hosts", () => {
  it("reads the host like the Hub: lower case, punycode, port only when not default", () => {
    expect(linkHost("https://Login.PayPal.com/x?y=1")).toBe("login.paypal.com");
    expect(linkHost("https://bücher.de/")).toBe("xn--bcher-kva.de");
    expect(linkHost("http://example.com:8080/a")).toBe("example.com:8080");
    expect(linkHost("https://example.com:443/a")).toBe("example.com");
    expect(linkHost("mailto:a@b.de")).toBeNull();
    expect(linkHost("javascript:alert(1)")).toBeNull();
  });

  it("finds the registrable domain", () => {
    expect(registrableDomain("mail.google.com")).toBe("google.com");
    expect(registrableDomain("news.email.amazon.co.uk")).toBe("amazon.co.uk");
    expect(registrableDomain("login.paypal.com.evil.de")).toBe("evil.de");
    expect(registrableDomain("someone.github.io")).toBe("someone.github.io");
    expect(registrableDomain("192.168.1.10")).toBe("192.168.1.10");
    expect(registrableDomain("example.com:8080")).toBe("example.com");
  });

  it("splits a host so the registrable domain can be bold", () => {
    expect(hostParts("login.paypal.com.evil.de")).toEqual({ sub: "login.paypal.com.", domain: "evil.de", port: "" });
    expect(hostParts("example.com:8080")).toEqual({ sub: "", domain: "example.com", port: ":8080" });
  });

  it("recognises link text that shows a domain", () => {
    expect(shownDomain("paypal.com")).toBe("paypal.com");
    expect(shownDomain("https://bank.de/login")).toBe("bank.de");
    expect(shownDomain("www.x.de")).toBe("x.de");
    expect(shownDomain("Click here")).toBeNull();
    expect(shownDomain("v2.0")).toBeNull();
    expect(shownDomain("ana@example.com")).toBeNull();
  });

  it("flags text that shows another registrable domain than the link opens", () => {
    expect(linkMismatch("https://harb0r-bank-alerts.com/login", "https://harborbank.com/verify")).toBe("harborbank.com");
    expect(linkMismatch("https://www.paypal.com/signin", "paypal.com")).toBeNull();
    expect(linkMismatch("https://click.mailer.example.com/x", "Read more")).toBeNull();
  });
});

describe("quoted history in text bodies", () => {
  it("finds English and German reply headers", () => {
    expect(textQuoteLine("Thanks!\n\nOn Tue, 3 Dec 2026, Ana wrote:\n> hi")).toBe(2);
    expect(textQuoteLine("Danke!\n\nAm 17.12.2026 um 16:42 schrieb Jordan Ellis <j@x.de>:\n> Hallo")).toBe(2);
    expect(textQuoteLine("Ok\n\n-----Original Message-----\nFrom: a\nSent: b")).toBe(2);
    expect(textQuoteLine("Ok\n\nVon: Lena\nGesendet: Montag\nBetreff: x")).toBe(2);
  });

  it("finds a trailing run of quoted lines", () => {
    expect(textQuoteLine("Sounds good.\n> earlier\n> text\n")).toBe(1);
    // Interleaved replies are not history.
    expect(textQuoteLine("> question\nanswer\n> question 2\nanswer 2")).toBeNull();
  });

  it("does not fold everything or ordinary text", () => {
    expect(textQuoteLine("On Tue, Ana wrote:\n> only the quote")).toBeNull();
    expect(textQuoteLine("Just a note.\nFrom: here to there")).toBeNull();
  });

  it("splits at the Hub's line first", () => {
    expect(splitTextQuote("a\nb\nc\nd", 2)).toEqual({ main: "a\nb", quote: "c\nd" });
    expect(splitTextQuote("a\n\nOn x wrote:\n> q").quote).toBe("On x wrote:\n> q");
    expect(splitTextQuote("no quote").quote).toBe("");
  });
});

describe("import upload", () => {
  it("plans one job per mbox and one for all .eml files", () => {
    const f = (name: string) => ({ name, size: 1, slice: () => new Blob(["x"]) });
    const plan = planImport([f("a.eml"), f("Inbox.mbox"), f("b.EML"), f("Archive")]);
    expect(plan.map((p) => [p.format, p.files.map((x) => x.name)])).toEqual([
      ["mbox", ["Inbox.mbox"]],
      ["mbox", ["Archive"]],
      ["eml", ["a.eml", "b.EML"]],
    ]);
    expect(importFormatOf("x.pst")).toBe("pst");
  });

  it("cuts files into chunks", () => {
    expect(chunkRanges(10, 4)).toEqual([
      [0, 4],
      [4, 8],
      [8, 10],
    ]);
    expect(chunkRanges(10, 4, 8)).toEqual([[8, 10]]);
    expect(chunkRanges(0, 4)).toEqual([]);
  });

  it("reads the offset from a 409", () => {
    expect(receivedFrom(new ApiError(409, "conflict", "x", { received: 12 }))).toBe(12);
    expect(receivedFrom(new ApiError(500, "internal", "x"))).toBeNull();
  });

  it("uploads an mbox in chunks and waits for the Hub to store it", async () => {
    const hub = new FakeHub({ start: "signedIn" });
    const api = apiFor(hub);
    const folder = [...hub.folders.values()].find((f) => f.role === "archive")!;
    const mbox = Array.from({ length: 7 }, (_, i) => `From a@b.de Mon Jan 1 00:00:00 2026\nSubject: ${i}\n\nBody ${i}\n`).join("\n");
    const file = new File([mbox], "Old.mbox");
    const seen: ImportProgress[] = [];
    const result = await runImport(api, { folderId: folder.id, files: [file], chunkBytes: 64, pollMs: 1, onProgress: (p) => seen.push(p) });
    expect(result).toEqual({ imported: 6, failed: 1, errors: [], skipped: [] });
    const puts = hub.requests.filter((r) => r.method === "PUT" && r.path.endsWith("/data"));
    expect(puts.length).toBe(Math.ceil(file.size / 64));
    expect(seen.at(-1)).toMatchObject({ phase: "done", sent: file.size, imported: 6, failed: 1, total: 7 });
  });

  it("resumes at the Hub's offset when a chunk is already there", async () => {
    const hub = new FakeHub({ start: "signedIn" });
    const api = apiFor(hub);
    const folder = [...hub.folders.values()].find((f) => f.role === "archive")!;
    const file = new File(["From x\n\nhi\n".repeat(20)], "a.mbox");
    // The first chunk's answer gets lost: the client sends it again and the Hub answers 409.
    const real = api.imports.data;
    let lost = false;
    api.imports.data = async (id, offset, chunk, signal) => {
      const r = await real(id, offset, chunk, signal);
      if (!lost && offset === 0) {
        lost = true;
        return real(id, 0, chunk, signal);
      }
      return r;
    };
    const result = await runImport(api, { folderId: folder.id, files: [file], chunkBytes: 50, pollMs: 1 });
    expect(result.imported + result.failed).toBe(20);
  });

  it("sends .eml files one by one", async () => {
    const { hub, api } = setup();
    const folder = [...hub.folders.values()].find((f) => f.role === "inbox")!;
    const files = [new File(["Subject: a\n\nx"], "a.eml"), new File(["Subject: b\n\ny"], "b.eml")];
    const result = await runImport(api, { folderId: folder.id, files, pollMs: 1 });
    expect(result.imported).toBe(2);
    expect(hub.requests.filter((r) => r.path.endsWith("/files")).length).toBe(2);
  });

  it("cancels the job when stopped", async () => {
    const hub = new FakeHub({ start: "signedIn" });
    const api = apiFor(hub);
    const folder = [...hub.folders.values()].find((f) => f.role === "archive")!;
    const ctrl = new AbortController();
    const file = new File(["From x\n\nhi\n".repeat(50)], "a.mbox");
    const run = runImport(api, { folderId: folder.id, files: [file], chunkBytes: 40, onProgress: (p) => p.sent > 100 && ctrl.abort(), signal: ctrl.signal });
    await expect(run).rejects.toThrow();
    expect([...hub.importJobs.values()][0]!.job.state).toBe("cancelled");
  });
});

describe("demo reading depth", () => {
  it("marks links, quotes and signatures like the Hub", async () => {
    const { hub, api } = setup();
    const lena = [...hub.messages.values()].find((m) => m.subject === "Re: Projektplan Januar")!;
    const body = await api.messages.body(lena.id);
    expect(body.html).toContain('data-quote=""');
    expect(body.html).toContain('data-host="portal-login.secure-check.net" data-mismatch="portal.northwind.studio"');
    expect(body.html).toContain('data-host="northwind.studio"');
    expect(body.quoteLine).toBe(9);
    expect(body.signature?.status).toBe("valid");
    const text = await api.messages.textBody(lena.id);
    expect(text.html).toBeUndefined();
    expect(text.text).toContain("Am 17.12.2026");
    const headers = await api.messages.headers(lena.id);
    expect(headers.origin.spf).toBe("pass");
  });

  it("opens attached messages, nested ones too, and zips attachments", async () => {
    const { hub, api } = setup();
    const fwd = [...hub.messages.values()].find((m) => m.subject.startsWith("Fwd: Freight offer"))!;
    const eml = fwd.attachments.find((a) => a.message)!;
    const inner = await api.attachments.message(eml.id);
    expect(inner.subject).toContain("Rotterdam");
    const nested = inner.attachments.find((a) => a.message)!;
    expect((await api.attachments.message(nested.id)).subject).toBe("Quote 2026-114");
    const zip = await api.messages.attachmentsZip(fwd.id);
    expect(zip.type).toBe("application/zip");
  });

  it("translates only with an AI provider set up", async () => {
    const { hub, api } = setup();
    const lena = [...hub.messages.values()].find((m) => m.subject === "Re: Projektplan Januar")!;
    await expect(api.ai.translate(lena.id, "en")).rejects.toThrow();
    hub.aiConfig = { ...hub.aiConfig, hasKey: true };
    const r = await api.ai.translate(lena.id, "en");
    expect(r.sourceLanguage).toBe("de");
    expect(r.text).toContain("Hello Jordan");
  });

  it("exports a folder through a signed link", async () => {
    const { hub, api } = setup();
    const inbox = [...hub.folders.values()].find((f) => f.role === "inbox")!;
    const { url } = await api.folders.export(inbox.id);
    expect(url).toMatch(/^\/api\/v1\//);
    const res = await api.raw("GET", url);
    expect(await res.text()).toMatch(/^From /);
  });
});

describe("zip", () => {
  it("names duplicates like the Hub", () => {
    expect(uniqueNames(["a.pdf", "a.pdf", "b", "A.pdf"])).toEqual(["a.pdf", "a (2).pdf", "b", "A (3).pdf"]);
  });

  it("writes a valid stored zip", () => {
    expect(crc32(new TextEncoder().encode("hello"))).toBe(0x3610a686);
    const zip = zipStore([{ name: "a.txt", data: new TextEncoder().encode("hi") }]);
    const v = new DataView(zip.buffer);
    expect(v.getUint32(0, true)).toBe(0x04034b50);
    expect(v.getUint32(zip.length - 22, true)).toBe(0x06054b50);
  });
});
