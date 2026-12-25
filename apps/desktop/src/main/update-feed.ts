/**
 * Postern's update feed, for the Linux app (docs/dev/UPDATES.md): the manifest, which entry this copy wants, the
 * Ed25519 signature check, and a resumable, verified download. No Electron here, so the tests run it in plain Node
 * (test/update-feed.test.mjs); src/main/updater.ts is the Electron side.
 *
 * Trust: a package is only installed when the manifest entry's `sig` verifies with the public key built in below
 * (checked before anything is downloaded), and the downloaded file has exactly the size and sha512 that were signed.
 */
import { createHash, createPublicKey, verify } from "node:crypto";
import fs from "node:fs";
import path from "node:path";
import { tr } from "../shared/i18n.ts";

/** Where the feed is: one constant, overridable with POSTERN_UPDATE_FEED (tests, a mirror, the workers.dev address). */
export const DEFAULT_FEED = "https://updates.posternmail.app";

/** Postern's update-signing public key (raw Ed25519, base64); also deploy/updates/update-signing.pub. */
export const UPDATE_PUBLIC_KEY = "B1UalMWyB2gDdPELJLKxRioCWRKE8eopiGxyT+VNVpM=";

export type Channel = "stable" | "beta";
/** How this copy was installed, which decides how it updates. */
export type InstallKind = "appimage" | "deb";

export interface ManifestFile {
  file: string;
  size: number;
  sha512: string;
  sig: string;
}

export interface Manifest {
  schema: number;
  version: string;
  date?: string;
  notes?: string;
  files: Record<string, unknown>;
}

export interface Update {
  version: string;
  target: string;
  name: string;
  url: string;
  entry: ManifestFile;
  notes: string | null;
}

export function feedBase(env: NodeJS.ProcessEnv = process.env): string {
  const v = env.POSTERN_UPDATE_FEED?.trim();
  return (v && /^https?:\/\//.test(v) ? v : DEFAULT_FEED).replace(/\/+$/, "");
}

/** The DER prefix of an Ed25519 public key (SubjectPublicKeyInfo); the 32 raw key bytes follow it. */
const SPKI_PREFIX = Buffer.from("302a300506032b6570032100", "hex");

export function signedMessage(fileName: string, sha512: string): Buffer {
  return Buffer.from(`postern-update:v1\n${fileName}\n${sha512}`, "utf8");
}

/** Whether `signature` (base64) is `publicKey`'s signature of that file name and hash. Never throws. */
export function isSigned(publicKey: string, fileName: string, sha512: string, signature: string): boolean {
  try {
    const raw = Buffer.from(publicKey, "base64");
    if (raw.length !== 32 || fileName.includes("/")) return false;
    const key = createPublicKey({ key: Buffer.concat([SPKI_PREFIX, raw]), format: "der", type: "spki" });
    return verify(null, signedMessage(fileName, sha512), key, Buffer.from(String(signature).trim(), "base64"));
  } catch {
    return false;
  }
}

const VERSION = /^v?(\d+)\.(\d+)\.(\d+)(?:-([0-9A-Za-z.-]+))?(?:\+.*)?$/;

/** Semver precedence: positive when a is newer than b. Unparseable versions compare as equal (no update). */
export function compareVersions(a: string, b: string): number {
  const x = VERSION.exec(a.trim());
  const y = VERSION.exec(b.trim());
  if (!x || !y) return 0;
  for (let i = 1; i <= 3; i++) if (Number(x[i]) !== Number(y[i])) return Number(x[i]) - Number(y[i]);
  const p = x[4]?.split(".") ?? [];
  const q = y[4]?.split(".") ?? [];
  if (!p.length || !q.length) return q.length - p.length;
  for (let i = 0; i < Math.max(p.length, q.length); i++) {
    if (p[i] === undefined) return -1;
    if (q[i] === undefined) return 1;
    const pn = /^\d+$/.test(p[i]!);
    const qn = /^\d+$/.test(q[i]!);
    if (pn && qn && Number(p[i]) !== Number(q[i])) return Number(p[i]) - Number(q[i]);
    if (pn !== qn) return pn ? -1 : 1;
    if (p[i] !== q[i]) return p[i]! < q[i]! ? -1 : 1;
  }
  return 0;
}

export const isPrerelease = (v: string): boolean => !!VERSION.exec(v.trim())?.[4];

/** The manifest target for this copy: `linux-x64-appimage`, `linux-arm64-deb`, … (null on other architectures). */
export function linuxTarget(arch: string, kind: InstallKind): string | null {
  const a = arch === "x64" ? "x64" : arch === "arm64" ? "arm64" : null;
  return a ? `linux-${a}-${kind}` : null;
}

export function parseManifest(text: string): Manifest | null {
  try {
    const m = JSON.parse(text) as Manifest;
    if (!m || typeof m !== "object" || typeof m.version !== "string" || !m.files || typeof m.files !== "object") return null;
    if (m.schema !== 1) return null; // a later, incompatible manifest: this copy can't read it
    return m;
  } catch {
    return null;
  }
}

function fileEntry(v: unknown): ManifestFile | null {
  const e = v as Partial<ManifestFile> | null;
  if (!e || typeof e !== "object") return null;
  if (typeof e.file !== "string" || typeof e.sha512 !== "string" || typeof e.sig !== "string") return null;
  if (typeof e.size !== "number" || !Number.isSafeInteger(e.size) || e.size <= 0) return null;
  return e as ManifestFile;
}

export type Pick = { update: Update } | { none: "up-to-date" | "no-file" | "prerelease" } | { error: string };

/**
 * What the manifest offers this copy: a newer version with a file for its target whose signature verifies, or why
 * not. The signature is checked here, before anything is downloaded.
 */
export function pickUpdate(
  manifest: Manifest,
  opts: { current: string; channel: Channel; target: string; base: string; publicKey?: string },
): Pick {
  if (compareVersions(manifest.version, opts.current) <= 0) return { none: "up-to-date" };
  if (opts.channel === "stable" && isPrerelease(manifest.version)) return { none: "prerelease" };
  const entry = fileEntry(manifest.files[opts.target]);
  if (!entry) return { none: "no-file" };
  const parts = entry.file.split("/");
  if (parts.length !== 2 || parts.some((p) => !p || p === "." || p === ".." || p.includes("\\"))) return { error: tr("The update list names a file that can't be used ({file}).", { file: entry.file }) };
  const name = parts[1]!;
  if (!isSigned(opts.publicKey ?? UPDATE_PUBLIC_KEY, name, entry.sha512, entry.sig)) {
    return { error: tr("Postern {version} is not signed with Postern's key, so it was not downloaded.", { version: manifest.version }) };
  }
  const notes = typeof manifest.notes === "string" && /^https:\/\//.test(manifest.notes) ? manifest.notes : null;
  return {
    update: {
      version: manifest.version,
      target: opts.target,
      name,
      url: `${opts.base}/${opts.channel}/${parts.map(encodeURIComponent).join("/")}`,
      entry,
      notes,
    },
  };
}

/** A file's sha512 (base64) and size, read as a stream. */
export function hashFile(file: string): Promise<{ sha512: string; size: number }> {
  return new Promise((resolve, reject) => {
    const hash = createHash("sha512");
    let size = 0;
    fs.createReadStream(file)
      .on("data", (c: Buffer | string) => {
        const b = typeof c === "string" ? Buffer.from(c) : c;
        hash.update(b);
        size += b.length;
      })
      .on("error", reject)
      .on("end", () => resolve({ sha512: hash.digest("base64"), size }));
  });
}

/** Whether a downloaded file is exactly the one the (already verified) manifest entry describes. */
export async function matchesEntry(file: string, entry: ManifestFile): Promise<boolean> {
  try {
    const { sha512, size } = await hashFile(file);
    return size === entry.size && sha512 === entry.sha512;
  } catch {
    return false;
  }
}

type FetchLike = (url: string, init?: { headers?: Record<string, string>; signal?: AbortSignal }) => Promise<Response>;

/**
 * Downloads an update into `dir` as `<name>` and checks it against the entry. A `<name>.part` left by an interrupted
 * download is continued with a byte range. Returns the path of the verified file; a file that doesn't match is
 * deleted and the promise rejects.
 */
export async function download(update: Update, dir: string, fetchImpl: FetchLike, opts: { signal?: AbortSignal; onProgress?: (done: number, total: number) => void } = {}): Promise<string> {
  fs.mkdirSync(dir, { recursive: true });
  const dest = path.join(dir, update.name);
  if (fs.existsSync(dest) && (await matchesEntry(dest, update.entry))) return dest;
  const part = `${dest}.part`;
  let have = 0;
  try {
    have = fs.statSync(part).size;
  } catch {
    have = 0;
  }
  if (have >= update.entry.size) {
    fs.rmSync(part, { force: true });
    have = 0;
  }
  const headers: Record<string, string> = have > 0 ? { Range: `bytes=${have}-` } : {};
  const res = await fetchImpl(update.url, { headers, signal: opts.signal });
  if (res.status === 200) have = 0;
  else if (res.status !== 206) throw new Error(tr("The download failed (HTTP {status}).", { status: res.status }));
  if (!res.body) throw new Error(tr("The download failed: the server sent nothing."));
  const out = fs.createWriteStream(part, { flags: have > 0 ? "a" : "w" });
  let done = have;
  try {
    const reader = res.body.getReader();
    for (;;) {
      const { done: end, value } = await reader.read();
      if (end) break;
      done += value.length;
      if (done > update.entry.size) throw new Error(tr("The download failed: the file is bigger than expected."));
      if (!out.write(value)) await new Promise<void>((r) => out.once("drain", () => r()));
      opts.onProgress?.(done, update.entry.size);
    }
  } finally {
    await new Promise<void>((r) => out.end(() => r()));
  }
  if (!(await matchesEntry(part, update.entry))) {
    fs.rmSync(part, { force: true });
    throw new Error(tr("The download of Postern {version} doesn't match the signed size and checksum, so it was thrown away.", { version: update.version }));
  }
  fs.renameSync(part, dest);
  return dest;
}

/**
 * How this copy updates: an AppImage (the runtime sets APPIMAGE to the file) is replaced in place; a copy installed
 * from the .deb (dpkg lists the package `postern`, and the app runs from /opt) installs the next .deb.
 */
export function installKind(opts: { env: NodeJS.ProcessEnv; execPath: string; exists: (p: string) => boolean }): InstallKind | null {
  const appImage = opts.env.APPIMAGE;
  if (appImage && path.isAbsolute(appImage) && opts.exists(appImage)) return "appimage";
  if (opts.execPath.startsWith("/opt/") && opts.exists("/var/lib/dpkg/info/postern.list")) return "deb";
  return null;
}

/**
 * Puts a verified AppImage where the running one is: written beside it under a temporary name, made executable and
 * renamed over it, so the swap is atomic and the running copy (mounted from the old file) carries on until restart.
 */
export function replaceAppImage(verified: string, appImage: string): void {
  const tmp = path.join(path.dirname(appImage), `.${path.basename(appImage)}.update`);
  fs.copyFileSync(verified, tmp);
  fs.chmodSync(tmp, 0o755);
  fs.renameSync(tmp, appImage);
}

/** The command that installs a downloaded .deb: through pkexec (a password prompt), or directly when already root. */
export function debInstallCommand(file: string, opts: { uid: number; hasAptGet: boolean }): { cmd: string; args: string[] } {
  const install = opts.hasAptGet ? ["apt-get", "install", "-y", file] : ["dpkg", "-i", file];
  if (opts.uid === 0) return { cmd: install[0]!, args: install.slice(1) };
  return { cmd: "pkexec", args: install };
}
