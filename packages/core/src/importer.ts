import { IMPORT_CHUNK_BYTES, IMPORT_EML_MAX_BYTES, type ID, type ImportFormat, type ImportJob } from "@postern/protocol";
import { ApiError, type ApiClient } from "./api";
import { sleep } from "./util/id";

/** A file to import: a browser File, or any Blob with a name. */
export interface ImportFile {
  name: string;
  size: number;
  slice(start?: number, end?: number, contentType?: string): Blob;
}

/** What a file is, by its name: .eml, .pst, else mbox (.mbox, .mbx, Thunderbird's extension-less files). */
export function importFormatOf(name: string): ImportFormat {
  const n = name.toLowerCase();
  if (n.endsWith(".eml")) return "eml";
  if (n.endsWith(".pst")) return "pst";
  return "mbox";
}

/** One job per mbox / pst file; every .eml file together in one job. */
export function planImport<F extends ImportFile>(files: readonly F[]): Array<{ format: ImportFormat; files: F[] }> {
  const out: Array<{ format: ImportFormat; files: F[] }> = [];
  const eml = files.filter((f) => importFormatOf(f.name) === "eml");
  for (const f of files) if (importFormatOf(f.name) !== "eml") out.push({ format: importFormatOf(f.name), files: [f] });
  if (eml.length) out.push({ format: "eml", files: eml });
  return out;
}

/** Byte ranges for a chunked upload. */
export function chunkRanges(size: number, chunk = IMPORT_CHUNK_BYTES, from = 0): Array<[number, number]> {
  const out: Array<[number, number]> = [];
  for (let at = Math.max(0, from); at < size; at += chunk) out.push([at, Math.min(size, at + chunk)]);
  return out;
}

/** The byte count the Hub has, from a 409 `conflict` answer to a chunk at the wrong offset. */
export function receivedFrom(err: unknown): number | null {
  if (!(err instanceof ApiError) || err.status !== 409) return null;
  const d = err.details as { received?: unknown } | undefined;
  return typeof d?.received === "number" && d.received >= 0 ? d.received : null;
}

export interface ImportProgress {
  /** "uploading" while bytes go up, "running" while the Hub stores the messages. */
  phase: "uploading" | "running" | "done";
  /** Bytes sent of all files. */
  sent: number;
  totalBytes: number;
  /** Messages stored and failed so far, over all jobs. */
  imported: number;
  failed: number;
  /** Messages found, once every job knows. */
  total?: number;
}

export interface ImportResult {
  imported: number;
  failed: number;
  /** Jobs that ended in "failed", with the Hub's reason. */
  errors: string[];
  /** .eml files over the size limit, left out. */
  skipped: string[];
}

interface RunOptions {
  folderId: ID;
  files: readonly ImportFile[];
  onProgress?: (p: ImportProgress) => void;
  signal?: AbortSignal;
  chunkBytes?: number;
  /** How often to ask about a job the Hub is still working on. */
  pollMs?: number;
}

const TERMINAL = new Set<ImportJob["state"]>(["done", "failed", "cancelled"]);

/** The Hub no longer has the job: it restarted. What it stored so far stays. */
export class ImportInterruptedError extends Error {
  constructor() {
    super("The import was interrupted.");
    this.name = "ImportInterruptedError";
  }
}

/** How often in a row asking about a running import may fail (a Hub restarting, a network change). */
const POLL_MISSES = 60;

/**
 * Upload files into a folder and wait until the Hub has stored their messages. mbox / pst go up
 * in chunks; a chunk the Hub already has (a retry after a lost answer) is skipped by resuming at
 * the offset its 409 names. A cancelled run deletes the jobs it started.
 */
export async function runImport(api: ApiClient, opts: RunOptions): Promise<ImportResult> {
  const { signal } = opts;
  const chunk = opts.chunkBytes ?? IMPORT_CHUNK_BYTES;
  const totalBytes = opts.files.reduce((n, f) => n + f.size, 0);
  const result: ImportResult = { imported: 0, failed: 0, errors: [], skipped: [] };
  let sent = 0;
  const jobs: ImportJob[] = [];
  const report = (phase: ImportProgress["phase"]) => {
    const imported = jobs.reduce((n, j) => n + j.imported, 0);
    const failed = jobs.reduce((n, j) => n + j.failed, 0);
    const known = jobs.every((j) => typeof j.total === "number");
    opts.onProgress?.({ phase, sent, totalBytes, imported, failed, total: known && jobs.length ? jobs.reduce((n, j) => n + (j.total ?? 0), 0) : undefined });
  };
  const abort = () => {
    if (signal?.aborted) throw new ApiError(0, "aborted", "Import cancelled");
  };
  try {
    report("uploading");
    for (const step of planImport(opts.files)) {
      abort();
      let job = await api.imports.create(opts.folderId, step.format);
      jobs.push(job);
      const at = jobs.length - 1;
      if (step.format === "eml") {
        for (const f of step.files) {
          abort();
          if (f.size > IMPORT_EML_MAX_BYTES) {
            result.skipped.push(f.name);
            sent += f.size;
            continue;
          }
          const got = await api.imports.file(job.id, f.slice(0, f.size, "application/octet-stream"), signal);
          if (got && typeof got === "object") jobs[at] = job = got;
          sent += f.size;
          report("uploading");
        }
      } else {
        const f = step.files[0]!;
        const base = sent;
        let offset = 0;
        let stalls = 0;
        while (offset < f.size) {
          abort();
          const end = Math.min(f.size, offset + chunk);
          try {
            const got = await api.imports.data(job.id, offset, f.slice(offset, end, "application/octet-stream"), signal);
            if (got && typeof got === "object") jobs[at] = job = got;
            offset = end;
            stalls = 0;
          } catch (err) {
            const have = receivedFrom(err);
            if (have === null || stalls++ > 3) throw err;
            offset = Math.min(have, f.size);
          }
          sent = base + offset;
          report("uploading");
        }
      }
      jobs[at] = job = await api.imports.finish(job.id);
    }
    // Wait for the Hub to store everything.
    report("running");
    const pollMs = opts.pollMs ?? 1000;
    // The Hub works on alone: a moment without an answer is no reason to say the import failed
    // (the person would start it again and get every message twice).
    let misses = 0;
    while (jobs.some((j) => !TERMINAL.has(j.state))) {
      abort();
      await sleep(pollMs, signal).catch(() => undefined);
      abort();
      try {
        for (let i = 0; i < jobs.length; i++) if (!TERMINAL.has(jobs[i]!.state)) jobs[i] = await api.imports.get(jobs[i]!.id, signal);
        misses = 0;
      } catch (err) {
        if (!(err instanceof ApiError && err.isTransient) || misses++ >= POLL_MISSES) throw err;
      }
      report("running");
    }
    for (const j of jobs) {
      result.imported += j.imported;
      result.failed += j.failed;
      if (j.state === "failed") result.errors.push(j.error ?? "");
    }
    report("done");
    return result;
  } catch (err) {
    if (signal?.aborted) for (const j of jobs) if (!TERMINAL.has(j.state)) await api.imports.cancel(j.id).catch(() => undefined);
    if (jobs.length && err instanceof ApiError && err.status === 404) throw new ImportInterruptedError();
    throw err;
  }
}
