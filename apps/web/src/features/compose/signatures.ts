import type { Identity, Signature, SignaturePlacement } from "@postern/protocol";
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
