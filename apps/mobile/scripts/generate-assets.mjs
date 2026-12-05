// Generates the app icon, Android adaptive icon layers, splash images and the
// notification icon from vector sources. Run with `pnpm --filter @postern/mobile generate:assets`.
//
// The mark (Postern): a small arched gate in the wall with a letter passing
// through it, its flap drawn in the three mailbox colours. Drawn in a 32-unit
// grid; keep it in sync with apps/web/public/favicon.svg and the web Logo.
import { Resvg } from "@resvg/resvg-js";
import { mkdirSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const root = join(dirname(fileURLToPath(import.meta.url)), "..");
const out = join(root, "assets", "images");
mkdirSync(out, { recursive: true });

const INK = "#17181c";
const INK_DARK = "#ececf0"; // the body on the dark canvas
const CANVAS = "#eaebee";

const GATE = "M4 29.5V14a12 12 0 0 1 24 0v15.5h-4.2V14.2a7.8 7.8 0 0 0-15.6 0v15.3Z";
const LETTER = `x="9.4" y="16.6" width="13.2" height="9.4" rx="2"`;
const FLAPS = [
  ["M10.9 18.3 16 21.97l5.1-3.67", "#e0623f", 1.7],
  ["M12.8 18.3 16 20.6l3.2-2.3", "#4b63e6", 1.5],
  ["M14.6 18.3 16 19.31l1.4-1.01", "#169873", 1.3],
];
const flapPaths = (color, flaps = FLAPS) =>
  flaps.map(([d, c, w]) => `<path d="${d}" fill="none" stroke="${color ?? c}" stroke-width="${w}" stroke-linecap="round" stroke-linejoin="round"/>`).join("");

/**
 * The mark centred in a `size` box, `scale` = share of the box the 32-unit grid fills.
 * mono: one colour with the outer flap line cut out (Android monochrome / notification icons).
 */
function mark({ size, scale, body = INK, mono = false }) {
  const s = (size * scale) / 32;
  const tx = size / 2 - 16 * s;
  const ty = size / 2 - 15.75 * s; // optical centre of the gate (y 2 … 29.5)
  const g = `transform="translate(${tx} ${ty}) scale(${s})"`;
  if (!mono) return `<g ${g}><path d="${GATE}" fill="${body}"/><rect ${LETTER} fill="${body}"/>${flapPaths()}</g>`;
  return `<defs><mask id="cut" maskUnits="userSpaceOnUse" x="0" y="0" width="32" height="32">
      <rect width="32" height="32" fill="#fff"/>${flapPaths("#000", FLAPS.slice(0, 1))}</mask></defs>
    <g ${g}><g mask="url(#cut)"><path d="${GATE}" fill="${body}"/><rect ${LETTER} fill="${body}"/></g></g>`;
}

const svg = (size, body) =>
  `<svg xmlns="http://www.w3.org/2000/svg" width="${size}" height="${size}" viewBox="0 0 ${size} ${size}">${body}</svg>`;

function render(name, source, width) {
  const png = new Resvg(source, { fitTo: { mode: "width", value: width } }).render().asPng();
  writeFileSync(join(out, name), png);
  console.log(`wrote assets/images/${name}`);
}

// iOS / generic icon: full-bleed square on the light canvas (iOS applies its own mask).
render("icon.png", svg(1024, `<rect width="1024" height="1024" fill="${CANVAS}"/>${mark({ size: 1024, scale: 0.6 })}`), 1024);

// Android adaptive icon: the foreground must stay inside the central 66% safe zone.
render("android-icon-foreground.png", svg(1024, mark({ size: 1024, scale: 0.46 })), 1024);
render("android-icon-background.png", svg(1024, `<rect width="1024" height="1024" fill="${CANVAS}"/>`), 1024);
render("android-icon-monochrome.png", svg(1024, mark({ size: 1024, scale: 0.46, body: "#000000", mono: true })), 1024);

// Splash: the mark alone, centred on the splash background (app.json: light and dark canvas).
render("splash-icon.png", svg(1024, mark({ size: 1024, scale: 0.9 })), 1024);
render("splash-icon-dark.png", svg(1024, mark({ size: 1024, scale: 0.9, body: INK_DARK })), 1024);

// Notification icon (Android): white silhouette on transparent.
render("notification-icon.png", svg(96, mark({ size: 96, scale: 0.92, body: "#FFFFFF", mono: true })), 96);
