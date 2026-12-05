#!/usr/bin/env node
// Renders every icon the app needs from SVG sources (original artwork):
//   assets/icon.svg → packaging/icon.png (1024) and packaging/icon.icns: the macOS artwork (824 px tile, 100 px margin, shadow)
//                   → packaging/icon.ico, packaging/icons/<size>x<size>.png (Linux), assets/icon.png (window and
//                     notification icon on Windows/Linux): the same tile edge to edge, without the margin and shadow
//                     that macOS wants — with them the icon looks smaller than its neighbours everywhere else
//   tray glyphs     → assets/tray/trayTemplate(.png|@2x.png) (macOS template), tray(.png|@2x), tray-unread(.png|@2x)
//   overlay badges  → assets/overlay/1..9.png, 9plus.png (Windows taskbar)
// The outputs are committed; re-run after changing the artwork: pnpm --filter @postern/desktop icons
import { Resvg } from "@resvg/resvg-js";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const out = (...p) => path.join(root, ...p);

function png(svg, size) {
  return new Resvg(svg, {
    fitTo: { mode: "width", value: size },
    font: { loadSystemFonts: true, defaultFontFamily: "Helvetica" },
    shapeRendering: 2,
    textRendering: 2,
  })
    .render()
    .asPng();
}

function write(file, data) {
  fs.mkdirSync(path.dirname(file), { recursive: true });
  fs.writeFileSync(file, data);
}

// ── ICO: PNG-compressed entries (Windows Vista+) ─────────────────────────
function ico(images) {
  const header = Buffer.alloc(6);
  header.writeUInt16LE(0, 0);
  header.writeUInt16LE(1, 2);
  header.writeUInt16LE(images.length, 4);
  const dir = Buffer.alloc(16 * images.length);
  let offset = 6 + dir.length;
  images.forEach(({ size, data }, i) => {
    const e = i * 16;
    dir.writeUInt8(size >= 256 ? 0 : size, e);
    dir.writeUInt8(size >= 256 ? 0 : size, e + 1);
    dir.writeUInt8(0, e + 2);
    dir.writeUInt8(0, e + 3);
    dir.writeUInt16LE(1, e + 4);
    dir.writeUInt16LE(32, e + 6);
    dir.writeUInt32LE(data.length, e + 8);
    dir.writeUInt32LE(offset, e + 12);
    offset += data.length;
  });
  return Buffer.concat([header, dir, ...images.map((i) => i.data)]);
}

// ── ICNS: PNG entries ────────────────────────────────────────────────────
function icns(entries) {
  const chunks = entries.map(({ type, data }) => {
    const h = Buffer.alloc(8);
    h.write(type, 0, "ascii");
    h.writeUInt32BE(data.length + 8, 4);
    return Buffer.concat([h, data]);
  });
  const body = Buffer.concat(chunks);
  const h = Buffer.alloc(8);
  h.write("icns", 0, "ascii");
  h.writeUInt32BE(body.length + 8, 4);
  return Buffer.concat([h, body]);
}

const appSvg = fs.readFileSync(out("assets", "icon.svg"), "utf8");

// App icon
const sizes = [16, 24, 32, 48, 64, 128, 256, 512, 1024];
const rendered = Object.fromEntries(sizes.map((s) => [s, png(appSvg, s)]));
write(out("packaging", "icon.png"), rendered[1024]);

// Windows and Linux: the tile fills the whole icon (crop to the tile, drop the outer shadow).
const TILE = /viewBox="0 0 1024 1024"/;
const SHADOW = /<g filter="url\(#shadow\)">/;
if (!TILE.test(appSvg) || !SHADOW.test(appSvg)) throw new Error("assets/icon.svg changed: update the full-bleed crop in scripts/icons.mjs");
const fullSvg = appSvg.replace(TILE, 'viewBox="100 100 824 824"').replace(SHADOW, "<g>");
const full = Object.fromEntries(sizes.map((s) => [s, png(fullSvg, s)]));
write(out("assets", "icon.png"), full[512]);
for (const s of [16, 32, 48, 64, 128, 256, 512, 1024]) write(out("packaging", "icons", `${s}x${s}.png`), full[s]);
write(out("packaging", "icon.ico"), ico([16, 24, 32, 48, 64, 128, 256].map((size) => ({ size, data: full[size] }))));
write(
  out("packaging", "icon.icns"),
  icns([
    { type: "icp4", data: rendered[16] },
    { type: "icp5", data: rendered[32] },
    { type: "icp6", data: rendered[64] },
    { type: "ic07", data: rendered[128] },
    { type: "ic08", data: rendered[256] },
    { type: "ic09", data: rendered[512] },
    { type: "ic10", data: rendered[1024] },
    { type: "ic11", data: rendered[32] },
    { type: "ic12", data: rendered[64] },
    { type: "ic13", data: rendered[256] },
    { type: "ic14", data: rendered[512] },
  ]),
);

// The Postern mark in its 32-unit grid (see assets/icon.svg), drawn into a 16 px tray glyph.
const GATE = "M4 29.5V14a12 12 0 0 1 24 0v15.5h-4.2V14.2a7.8 7.8 0 0 0-15.6 0v15.3Z";
const LETTER = 'x="9.4" y="16.6" width="13.2" height="9.4" rx="2"';
const FLAP = "M10.9 18.3 16 21.97l5.1-3.67";

// Tray: macOS template glyph (black + alpha; the OS tints it): the gate and the letter, its flap cut out.
const glyph = (color, extra = "") => `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16">
  <defs><mask id="cut" maskUnits="userSpaceOnUse" x="0" y="0" width="32" height="32">
    <rect width="32" height="32" fill="#fff"/>
    <path d="${FLAP}" fill="none" stroke="#000" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></mask></defs>
  <g transform="scale(0.5)"><g mask="url(#cut)"><path d="${GATE}" fill="${color}"/><rect ${LETTER} fill="${color}"/></g></g>
  ${extra}
</svg>`;
write(out("assets", "tray", "trayTemplate.png"), png(glyph("#000"), 16));
write(out("assets", "tray", "trayTemplate@2x.png"), png(glyph("#000"), 32));

// Tray: Windows/Linux, coloured: the mark on a small light tile (readable on light and dark taskbars).
const colorTray = (unread) => `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16">
  <rect x="0.5" y="0.5" width="15" height="15" rx="3.6" fill="#eaebee"/>
  <g transform="translate(1.6 1.7) scale(0.4)">
    <path d="${GATE}" fill="#17181c"/><rect ${LETTER} fill="#17181c"/>
    <path d="${FLAP}" fill="none" stroke="#e0623f" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>
  </g>
  ${unread ? '<circle cx="12.6" cy="3.4" r="3.1" fill="#eaebee"/><circle cx="12.6" cy="3.4" r="2.3" fill="#e0623f"/>' : ""}
</svg>`;
write(out("assets", "tray", "tray.png"), png(colorTray(false), 16));
write(out("assets", "tray", "tray@2x.png"), png(colorTray(false), 32));
write(out("assets", "tray", "tray-unread.png"), png(colorTray(true), 16));
write(out("assets", "tray", "tray-unread@2x.png"), png(colorTray(true), 32));

// Windows taskbar overlay badges
const badge = (label) => `<svg xmlns="http://www.w3.org/2000/svg" width="32" height="32" viewBox="0 0 32 32">
  <circle cx="16" cy="16" r="15" fill="#e5484d"/>
  <circle cx="16" cy="16" r="15" fill="none" stroke="#ffffff" stroke-opacity="0.9" stroke-width="2"/>
  <text x="16" y="16" dy="0.36em" text-anchor="middle" font-family="Segoe UI, Helvetica, Arial, sans-serif"
        font-weight="700" font-size="${label.length > 1 ? 15 : 19}" fill="#ffffff">${label}</text>
</svg>`;
for (let n = 1; n <= 9; n++) write(out("assets", "overlay", `${n}.png`), png(badge(String(n)), 32));
write(out("assets", "overlay", "9plus.png"), png(badge("9+"), 32));

console.log("icons: wrote packaging/icon.{png,icns,ico}, packaging/icons/*, assets/icon.png, assets/tray/*, assets/overlay/*");
