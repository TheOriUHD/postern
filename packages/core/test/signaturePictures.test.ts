import { ApiClient } from "../src/api";
import { describe, expect, it } from "vitest";
import { FakeHub, signatureDisplaySizeFor } from "../src/fake";
import { apiFor } from "./helpers";

describe("signature pictures", () => {
  it("are shown at the size the Hub chooses: as large as kept, at most the box", () => {
    // A large logo: kept at 800 × 400 (2 × the box), shown at 400 × 200.
    expect(signatureDisplaySizeFor(2000, 1000, "picture")).toEqual({ width: 400, height: 200 });
    // A small picture keeps its own size.
    expect(signatureDisplaySizeFor(120, 40, "picture")).toEqual({ width: 120, height: 40 });
    // Handwriting fits 300 × 150.
    expect(signatureDisplaySizeFor(900, 200, "handwriting")).toEqual({ width: 300, height: 67 });
  });

  it("upload with their kind, and the demo Hub takes only PNG, JPEG and GIF", async () => {
    const hub = new FakeHub({ start: "signedIn" });
    const api = apiFor(hub);
    const png = new Blob([new Uint8Array([137, 80, 78, 71])], { type: "image/png" });
    const up = await api.uploads.create(png, { filename: "logo.png", signature: "picture" });
    expect(up.contentId).toBeTruthy();
    const webp = new Blob(["x"], { type: "image/webp" });
    await expect(api.uploads.create(webp, { filename: "logo.webp", signature: "picture" })).rejects.toMatchObject({ status: 400 });
  });

  it("load in the page only for the web app the Hub serves, signed in with its cookie", () => {
    expect(new ApiClient({ client: "web" }).pathsLoadInPage).toBe(true);
    expect(new ApiClient({ client: "web", baseUrl: "https://mail.example.com" }).pathsLoadInPage).toBe(false);
    expect(new ApiClient({ client: "web", auth: { kind: "bearer", token: "t" } }).pathsLoadInPage).toBe(false);
    expect(new ApiClient({ client: "web", transport: async () => new Response("{}") as never }).pathsLoadInPage).toBe(false);
  });
});

describe("several signatures per address (demo Hub)", () => {
  it("replaces the list on PATCH, derives the HTML for new mail and replies, and refuses an unknown choice", async () => {
    const hub = new FakeHub({ start: "signedIn" });
    const api = apiFor(hub);
    const work = (await api.identities.list()).identities.find((i) => i.id === "idn_work")!;
    expect(work.signatures).toHaveLength(2);
    const next = await api.identities.update("idn_work", {
      signatures: [
        { id: "sig_a", name: "A", html: "<p>A</p>" },
        { id: "sig_b", name: "", html: "<p>B</p>" },
      ],
      signatureNewId: "sig_b",
      signatureReplyId: "",
      signaturePlacement: "below",
    });
    expect(next).toMatchObject({ signatureHtml: "<p>B</p>", signatureReplyHtml: "", signaturePlacement: "below" });
    expect(next.signatures![1]!.name).toBe("Signature 2");
    await expect(api.identities.update("idn_work", { signatureNewId: "sig_gone" })).rejects.toMatchObject({ status: 400 });
  });

  it("prefills a reply with the reply signature, below the quote when set up so", async () => {
    const hub = new FakeHub({ start: "signedIn" });
    const api = apiFor(hub);
    const msg = [...hub.messages.values()].find((m) => m.mailboxId === hub.identities.get("idn_work")!.mailboxId)!;
    await api.identities.update("idn_work", { signaturePlacement: "below" });
    const pre = await api.compose.prefill({ mode: "reply", messageId: msg.id });
    expect(pre.identityId).toBe("idn_work");
    const html = pre.html ?? "";
    expect(html).toContain("<p>Jordan</p>");
    expect(html.indexOf("mc-quote")).toBeLessThan(html.lastIndexOf("data-mc-signature"));
  });
});
