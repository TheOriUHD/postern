/**
 * Where the version lives in the repository, and setting it. Only what this repository's own release step writes:
 *
 *   apps/web/package.json, apps/desktop/package.json   "version"
 *   hub                                                 build time (-ldflags, GoReleaser takes it from the tag)
 *   apps/mac                                            MARKETING_VERSION, set by apps/mac/scripts/package.sh <version>
 *   apps/windows                                        <Version>, set by apps/windows/scripts/package.ps1 -Version
 *   apps/mobile                                         not here: it ships through the App Store on its own schedule
 *
 * The edit keeps each file as it is apart from the version (no reformatting).
 */
import { readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';

export const PACKAGE_FILES = ['apps/web/package.json', 'apps/desktop/package.json'];

/** The text with its top-level "version" replaced, or null when it has none. */
export function withVersion(text, version) {
  // The first "version" key at two-space indentation: the package's own, not a dependency's.
  const re = /^(\s{2}"version"\s*:\s*")([^"]*)(")/m;
  if (!re.test(text)) return null;
  return text.replace(re, `$1${version}$3`);
}

/** Sets the version in every package file under `root`. Returns `[{ file, from, to }]` for the files it changed. */
export function setVersions(root, version, files = PACKAGE_FILES) {
  const changed = [];
  for (const rel of files) {
    const path = join(root, rel);
    const text = readFileSync(path, 'utf8');
    const from = JSON.parse(text).version;
    if (from === version) continue;
    const next = withVersion(text, version);
    if (next === null) throw new Error(`${rel} has no "version"`);
    if (JSON.parse(next).version !== version) throw new Error(`${rel}: could not set the version`);
    writeFileSync(path, next);
    changed.push({ file: rel, from, to: version });
  }
  return changed;
}
