/**
 * Everything the main process says to the user about starting, stopping and
 * signing out, in one place and without Electron imports (unit-tested with
 * `node --test`, including a check that no implementation word leaks out).
 *
 * House words: "Postern", "your Hub" (only when the Hub is really involved),
 * "mail on this computer". Never the names of the app's parts. Technical text
 * (status codes, addresses, log lines) goes in `raw` and is shown behind
 * "Details" only.
 */

export interface Message {
  title: string;
  detail: string;
  /** Technical text for the "Details" disclosure. */
  raw?: string;
}

export type StartMode = "direct" | "remote" | "embedded";

/** Words that must never reach the user. */
export const FORBIDDEN_WORDS: readonly RegExp[] = [/\bengine\b/i, /\bsidecar\b/i, /\bdirect mode\b/i, /\bvault\b/i];

export function forbiddenWord(text: string): string | null {
  for (const re of FORBIDDEN_WORDS) {
    const m = re.exec(text);
    if (m) return m[0];
  }
  return null;
}

// ── starting ────────────────────────────────────────────────────────────

/** The line under the spinner once starting takes more than a moment. */
export function startingNote(mode: StartMode, hubName: string): string {
  if (mode === "remote") return hubName ? `Connecting to ${hubName}…` : "Connecting to your Hub…";
  if (mode === "embedded") return "Starting your Hub on this computer…";
  return "Starting Postern…";
}

export function slowStartNote(mode: StartMode): string {
  if (mode === "remote") return "Your Hub is taking a while to answer…";
  return "This is taking longer than usual…";
}

export const RESTARTING: Message = {
  title: "Postern is restarting…",
  detail: "This only takes a moment. Nothing you wrote is lost.",
};

/** The strip shown over a window while Postern restarts behind it. */
export const RESTARTING_BANNER = "Postern is restarting…";
export const HUB_RESTARTING_BANNER = "Your Hub on this computer is restarting…";

export const CONNECT_PROGRESS = {
  opening: (name: string): Message => ({ title: `Opening ${name}…`, detail: "Getting your mail on this computer ready." }),
  signInOpening: (name: string): Message => ({ title: `Sign in to ${name}`, detail: "Opening the sign-in window…" }),
  signIn: (name: string, gateway: boolean, passkeys: boolean): Message => ({
    title: `Sign in to ${name}`,
    detail:
      (gateway ? "Use the sign-in window. Confirm your email for Cloudflare Access first, then sign in to your Hub as usual." : "Use the sign-in window. Your password or single sign-on works as usual.") +
      (passkeys ? " Passkeys work here too." : " If a passkey prompt doesn't appear in that window, sign in with your password or single sign-on instead."),
  }),
  finishing: (): Message => ({ title: "Finishing sign-in…", detail: "Just a moment." }),
  signedIn: (): Message => ({ title: "Signed in", detail: "Getting your mail on this computer ready…" }),
} as const;

// ── start-up failures ───────────────────────────────────────────────────

export type StartFailureKind = "timeout" | "exited" | "spawn" | "gave-up" | "unavailable";

interface Pattern {
  re: RegExp;
  message: (hub: string) => Omit<Message, "raw">;
}

const hubOr = (hub: string) => hub || "your Hub";

/** Known reasons, matched against what the app's background process printed last. First match wins. */
const PATTERNS: Pattern[] = [
  {
    re: /no space left on device|disk (is )?full|SQLITE_FULL|database or disk is full/i,
    message: () => ({
      title: "This computer's disk is full",
      detail: "Postern needs free space for the mail it keeps on this computer. Free up some space, then try again.",
    }),
  },
  {
    re: /database disk image is malformed|file is not a database|SQLITE_CORRUPT|SQLITE_NOTADB/i,
    message: () => ({
      title: "The mail kept on this computer is damaged",
      detail:
        "Postern can't open its copy of your mail. Your mail itself is safe with your mail provider. Choose “Use a different Hub”, remove this Hub from the list and connect again to download a fresh copy.",
    }),
  },
  {
    re: /address already in use|another mail engine is running|database is locked|SQLITE_BUSY|resource temporarily unavailable|EADDRINUSE/i,
    message: () => ({
      title: "Postern couldn't start",
      detail: "Another copy of Postern may still be running on this computer. Quit it (or restart this computer), then try again.",
    }),
  },
  {
    re: /x509|certificate|tls: /i,
    message: (hub) => ({
      title: `${hubOr(hub)} couldn't be checked`.replace(/^your Hub/, "Your Hub"),
      detail: "Its certificate isn't trusted on this computer (self-signed, expired or for another name). Postern never skips that check.",
    }),
  },
  {
    re: /cannot reach the Hub|no such host|dial tcp|connection refused|i\/o timeout|network is unreachable|context deadline exceeded|\bEOF\b|server misbehaving|TLS handshake timeout/i,
    message: (hub) => ({
      title: `Postern couldn't reach ${hubOr(hub)}`,
      detail:
        "The first start on this computer needs your Hub. Check that you're online — and on your VPN or Tailscale, if your Hub needs it — then try again.",
    }),
  },
  {
    re: /permission denied|operation not permitted|EACCES|EPERM|read-only file system/i,
    message: () => ({
      title: "Postern can't use its folder on this computer",
      detail: "It isn't allowed to read or write the files it keeps there. The log folder has the exact file and reason.",
    }),
  },
];

const SPAWN_MISSING = /ENOENT|no such file or directory/i;
const SPAWN_BLOCKED = /EACCES|EPERM|permission denied|operation not permitted|bad CPU type|exec format error|cannot execute/i;

/** Makes one log line readable: a JSON log record becomes "LEVEL message (error)". */
export function readableLogLine(line: string): string {
  const s = line.replace(/\s+/g, " ").trim();
  if (!s.startsWith("{")) return s.slice(0, 400);
  try {
    const o = JSON.parse(s) as Record<string, unknown>;
    const parts: string[] = [];
    if (typeof o.level === "string") parts.push(o.level);
    if (typeof o.msg === "string") parts.push(o.msg);
    const err = o.error ?? o.err;
    if (typeof err === "string" && err) parts.push(`(${err})`);
    if (parts.length) return parts.join(" ").slice(0, 400);
  } catch {
    // not JSON after all
  }
  return s.slice(0, 400);
}

/**
 * A plain sentence for why Postern's background process didn't start (or
 * keeps stopping). `lines` are its last output lines; they go to `raw`.
 */
export function explainStartFailure(kind: StartFailureKind, lines: readonly string[], hubName = "", seconds = 30): Message {
  const readable = lines.map(readableLogLine).filter(Boolean);
  const raw = readable.join("\n") || undefined;
  const text = lines.join("\n");
  const withRaw = (m: Omit<Message, "raw">): Message => (raw ? { ...m, raw } : { ...m });

  if (kind === "unavailable") {
    return withRaw({
      title: "This copy of Postern can't keep mail on this computer",
      detail: "Choose “Don't keep mail on this computer” to use your Hub's web app instead.",
    });
  }
  if (kind === "spawn") {
    if (SPAWN_MISSING.test(text)) {
      return withRaw({ title: "Postern is incomplete", detail: "A part of the app is missing. Install Postern again." });
    }
    if (SPAWN_BLOCKED.test(text)) {
      return withRaw({
        title: "This computer blocked Postern",
        detail: "A part of the app wasn't allowed to run. Install Postern again; on a Mac, open it once from the Applications folder and allow it.",
      });
    }
  }
  for (const p of PATTERNS) {
    if (p.re.test(text)) return withRaw(p.message(hubName));
  }
  if (kind === "timeout") {
    return withRaw({
      title: "Postern is taking too long to start",
      detail: `It wasn't ready after ${seconds} seconds. Try again; if this keeps happening, the log folder has the details.`,
    });
  }
  if (kind === "gave-up") {
    return withRaw({
      title: "Postern keeps stopping",
      detail: "It stopped several times in a row, so it won't try again on its own. Try again; if this keeps happening, the log folder has the details.",
    });
  }
  return withRaw({
    title: "Postern couldn't start",
    detail: "Something stopped it while it was starting. Try again; if this keeps happening, the log folder has the details.",
  });
}

export function embeddedHubFailure(lines: readonly string[]): Message {
  const m = explainStartFailure("exited", lines);
  // The same reasons apply; only the subject differs.
  if (m.title === "Postern couldn't start" && !/Another copy/.test(m.detail)) {
    return { ...m, title: "The Hub on this computer didn't start", detail: "Try again; if this keeps happening, the log folder has the details." };
  }
  return m;
}

// ── signed out ──────────────────────────────────────────────────────────

/** The Hub ended this computer's session (revoked from another device, or an expired sign-in). */
export function signedOutByHub(name: string): Message {
  return {
    title: `You were signed out of ${name}`,
    detail: "Your Hub ended this computer's session, so the mail kept on this computer was removed. Sign in again to get it back.",
  };
}

/** The user chose Sign out. */
export function signedOutByUser(name: string): Message {
  return { title: `Signed out of ${name}`, detail: "The mail kept on this computer was removed. Sign in again whenever you like." };
}

export function signInAgain(name: string): Message {
  return { title: `Sign in to ${name}`, detail: "This computer isn't signed in anymore." };
}

export function savedSignInUnreadable(name: string): Message {
  return {
    title: "Your saved sign-in couldn't be read",
    detail: `This computer's key storage didn't let Postern open it (this can happen after an update, or if you chose “Deny”). Sign in to ${name} again.`,
  };
}

export const MAILTO_WAITING = (to: string): Message => ({
  title: to ? `Sign in to write to ${to}` : "Sign in to write your message",
  detail: "Postern opens a new message as soon as you're connected.",
});

// ── removing data ───────────────────────────────────────────────────────

export function formatBytes(n: number): string {
  if (!Number.isFinite(n) || n <= 0) return "0 KB";
  const units = ["KB", "MB", "GB", "TB"];
  let v = n / 1024;
  let i = 0;
  while (v >= 1000 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return `${v >= 100 || i === 0 ? Math.round(v) : v.toFixed(1)} ${units[i]}`;
}

export function removeHubQuestion(name: string, o: { signedIn: boolean; bytes: number }): { message: string; detail: string; confirm: string } {
  const what: string[] = [];
  if (o.signedIn) what.push(`signs this computer out of ${name}`);
  if (o.bytes > 0) what.push(`deletes the mail kept on this computer for it (${formatBytes(o.bytes)})`);
  const does = what.length ? `This ${what.join(" and ")}.` : "";
  // The copy also holds what this computer hasn't handed to the Hub yet (changes and mail sent while offline).
  const unsent = o.bytes > 0 ? " Anything not yet sent from this computer, such as messages written while offline, is lost." : "";
  return {
    message: `Remove ${name} from this computer?`,
    detail: `${does}${unsent} Your mail stays with your mail provider and on your other devices.`.trim(),
    confirm: "Remove",
  };
}

export function removeLocalMailQuestion(name: string, bytes: number): { message: string; detail: string; confirm: string } {
  return {
    message: "Remove the mail kept on this computer?",
    detail: `You're now using ${name} without keeping mail on this computer. The copy from before (${formatBytes(bytes)}) is still here. Anything in it not yet sent from this computer, such as messages written while offline, is lost. Your mail stays with your mail provider either way.`,
    confirm: "Remove Copy",
  };
}
