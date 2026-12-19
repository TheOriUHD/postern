import { getSchema } from "@tiptap/core";
import { StarterKit } from "@tiptap/starter-kit";
import { describe, expect, it } from "vitest";
import { joinDraftHtml, mapImageSources, splitDraftHtml } from "../src/features/compose/draftHtml";
import { MailImage } from "../src/features/compose/editorImage";
import { escapeAttr, invert, isPictureFile, pictureAlt, pngName, signaturePictureHtml, signaturePictureIds } from "../src/features/compose/signaturePictures";
import { addPoint, drawStrokes, exportPlan, lineWidth, strokeBounds, strokeSegments, BASE_WIDTH, type InkContext, type Stroke } from "../src/features/settings/signatureInk";

describe("signature pictures: the HTML", () => {
  it("writes the address the Hub keeps, the size to show it at, and an escaped description", () => {
    expect(signaturePictureHtml({ id: "upl_1", width: 240, height: 80 }, 'ACME "logo" <b>')).toBe(
      '<p><img src="/api/v1/uploads/upl_1" width="240" height="80" alt="ACME &quot;logo&quot; &lt;b&gt;"></p>',
    );
  });

  it("leaves the size out when the Hub didn't answer one, and can show another address", () => {
    expect(signaturePictureHtml({ id: "upl_2" }, "x", "blob:http://h/1")).toBe('<p><img src="blob:http://h/1" alt="x"></p>');
  });

  it("escapes &, quotes and angle brackets", () => {
    expect(escapeAttr(`a&b"c<d>e`)).toBe("a&amp;b&quot;c&lt;d&gt;e");
  });

  it("finds the pictures a signature refers to, each once, and nothing else", () => {
    const html =
      '<p><img src="/api/v1/uploads/upl_a" width="10" height="5" alt=""></p><p><img alt="" src="/api/v1/uploads/upl_b"></p>' +
      '<img src="/api/v1/uploads/upl_a"><img src="https://example.com/api/v1/uploads/upl_x"><img src="cid:y@z"><img src="/api/v1/uploads/upl_c?x=1">';
    expect(signaturePictureIds(html)).toEqual(["upl_a", "upl_b"]);
  });

  it("describes a picture by its file name", () => {
    expect(pictureAlt("Company logo.final.png")).toBe("Company logo.final");
    expect(pictureAlt("C:\\Users\\me\\scan.jpeg")).toBe("scan");
    expect(pictureAlt("noext")).toBe("noext");
    expect(pngName("photo.webp")).toBe("photo.png");
    expect(pngName(".png")).toBe("picture.png");
  });

  it("tells pictures from other files, also when the browser gives no type", () => {
    expect(isPictureFile({ type: "image/webp", name: "a.webp" })).toBe(true);
    expect(isPictureFile({ type: "", name: "IMG_1.HEIC" })).toBe(true);
    expect(isPictureFile({ type: "application/pdf", name: "a.pdf" })).toBe(false);
  });
});

describe("signature pictures in drafts", () => {
  const sig = '<p>Ada</p><p><img src="/api/v1/uploads/upl_sig" width="300" height="100" alt="Handwritten signature"></p>';

  it("keeps the address through writing and reading a draft", () => {
    const html = joinDraftHtml({ body: "<p>Hi</p>", signature: sig, quote: "" });
    expect(html).toContain('src="/api/v1/uploads/upl_sig"');
    expect(splitDraftHtml(html).signature).toBe(sig);
  });

  it("is not touched by mapping other pictures, and maps back from a shown address", () => {
    const cid = new Map([["blob:x/1", "cid:a@b"]]);
    expect(mapImageSources(sig, cid)).toBe(sig);
    const shown = new Map([["blob:x/2", "/api/v1/uploads/upl_sig"]]);
    const display = mapImageSources(sig, invert(shown));
    expect(display).toContain('src="blob:x/2"');
    expect(mapImageSources(display, shown)).toBe(sig);
  });
});

describe("signature pictures in the editor", () => {
  const schema = getSchema([StarterKit, MailImage]);
  const image = schema.nodes.image!;

  it("keeps width and height on pictures", () => {
    expect(Object.keys(image.spec.attrs ?? {})).toEqual(expect.arrayContaining(["src", "alt", "width", "height"]));
    const node = image.create({ src: "/api/v1/uploads/upl_1", alt: "Logo", width: "240", height: "80" });
    const dom = image.spec.toDOM!(node) as [string, Record<string, unknown>];
    expect(dom[0]).toBe("img");
    expect(dom[1]).toMatchObject({ src: "/api/v1/uploads/upl_1", alt: "Logo", width: "240", height: "80" });
  });

  it("reads width and height from the HTML", () => {
    const rule = image.spec.parseDOM!.find((r) => "tag" in r && r.tag?.startsWith("img"))!;
    expect(rule.tag).toContain(':not([src^="data:"])');
    const attrs: Record<string, string> = { src: "/api/v1/uploads/upl_1", width: "240", height: "80", alt: "Logo" };
    const el = { getAttribute: (k: string) => attrs[k] ?? null, hasAttribute: (k: string) => k in attrs } as unknown as HTMLElement;
    const parsed = rule.getAttrs!(el) as Record<string, unknown>;
    expect(parsed).toMatchObject({ src: "/api/v1/uploads/upl_1", width: 240, height: 80 });
  });
});

describe("drawing a signature", () => {
  it("draws a pen by its pressure and a mouse or finger evenly", () => {
    expect(lineWidth("mouse", 0.5)).toBe(BASE_WIDTH);
    expect(lineWidth("touch", 1)).toBe(BASE_WIDTH);
    expect(lineWidth("pen", 1)).toBeGreaterThan(lineWidth("pen", 0.5));
    expect(lineWidth("pen", 0.5)).toBeGreaterThan(lineWidth("pen", 0.1));
    // A pen landing with no pressure yet still leaves a thin line.
    expect(lineWidth("pen", 0)).toBeGreaterThan(0);
  });

  it("skips points that barely moved and eases width changes", () => {
    const s: Stroke = [];
    expect(addPoint(s, { x: 0, y: 0, w: 2 })).toBe(true);
    expect(addPoint(s, { x: 0.2, y: 0.2, w: 2 })).toBe(false);
    expect(addPoint(s, { x: 10, y: 0, w: 6 })).toBe(true);
    expect(s).toHaveLength(2);
    expect(s[1]!.w).toBeCloseTo(2 * 0.6 + 6 * 0.4);
  });

  it("joins points with curves through their midpoints, from the first point to the last", () => {
    const s: Stroke = [
      { x: 0, y: 0, w: 2 },
      { x: 10, y: 0, w: 2 },
      { x: 20, y: 10, w: 2 },
      { x: 30, y: 10, w: 2 },
    ];
    const segs = strokeSegments(s);
    expect(segs).toHaveLength(3);
    expect(segs[0]!.from).toEqual({ x: 0, y: 0 });
    expect(segs[0]!.ctrl).toEqual({ x: 10, y: 0 });
    expect(segs[0]!.to).toEqual({ x: 15, y: 5 });
    expect(segs[1]!.from).toEqual(segs[0]!.to);
    expect(segs[2]!.to).toEqual({ x: 30, y: 10 });
    // Continuous: every piece starts where the previous one ended.
    for (let i = 1; i < segs.length; i++) expect(segs[i]!.from).toEqual(segs[i - 1]!.to);
    expect(strokeSegments([])).toEqual([]);
    expect(strokeSegments([{ x: 1, y: 2, w: 3 }])).toHaveLength(1);
  });

  it("measures the ink, line widths included", () => {
    expect(strokeBounds([])).toBeNull();
    expect(
      strokeBounds([
        [{ x: 10, y: 20, w: 4 }],
        [
          { x: 50, y: 5, w: 2 },
          { x: 60, y: 40, w: 2 },
        ],
      ]),
    ).toEqual({ x: 8, y: 4, width: 53, height: 37 });
  });

  it("draws dots as circles and lines as curves, scaled and moved", () => {
    const calls: string[] = [];
    const ctx: InkContext = {
      strokeStyle: "",
      fillStyle: "",
      lineWidth: 0,
      lineCap: "butt",
      lineJoin: "miter",
      beginPath: () => calls.push("begin"),
      moveTo: (x, y) => calls.push(`move ${x},${y}`),
      quadraticCurveTo: (cx, cy, x, y) => calls.push(`quad ${cx},${cy} ${x},${y}`),
      arc: (x, y, r) => calls.push(`arc ${x},${y} r${r}`),
      stroke: () => calls.push("stroke"),
      fill: () => calls.push("fill"),
    };
    drawStrokes(
      ctx,
      [
        [{ x: 1, y: 1, w: 2 }],
        [
          { x: 0, y: 0, w: 2 },
          { x: 10, y: 0, w: 2 },
        ],
      ],
      2,
      1,
      1,
    );
    expect(calls).toEqual(["begin", "arc 4,4 r2", "fill", "begin", "move 2,2", "quad 12,2 22,2", "stroke"]);
    expect(ctx.lineCap).toBe("round");
    expect(ctx.lineWidth).toBe(4);
  });

  it("exports the ink cropped with a margin, at twice the size or more", () => {
    const strokes: Stroke[] = [
      [
        { x: 100, y: 50, w: 2 },
        { x: 200, y: 90, w: 2 },
      ],
    ];
    const plan = exportPlan(strokes)!;
    expect(plan.scale).toBe(2);
    // 102 × 42 of ink plus 6 on each side, doubled.
    expect(plan).toMatchObject({ width: 228, height: 108, dx: 6 - 99, dy: 6 - 49 });
    expect(exportPlan([])).toBeNull();
    // Never larger than the canvas limit.
    const huge = exportPlan([[{ x: 0, y: 0, w: 2 }, { x: 5000, y: 10, w: 2 }]], 3, 6, 4096)!;
    expect(huge.width).toBeLessThanOrEqual(4096);
  });
});
