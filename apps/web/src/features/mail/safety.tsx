import { siteDomainOf } from "@postern/core";
import type { ID, Message, MessageBody } from "@postern/protocol";
import { BadgeCheck } from "lucide-react";
import { useState, type ReactNode } from "react";
import { useCollection, useSettings } from "../../app/hooks";
import { useMC } from "../../app/session";
import { useConfirm } from "../../components/confirm";
import { Avatar, Tip } from "../../components/ui";
import { formatCount, N_, t } from "../../lib/i18n";
import { useThreadActions } from "./actions";

/** Logos seen to fail on this page (bad SVG, gone): initials from then on, without trying again. */
const brokenLogos = new Set<string>();

/**
 * The sender's picture in a message header: the brand logo (BIMI) when the message passed DMARC
 * for its domain and the domain publishes one, with a check mark when a Verified Mark
 * Certificate backs it; otherwise the initials. A logo that doesn't load falls back silently.
 */
export function SenderAvatar({ m, size }: { m: Message; size: number }) {
  const mc = useMC();
  const logo = m.brand?.logo;
  const [failed, setFailed] = useState(() => !!logo && brokenLogos.has(logo));
  if (!logo || failed) return <Avatar address={m.from} size={size} />;
  // Hub-relative ("/api/v1/proxy/bimi?…"): from the Hub this app talks to.
  const src = logo.startsWith("/") ? mc.api.url(logo) : logo;
  const domain = siteDomainOf(m.from.email) || m.from.email;
  const img = (
    <span className="avatar avatar-brand" style={{ "--size": `${size}px` } as React.CSSProperties}>
      <img
        src={src}
        alt=""
        width={size}
        height={size}
        draggable={false}
        referrerPolicy="no-referrer"
        onError={() => {
          brokenLogos.add(logo);
          setFailed(true);
        }}
      />
      {m.brand?.verified && <BadgeCheck className="avatar-verified" aria-hidden />}
    </span>
  );
  if (!m.brand?.verified) return <span aria-hidden>{img}</span>;
  const label = t("Verified sender: {domain}", { domain });
  return (
    <Tip label={label}>
      <span className="avatar-brand-wrap" role="img" aria-label={label}>
        {img}
      </span>
    </Tip>
  );
}

const TRACKERS_NAMED = [N_("Blocked {n} tracker: {names}"), N_("Blocked {n} trackers: {names}")] as const;
const TRACKERS = [N_("Blocked {n} tracker"), N_("Blocked {n} trackers")] as const;
const LINKS = [N_("{n} link cleaned"), N_("{n} links cleaned")] as const;

const pick = (n: number, forms: readonly [string, string]) => (new Intl.PluralRules("en").select(n) === "one" ? forms[0] : forms[1]);

/**
 * "Blocked 3 trackers: Mailchimp, HubSpot · 2 links cleaned". Null when nothing was blocked or
 * cleaned. Trackers stay blocked when the pictures are loaded, so this shows then too.
 */
export function privacyText(body: Pick<MessageBody, "trackersBlocked" | "trackers" | "linksCleaned">): string | null {
  const parts: string[] = [];
  const n = body.trackersBlocked;
  if (n > 0) {
    const names = (body.trackers ?? []).filter(Boolean);
    parts.push(names.length ? t(pick(n, TRACKERS_NAMED), { n: formatCount(n), names: names.join(", ") }) : t(pick(n, TRACKERS), { n: formatCount(n) }));
  }
  const links = body.linksCleaned ?? 0;
  if (links > 0) parts.push(t(pick(links, LINKS), { n: formatCount(links) }));
  return parts.length ? parts.join(" · ") : null;
}

/**
 * "Report phishing": asks first (the report can't be taken back), then moves the conversation to
 * Spam like "Report spam" (Undo brings it back). Microsoft mailboxes report to Microsoft; others
 * forward it to the address in Settings → Privacy when one is set.
 */
export function useReportPhishing(): [(threadIds: ID[], mailboxIds: readonly ID[]) => void, ReactNode] {
  const [confirm, dialog] = useConfirm();
  const actions = useThreadActions();
  const settings = useSettings();
  const mailboxes = useCollection("mailbox");
  const ask = (threadIds: ID[], mailboxIds: readonly ID[]) => {
    const reported = !!settings.phishingReportAddress?.trim() || mailboxIds.some((id) => mailboxes.get(id)?.provider === "microsoft");
    confirm({
      title: threadIds.length > 1 ? t("Report these conversations as phishing?") : t("Report this message as phishing?"),
      description: reported ? t("It moves to Spam and is reported.") : t("It moves to Spam."),
      confirmLabel: t("Report phishing"),
      run: () => actions.reportPhishing(threadIds),
    });
  };
  return [ask, dialog];
}
