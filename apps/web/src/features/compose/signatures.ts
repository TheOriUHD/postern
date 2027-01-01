import type { ID, Identity, LibrarySignature, Signature, SignaturePlacement } from "@postern/protocol";
import { t } from "../../lib/i18n";

/** At most this many signatures per address (the Hub's limit). */
export const MAX_SIGNATURES = 20;

/** A new signature id: [a-z0-9_]{1,40}, made here so a list can be edited before it is saved. */
export function newSignatureId(): string {
  const bytes = new Uint8Array(8);
  crypto.getRandomValues(bytes);
  return `sig_${[...bytes].map((b) => (b % 36).toString(36)).join("")}`;
}

/**
 * An address's signatures. An older Hub knows only one signature per address: it is shown as a
 * list of one (or none when it is empty).
 */
export function identitySignatures(identity: Pick<Identity, "signatures" | "signatureHtml">): Signature[] {
  if (identity.signatures) return identity.signatures;
  return identity.signatureHtml ? [{ id: "sig_main", name: t("Signature"), html: identity.signatureHtml }] : [];
}

/** What the settings edit for one address. */
export interface SignatureSettings {
  signatures: Signature[];
  /** "" = none. */
  newId: string;
  replyId: string;
  placement: SignaturePlacement;
}

/** The settings as the Hub has them (an older Hub: its one signature for both). */
export function signatureSettings(identity: Identity): SignatureSettings {
  const signatures = identitySignatures(identity);
  if (!identity.signatures) {
    const only = signatures[0]?.id ?? "";
    return { signatures, newId: only, replyId: only, placement: "above" };
  }
  const known = (id: string | undefined) => (id && signatures.some((s) => s.id === id) ? id : "");
  return { signatures, newId: known(identity.signatureNewId), replyId: known(identity.signatureReplyId), placement: identity.signaturePlacement === "below" ? "below" : "above" };
}

/**
 * The PATCH for the settings. A Hub with several signatures takes the whole list; an older one
 * only the new-mail signature (`signatureHtml`). An empty signature is still a signature (the
 * Hub keeps it); one chosen for nothing is fine too. Choices that name no listed signature become "".
 */
export function signaturePatch(s: SignatureSettings, hubHasList: boolean): Partial<Identity> {
  const signatures = s.signatures.map((x) => ({ id: x.id, name: x.name.trim() || t("Signature"), html: x.html === "<p></p>" ? "" : x.html }));
  const has = (id: string) => (signatures.some((x) => x.id === id) ? id : "");
  if (!hubHasList) return { signatureHtml: signatures.find((x) => x.id === s.newId)?.html ?? "" };
  return { signatures, signatureNewId: has(s.newId), signatureReplyId: has(s.replyId), signaturePlacement: s.placement };
}

// ───────────────────────────── the library (capability "signatureLibrary") ──

/** What an address is assigned: "new" for new mail, "reply" for replies and forwards. */
export type SignatureUse = "new" | "reply";

export const assignedId = (identity: Identity, use: SignatureUse): string => (use === "new" ? identity.signatureNewId : identity.signatureReplyId) ?? "";

/** The addresses that use a signature, and for what. */
export function usedBy(identities: readonly Identity[], id: ID): Array<{ identity: Identity; new: boolean; reply: boolean }> {
  return identities.map((identity) => ({ identity, new: assignedId(identity, "new") === id, reply: assignedId(identity, "reply") === id })).filter((u) => u.new || u.reply);
}

/** A sender's choices in the composer: the whole library, the assigned one first. */
export function signatureChoices(library: readonly LibrarySignature[], identity: Identity, use: SignatureUse): Signature[] {
  const first = assignedId(identity, use);
  return [...library.filter((s) => s.id === first), ...library.filter((s) => s.id !== first)];
}

/** A name no other signature has yet: "Signature", "Signature 2", … */
export function freeSignatureName(library: readonly Pick<Signature, "name">[], wanted: string): string {
  const taken = new Set(library.map((s) => s.name.toLowerCase()));
  if (!taken.has(wanted.toLowerCase())) return wanted;
  let n = 2;
  while (taken.has(`${wanted} ${n}`.toLowerCase())) n++;
  return `${wanted} ${n}`;
}

/** The PATCH for one address after "Used by" changed: null when nothing does. */
export function assignmentPatch(identity: Identity, id: ID, want: { new: boolean; reply: boolean }): Partial<Identity> | null {
  const patch: Partial<Identity> = {};
  for (const use of ["new", "reply"] as const) {
    const has = assignedId(identity, use) === id;
    if (want[use] === has) continue;
    const value = want[use] ? id : "";
    if (use === "new") patch.signatureNewId = value;
    else patch.signatureReplyId = value;
  }
  return Object.keys(patch).length ? patch : null;
}
