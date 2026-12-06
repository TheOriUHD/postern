import type { HubUpdateStatus } from "@postern/protocol";
import { useEffect, useRef, useState } from "react";
import { toast } from "sonner";
import { useDateFormat } from "../../app/hooks";
import { useMC } from "../../app/session";
import { cx, Segmented, Switch } from "../../components/ui";
import { t } from "../../lib/i18n";
import { errorMessage, Loaded, Row, Section, useLoad } from "./common";
import { CHANNELS, updateView } from "./updateModel";

/** How often the page asks while something is under way, and while the Hub restarts. */
const POLL_MS = 3000;

/** Settings › Admin › Updates: the Hub's version, the newest one, and how it gets there. */
export function UpdatesSection() {
  const mc = useMC();
  const fmt = useDateFormat();
  const updates = useLoad<HubUpdateStatus>(() => mc.api.admin.updates(), [mc]);
  const [busy, setBusy] = useState<string | null>(null);
  // The version an install started from: once the Hub answers with another, it has restarted.
  const installingFrom = useRef<string | null>(null);

  const st = updates.data;
  const view = st ? updateView(st, (iso) => fmt.future(iso)) : null;
  const restarting = !!installingFrom.current && !!updates.error;

  useEffect(() => {
    if (!view?.poll && !installingFrom.current) return;
    const id = setTimeout(updates.reload, POLL_MS);
    return () => clearTimeout(id);
  });

  useEffect(() => {
    if (!st || !installingFrom.current) return;
    if (st.current !== installingFrom.current) {
      toast(t("Your Hub now runs version {version}", { version: st.current }));
      installingFrom.current = null;
    } else if (st.state === "failed" || (st.state === "idle" && !st.available)) installingFrom.current = null;
  }, [st]);

  const run = async (what: string, fn: () => Promise<HubUpdateStatus>, failed: string) => {
    setBusy(what);
    try {
      const next = await fn();
      updates.setData(() => next);
      return next;
    } catch (e) {
      toast.error(t("{what} {reason}", { what: failed, reason: errorMessage(e) }));
      return null;
    } finally {
      setBusy(null);
    }
  };

  return (
    <Section title={t("Updates")}>
      <Loaded load={restarting ? { ...updates, error: null } : updates} what={t("the update status")}>
        {(s) => {
          const v = view ?? updateView(s, (iso) => fmt.future(iso));
          return (
            <>
              <Row
                label={t("Version {version}", { version: s.current })}
                description={
                  <span className={cx("update-status", `tone-${restarting ? "muted" : v.tone}`)} role="status">
                    {restarting ? t("Your Hub is restarting…") : v.text}
                    {!restarting && v.detail && (
                      <>
                        <br />
                        {v.detail}
                      </>
                    )}
                    {s.latest?.notes && s.available && (
                      <>
                        {" "}
                        <a href={s.latest.notes} target="_blank" rel="noreferrer noopener">
                          {t("What's new")}
                        </a>
                      </>
                    )}
                  </span>
                }
              >
                <div className="inline-controls">
                  <button
                    type="button"
                    className="btn btn-sm btn-ghost"
                    disabled={!!busy || v.poll}
                    onClick={() => void run("check", () => mc.api.admin.checkUpdates(), t("Couldn't check for updates."))}
                  >
                    {t("Check now")}
                  </button>
                  {v.canUpdateNow && (
                    <button
                      type="button"
                      className="btn btn-sm btn-primary"
                      disabled={!!busy}
                      onClick={async () => {
                        const from = s.current;
                        if (await run("install", () => mc.api.admin.installUpdate(), t("The update didn't start."))) installingFrom.current = from;
                      }}
                    >
                      {t("Update now")}
                    </button>
                  )}
                </div>
              </Row>
              {v.showAuto && (
                <Row label={t("Update automatically")} description={t("New versions install when nobody is sending mail. Apps show that the Hub is updating.")}>
                  <Switch
                    checked={s.auto}
                    disabled={!s.canInstall || busy === "auto"}
                    label={t("Update automatically")}
                    onChange={(auto) => void run("auto", () => mc.api.admin.setUpdates({ auto }), t("That wasn't saved."))}
                  />
                </Row>
              )}
              <Row label={t("Channel")} description={t("Beta gets new versions first. They can have rough edges.")}>
                <Segmented
                  label={t("Channel")}
                  value={s.channel}
                  onChange={(channel) => void run("channel", () => mc.api.admin.setUpdates({ channel }), t("That wasn't saved."))}
                  options={CHANNELS.map((c) => ({ value: c.value, label: c.label() }))}
                />
              </Row>
              {v.howTo && (
                <Row label={t("How to update")} description={t("This Hub can't update itself. To update it:")} stack>
                  <code className="mono">{v.howTo}</code>
                </Row>
              )}
            </>
          );
        }}
      </Loaded>
    </Section>
  );
}
