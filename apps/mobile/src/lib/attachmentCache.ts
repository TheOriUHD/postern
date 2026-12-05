import { Directory, Paths } from "expo-file-system";

/**
 * Opened attachments are downloaded to `cache/attachments/<attachment id>/<file name>` so the
 * system preview and share sheet can read them. They are someone's mail: deleted on sign-out,
 * and copies not opened for a while are removed at launch.
 */
const KEEP_MS = 3 * 24 * 60 * 60_000;

export function attachmentDir(attachmentId: string): Directory {
  return new Directory(Paths.cache, "attachments", attachmentId);
}

/** Deletes every downloaded attachment (sign-out). */
export function clearAttachmentCache(): void {
  try {
    const root = new Directory(Paths.cache, "attachments");
    if (root.exists) root.delete();
  } catch {
    // Nothing there, or the system is cleaning the cache itself.
  }
}

/** Deletes downloads older than a few days (at launch); a file opened again is fetched again. */
export function pruneAttachmentCache(now: number = Date.now()): void {
  try {
    const root = new Directory(Paths.cache, "attachments");
    if (!root.exists) return;
    for (const entry of root.list()) {
      if (!(entry instanceof Directory)) {
        entry.delete();
        continue;
      }
      const modified = entry.info().modificationTime ?? 0;
      if (now - modified > KEEP_MS) entry.delete();
    }
  } catch {
    // Best effort: the system also clears the cache folder when space runs low.
  }
}
