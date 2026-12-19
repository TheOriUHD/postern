// @vitest-environment jsdom
import { readdirSync, readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { Editor } from "@tiptap/core";
import { afterEach, describe, expect, it } from "vitest";
import { canonicalColor, canonicalFontSize, hasFormatting, normalizeComposeHtml, toComposeHtml, toPlainText } from "./composeHtml";
import { clearFormatting, composeExtensions, indent } from "./composeExtensions";

const FIXTURES = join(dirname(fileURLToPath(import.meta.url)), "../../../../../tests/compose-html");

/** COMPOSE-HTML.md §8: only for comparing. */
function canonical(html: string): string {
  const doc = new DOMParser().parseFromString(`<body>${html}</body>`, "text/html");
  const walk = (node: Node, inPre: boolean): string => {
    if (node.nodeType === 3) {
      const text = (node.textContent ?? "").replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/\u00a0/g, "&nbsp;");
      return text;
    }
    if (node.nodeType !== 1) return "";
    const el = node as Element;
    let tag = el.tagName.toLowerCase();
    if (tag === "strong") tag = "b";
    if (tag === "em") tag = "i";
    const attrs = [...el.attributes]
      .map((a) => {
        let v = a.value;
        if (a.name === "style")
          v = v
            .split(";")
            .map((d) => d.trim())
            .filter(Boolean)
            .map((d) => {
              const i = d.indexOf(":");
              return `${d.slice(0, i).trim().toLowerCase()}:${d.slice(i + 1).trim().replace(/,\s+/g, ",")}`;
            })
            .join(";");
        return [a.name, v] as const;
      })
      .sort((a, b) => a[0].localeCompare(b[0]))
      .map(([n, v]) => ` ${n}="${v.replace(/&/g, "&amp;").replace(/"/g, "&quot;")}"`)
      .join("");
    const pre = inPre || tag === "pre";
    const kids = [...el.childNodes];
    let inner = "";
    for (let i = 0; i < kids.length; i++) {
      const k = kids[i]!;
      // Whitespace with a line break between two tags goes (outside <pre>).
      if (!pre && k.nodeType === 3 && /^\s*$/.test(k.textContent ?? "") && /\n/.test(k.textContent ?? "")) continue;
      inner += walk(k, pre);
    }
    if (tag === "p" && inner === "") inner = "<br>";
    if (["br", "hr", "img"].includes(tag)) return `<${tag}${attrs}>`;
    return `<${tag}${attrs}>${inner}</${tag}>`;
  };
  return [...doc.body.childNodes]
    .filter((n) => !(n.nodeType === 3 && /^\s*$/.test(n.textContent ?? "") && /\n/.test(n.textContent ?? "")))
    .map((n) => walk(n, false))
    .join("")
    .trim();
}

const editors: Editor[] = [];
afterEach(() => {
  while (editors.length) editors.pop()!.destroy();
});

function editorWith(html: string): Editor {
  const ed = new Editor({ extensions: composeExtensions(), content: normalizeComposeHtml(html) });
  editors.push(ed);
  return ed;
}

const roundTrip = (html: string) => toComposeHtml(editorWith(html).getJSON());

const pairs = readdirSync(FIXTURES)
  .filter((f) => f.endsWith(".in.html"))
  .map((f) => f.replace(/\.in\.html$/, ""))
  .sort();

describe("compose HTML fixtures (tests/compose-html)", () => {
  it("has fixtures", () => expect(pairs.length).toBeGreaterThan(5));
  for (const name of pairs) {
    const input = readFileSync(join(FIXTURES, `${name}.in.html`), "utf8");
    const output = readFileSync(join(FIXTURES, `${name}.out.html`), "utf8");
    it(`${name}: in → out`, () => {
      expect(canonical(roundTrip(input))).toBe(canonical(output));
    });
    it(`${name}: out is idempotent`, () => {
      expect(canonical(roundTrip(output))).toBe(canonical(output));
    });
  }
});

describe("compose HTML values", () => {
  it("canonicalizes colours and sizes", () => {
    expect(canonicalColor("rgb(192, 0, 0)")).toBe("#c00000");
    expect(canonicalColor("#FF0")).toBe("#ffff00");
    expect(canonicalColor("Red")).toBe("#ff0000");
    expect(canonicalColor("transparent")).toBeNull();
    expect(canonicalFontSize("18pt")).toBe(24);
    expect(canonicalFontSize("13.5px")).toBe(14);
  });

  it("writes typed double spaces and tabs so they survive", () => {
    const ed = editorWith("<p>x</p>");
    ed.commands.setContent({ type: "doc", content: [{ type: "paragraph", content: [{ type: "text", text: "a  b\tc" }] }] });
    expect(toComposeHtml(ed.getJSON())).toBe("<p>a &nbsp;b&nbsp;&nbsp;&nbsp;&nbsp;c</p>");
  });

  it("drops links with other schemes but keeps their text", () => {
    expect(roundTrip('<p><a href="javascript:alert(1)">x</a></p>')).toBe("<p>x</p>");
  });

  it("reads Gmail's nested indents and padding as levels", () => {
    expect(roundTrip('<blockquote style="margin:0 0 0 40px;border:none;padding:0"><blockquote style="margin:0 0 0 40px;border:none;padding:0">Two</blockquote></blockquote><p style="padding-left:40px">One</p>')).toBe(
      '<p style="margin-left:80px">Two</p><p style="margin-left:40px">One</p>',
    );
  });

  it("keeps a quote's cite marker", () => {
    expect(roundTrip('<blockquote type="cite"><p>q</p></blockquote>')).toBe('<blockquote type="cite"><p>q</p></blockquote>');
  });

  it("matches fonts on the whole stack first, then the first family", () => {
    expect(roundTrip('<p><span style="font-family:Arial, Helvetica, sans-serif">a</span> <span style="font-family:Arial">b</span> <span style="font-family:georgia">c</span></p>')).toBe(
      '<p><span style="font-family:Arial, Helvetica, sans-serif">a</span> <span style="font-family:Arial, sans-serif">b</span> <span style="font-family:Georgia, serif">c</span></p>',
    );
  });
});

describe("toolbar commands", () => {
  it("colour, highlight, font and size write one span in the spec's order", () => {
    const ed = editorWith("<p>Hello</p>");
    ed.chain().selectAll().setColor("rgb(0, 112, 192)").setBackgroundColor("#FFFF00").setFontFamily("Verdana, Geneva, sans-serif").setFontSize("24px").toggleBold().run();
    expect(toComposeHtml(ed.getJSON())).toBe('<p><span style="font-family:Verdana, Geneva, sans-serif;font-size:24px;color:#0070c0;background-color:#ffff00"><b>Hello</b></span></p>');
  });

  it("alignment, indent, headings", () => {
    const ed = editorWith("<p>Hello</p>");
    ed.commands.setTextSelection(2);
    ed.commands.setTextAlign("center");
    indent(ed, 1);
    indent(ed, 1);
    expect(toComposeHtml(ed.getJSON())).toBe('<p style="text-align:center;margin-left:80px">Hello</p>');
    indent(ed, -1);
    ed.commands.toggleHeading({ level: 2 });
    expect(toComposeHtml(ed.getJSON())).toBe('<h2 style="text-align:center;margin-left:40px">Hello</h2>');
  });

  it("inserts a table and writes it bare", () => {
    const ed = editorWith("<p>x</p>");
    ed.commands.setTextSelection(3);
    ed.commands.insertTable({ rows: 2, cols: 2, withHeaderRow: false });
    expect(toComposeHtml(ed.getJSON())).toBe("<p>x</p><table><tbody><tr><td></td><td></td></tr><tr><td></td><td></td></tr></tbody></table>");
  });

  it("clear formatting", () => {
    const ed = editorWith('<h2 style="text-align:center"><b><span style="color:#ff0000">Hi</span></b></h2>');
    ed.commands.selectAll();
    clearFormatting(ed);
    expect(toComposeHtml(ed.getJSON())).toBe("<p>Hi</p>");
  });

  it("subscript, superscript, code block, rule", () => {
    const ed = editorWith("<p>H2O</p>");
    ed.chain().setTextSelection({ from: 2, to: 3 }).toggleSubscript().run();
    expect(toComposeHtml(ed.getJSON())).toBe("<p>H<sub>2</sub>O</p>");
    ed.chain().setTextSelection(2).setCodeBlock().run();
    ed.chain().setTextSelection(ed.state.doc.content.size).setHorizontalRule().run();
    expect(toComposeHtml(ed.getJSON())).toBe("<pre>H2O</pre><hr><p><br></p>");
  });
});

describe("plain text", () => {
  it("turns the text into lines", () => {
    const ed = editorWith('<p>Hi <b>there</b></p><ul><li>one<ul><li>two</li></ul></li></ul><blockquote><p>q</p></blockquote><p><a href="https://x.example">site</a></p>');
    expect(toPlainText(ed.getJSON())).toBe("Hi there\n- one\n  - two\n> q\nsite <https://x.example>");
    expect(hasFormatting(ed.getJSON())).toBe(true);
    expect(hasFormatting(editorWith("<p>just text</p>").getJSON())).toBe(false);
  });
});

describe("plain-text drafts", () => {
  it("splits and joins the Hub's plain layout", async () => {
    const { joinPlainDraft, splitPlainDraft } = await import("@postern/core");
    const text = "Hi Bob\n\n-- \nAlice\nACME\n\nOn Mon, 2 Jan 2026 at 10:00, Bob <bob@example.com> wrote:\n> Hello\n>\n> > older";
    const parts = splitPlainDraft(text, { reply: true });
    expect(parts).toEqual({ body: "Hi Bob", signature: "-- \nAlice\nACME", quote: "On Mon, 2 Jan 2026 at 10:00, Bob <bob@example.com> wrote:\n> Hello\n>\n> > older" });
    expect(joinPlainDraft(parts)).toBe(text);
  });

  it("turns the quoted original into plain text and back", async () => {
    const { plainQuoteToRich, richQuoteToPlain } = await import("./session");
    const rich = '<div class="mc-quote">\n<div class="mc-attribution">On Mon, Bob wrote:</div>\n<blockquote type="cite" style="margin:0 0 0 .8ex;border-left:1px solid #ccc;padding-left:1ex">\n<p>Hello</p><p>there</p>\n</blockquote>\n</div>';
    const plain = richQuoteToPlain(rich);
    expect(plain).toBe("On Mon, Bob wrote:\n> Hello\n> there");
    expect(richQuoteToPlain(plainQuoteToRich(plain))).toBe(plain);
  });
});

describe("picture size", () => {
  it("writes the chosen width and drops it for actual size", () => {
    const ed = editorWith('<p><img src="cid:a@x" alt="a" width="1200" height="800"></p>');
    ed.chain().setNodeSelection(1).updateAttributes("image", { width: 320, height: null }).run();
    expect(toComposeHtml(ed.getJSON())).toBe('<p><img src="cid:a@x" alt="a" width="320"></p>');
    ed.chain().setNodeSelection(1).updateAttributes("image", { width: null, height: null }).run();
    expect(toComposeHtml(ed.getJSON())).toBe('<p><img src="cid:a@x" alt="a"></p>');
  });
});
