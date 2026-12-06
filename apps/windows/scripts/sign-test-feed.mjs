#!/usr/bin/env node
// Signs update packages for a TEST feed on the Mac, where the update-signing key lives
// (docs/dev/UPDATES.md › Signing). The packages themselves never need to come here: the signature
// covers only the file name and its sha512, so the Windows machine sends their size and sha512 and
// gets back a finished latest.json. The private key is never written anywhere.
//
//   node apps/windows/scripts/sign-test-feed.mjs <in.json> <out-latest.json>
//
// in.json: { "version": "0.9.0-test.2", "date": "…" (optional), "notes": "…" (optional),
//            "files": { "windows-x64-setup": { "file": "0.9.0-test.2/Postern-…-Setup-x64.exe", "size": 1, "sha512": "<base64>" } } }
// Entries may set "sig": false to leave the signature out, or "sigOf": {"file": "...", "sha512": "..."} to
// sign something else (for tests that need a wrong signature).
//
// Key: $POSTERN_UPDATE_KEY_PEM, else ~/.postern-release/update-signing.key (PEM, PKCS#8 Ed25519).
// Release feeds are written by the release tooling (scripts/release), not by this script.
import { createPrivateKey, createPublicKey, sign } from 'node:crypto';
import { readFileSync, writeFileSync } from 'node:fs';
import { homedir } from 'node:os';
import { join, basename } from 'node:path';

const [input, output] = process.argv.slice(2);
if (!input || !output) {
  console.error('usage: sign-test-feed.mjs <in.json> <out-latest.json>');
  process.exit(2);
}
const pem = process.env.POSTERN_UPDATE_KEY_PEM || readFileSync(join(homedir(), '.postern-release', 'update-signing.key'), 'utf8');
const key = createPrivateKey(pem);
const pub = createPublicKey(key).export({ format: 'der', type: 'spki' }).subarray(-32).toString('base64');

const message = (file, sha512) => Buffer.from(`postern-update:v1\n${basename(file)}\n${sha512}`, 'utf8');
const spec = JSON.parse(readFileSync(input, 'utf8'));
const files = {};
for (const [target, e] of Object.entries(spec.files)) {
  const out = { file: e.file, size: e.size, sha512: e.sha512 };
  if (e.sig !== false) {
    const what = e.sigOf ?? e;
    out.sig = sign(null, message(what.file, what.sha512), key).toString('base64');
  }
  files[target] = out;
}
const manifest = { schema: 1, version: spec.version, date: spec.date ?? new Date().toISOString(), notes: spec.notes ?? '', files };
writeFileSync(output, JSON.stringify(manifest, null, 2) + '\n');
console.error(`signed ${Object.keys(files).length} file(s) for ${spec.version} with key ${pub}`);
