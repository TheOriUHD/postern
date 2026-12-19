import { formatBytes } from "@postern/core";
import type { CloudLink, Mailbox, Upload } from "@postern/protocol";
import { Dialog } from "../../components/ui";
import { plural, t } from "../../lib/i18n";
import { allowCloudLabel, canAsk, hasExtra } from "../mailboxes/extras";

/**
 * Large files as OneDrive / Google Drive links (capability "cloudLinks", Mailbox.extras
 * "cloudFiles"): instead of only refusing a file that is too big, the composer offers to put it
 * in the account's own cloud storage and send a link.
 */

const esc = (s: string) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");

/** The paragraph that goes into the message: `<a href>{filename}</a> ({size})`. */
export function cloudLinkHtml(link: CloudLink): string {
  const org = link.scope === "organization" ? esc(t(" – only people in your organization can open it")) : "";
  return `<p><a href="${esc(link.url)}">${esc(link.filename)}</a> (${esc(formatBytes(link.size))})${org}</p>`;
}

/** Can this mailbox send big files as links now (granted), or after a new consent (available)? */
export function cloudOffer(mb: Mailbox | undefined, capable: boolean): "granted" | "available" | null {
  if (!capable || !mb) return null;
  if (hasExtra(mb, "cloudFiles")) return "granted";
  return canAsk(mb, "cloudFiles") && (mb.provider === "gmail" || mb.provider === "microsoft") ? "available" : null;
}

/**
 * Which of `files` fit next to what is attached already (`limit` bytes in all), and which are
 * too big. A file that fits on its own but not next to the others counts as too big.
 */
export function splitBySize(files: File[], attached: readonly Upload[], limit: number | undefined): { fit: File[]; big: File[] } {
  if (!limit) return { fit: files, big: [] };
  let total = attached.reduce((n, a) => n + (a.size || 0), 0);
  const fit: File[] = [];
  const big: File[] = [];
  for (const f of files) {
    if (total + f.size > limit) big.push(f);
    else {
      fit.push(f);
      total += f.size;
    }
  }
  return { fit, big };
}

export function BigFilesDialog({ files, limit, mb, offer, onLink, onAllow, onClose }: { files: File[]; limit: number; mb: Mailbox; offer: "granted" | "available"; onLink: () => void; onAllow: () => void; onClose: () => void }) {
  const one = files.length === 1 ? files[0]! : null;
  return (
    <Dialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={one ? t("{name} is too large to attach", { name: one.name }) : plural(files.length, "{n} file is too large to attach", "{n} files are too large to attach")}
      description={
        offer === "granted"
          ? t("Messages can carry up to {limit} of files. Share it as a link instead: it goes to your {service} and the message gets a link to it.", { limit: formatBytes(limit), service: mb.provider === "gmail" ? "Google Drive" : "OneDrive" })
          : t("Messages can carry up to {limit} of files. Allow {service} links to send large files as a link instead.", { limit: formatBytes(limit), service: mb.provider === "gmail" ? "Google Drive" : "OneDrive" })
      }
      footer={
        <>
          <button type="button" className="btn" onClick={onClose}>
            {t("Cancel")}
          </button>
          {offer === "granted" ? (
            <button type="button" className="btn btn-primary" onClick={onLink} autoFocus>
              {t("Share as a link")}
            </button>
          ) : (
            <button type="button" className="btn btn-primary" onClick={onAllow} autoFocus>
              {allowCloudLabel(mb)}
            </button>
          )}
        </>
      }
    />
  );
}
