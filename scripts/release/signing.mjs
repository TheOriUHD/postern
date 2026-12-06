/**
 * Update signatures (docs/dev/UPDATES.md › Signing). One Ed25519 key pair: the private key stays off the repository
 * (~/.postern-release/update-signing.key, or the PEM text in POSTERN_UPDATE_KEY_PEM for CI), the public key is built
 * into every client and kept in deploy/updates/update-signing.pub (raw 32 bytes, base64).
 *
 * The signed message is the UTF-8 bytes of `postern-update:v1\n<file name, no folder>\n<sha512 of the file, base64>`.
 */
import { createHash, createPrivateKey, createPublicKey, sign, verify } from 'node:crypto';
import { createReadStream, readFileSync } from 'node:fs';
import { homedir } from 'node:os';
import { basename, join } from 'node:path';

export const DEFAULT_KEY = join(homedir(), '.postern-release', 'update-signing.key');
export const PREFIX = 'postern-update:v1';

/** The DER prefix of an Ed25519 public key (SubjectPublicKeyInfo); the 32 raw key bytes follow it. */
const SPKI_PREFIX = Buffer.from('302a300506032b6570032100', 'hex');

export function signedMessage(fileName, sha512) {
  if (fileName.includes('/') || fileName.includes('\\')) throw new Error(`a file name, not a path: ${fileName}`);
  return Buffer.from(`${PREFIX}\n${fileName}\n${sha512}`, 'utf8');
}

/** The file's sha512 (base64) and size, read as a stream (packages are hundreds of MB). */
export function hashFile(path) {
  return new Promise((resolve, reject) => {
    const hash = createHash('sha512');
    let size = 0;
    createReadStream(path)
      .on('data', (chunk) => {
        hash.update(chunk);
        size += chunk.length;
      })
      .on('error', reject)
      .on('end', () => resolve({ sha512: hash.digest('base64'), size }));
  });
}

/** Where the key comes from, for messages (never the key itself). */
export function keySource(env = process.env) {
  if (env.POSTERN_UPDATE_KEY_PEM) return 'POSTERN_UPDATE_KEY_PEM';
  return env.POSTERN_UPDATE_KEY ?? DEFAULT_KEY;
}

/** The private signing key: POSTERN_UPDATE_KEY_PEM (its text), else the file POSTERN_UPDATE_KEY or the default one. */
export function loadKey(env = process.env) {
  const pem = env.POSTERN_UPDATE_KEY_PEM;
  const key = createPrivateKey(pem ? pem.replace(/\\n/g, '\n') : readFileSync(env.POSTERN_UPDATE_KEY ?? DEFAULT_KEY, 'utf8'));
  if (key.asymmetricKeyType !== 'ed25519') throw new Error(`the update-signing key is ${key.asymmetricKeyType}, not ed25519`);
  return key;
}

/** The raw public key (base64) that belongs to a private key. */
export function publicKeyOf(privateKey) {
  return createPublicKey(privateKey).export({ format: 'der', type: 'spki' }).subarray(SPKI_PREFIX.length).toString('base64');
}

/** The public key the clients ship: deploy/updates/update-signing.pub. */
export function readPublicKey(path) {
  const text = readFileSync(path, 'utf8').trim();
  if (Buffer.from(text, 'base64').length !== 32) throw new Error(`${path} does not hold a raw Ed25519 public key (32 bytes, base64)`);
  return text;
}

/** The base64 signature of one package. */
export function signPackage(privateKey, fileName, sha512) {
  return sign(null, signedMessage(basename(fileName), sha512), privateKey).toString('base64');
}

/** Whether `signature` is `publicKey`'s (raw, base64) signature over that file name and hash. Never throws. */
export function isSigned(publicKey, fileName, sha512, signature) {
  try {
    const raw = Buffer.from(publicKey, 'base64');
    if (raw.length !== 32) return false;
    const key = createPublicKey({ key: Buffer.concat([SPKI_PREFIX, raw]), format: 'der', type: 'spki' });
    return verify(null, signedMessage(fileName, sha512), key, Buffer.from(String(signature).trim(), 'base64'));
  } catch {
    return false;
  }
}
