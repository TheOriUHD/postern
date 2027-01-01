import type { Folder, ID } from "@postern/protocol";
import { Command } from "cmdk";
import { Check, Folder as FolderIcon, FolderPlus, Plus } from "lucide-react";
import { Dialog as RDialog } from "radix-ui";
import { useMemo, useState } from "react";
import { toast } from "sonner";
import { useCollection, useSettings, useSorted } from "../../app/hooks";
import { Keys } from "../../components/ui";
import { useMC } from "../../app/session";
import { ui } from "../../app/ui";
import { errorText } from "../../lib/errors";
import { plural, t } from "../../lib/i18n";
import { COLOR_SWATCHES } from "../settings/common";
import { WhenPicker } from "../compose/WhenPicker";
import { useThreadActions } from "./actions";
import { folderLabel, isMoveTarget, readRecents, recentTargets } from "./folderModel";
import { FolderDialogs, folderUi, useFolderOps } from "./FolderMenu";
import { refocusMail } from "./focus";
import { rowSummary, rowThreadId } from "./rows";
import { wordPrefixScore } from "./searchModel";

function Shell({ title, children, onClose }: { title: string; children: React.ReactNode; onClose: () => void }) {
  return (
    <RDialog.Root open onOpenChange={(o) => !o && onClose()}>
      <RDialog.Portal>
        <RDialog.Overlay className="dialog-overlay picker-overlay" />
        <RDialog.Content className="picker" aria-describedby={undefined} onCloseAutoFocus={() => refocusMail()}>
          <RDialog.Title className="sr-only">{title}</RDialog.Title>
          {children}
        </RDialog.Content>
      </RDialog.Portal>
    </RDialog.Root>
  );
}

function MovePicker({ ids, onDone }: { ids: ID[]; onDone: () => void }) {
  const mc = useMC();
  const actions = useThreadActions();
  const ops = useFolderOps();
  const folders = useSorted("folder");
  const folderMap = useCollection("folder");
  const mailboxes = useSorted("mailbox");
  const [q, setQ] = useState("");
  const [busy, setBusy] = useState(false);
  const [recents] = useState(readRecents);
  // The conversations' own mailboxes first; the others follow (moving there copies the mail over).
  const own = useMemo(() => new Set(ids.flatMap((id) => rowSummary(mc.store, id)?.mailboxIds ?? [])), [ids, mc]);
  const groups = useMemo(() => [...mailboxes].sort((a, b) => Number(own.has(b.id)) - Number(own.has(a.id))), [mailboxes, own]);
  const recent = useMemo(() => recentTargets(recents, folderMap), [recents, folderMap]);
  const home = groups.find((m) => own.has(m.id)) ?? groups[0];
  const name = q.trim();
  const exact = !!home && folders.some((f) => f.mailboxId === home.id && !f.parentId && f.name.toLowerCase() === name.toLowerCase());
  const byId = new Map(mailboxes.map((m) => [m.id, m]));
  const move = (folderId: ID) => {
    actions.move(ids, folderId);
    onDone();
  };
  const create = async () => {
    if (!home || busy) return;
    if (!name) {
      // No name typed yet: ask for one, then move there.
      onDone();
      folderUi.set({ dialog: { kind: "create", mailboxId: home.id, then: (f) => actions.move(ids, f.id) } });
      return;
    }
    setBusy(true);
    try {
      const f = await ops.create(home.id, name);
      move(f.id);
    } catch (e) {
      toast.error(t("Couldn't create the folder. {reason}", { reason: errorText(e) }));
    } finally {
      setBusy(false);
    }
  };
  const item = (f: Folder, key: string) => {
    const mb = byId.get(f.mailboxId);
    return (
      <Command.Item key={key} value={`${key} ${folderLabel(f)} ${f.path} ${mb?.email ?? ""}`} className="cmdk-item" onSelect={() => move(f.id)}>
        <span className="dot" style={{ "--dot": mb?.color } as React.CSSProperties} />
        <FolderIcon className="cmdk-icon" style={f.color ? { color: f.color } : undefined} />
        <span style={{ flex: 1, minWidth: 0 }}>{folderLabel(f)}</span>
        {key.startsWith("recent") && mailboxes.length > 1 && <span className="cmdk-meta">{mb?.email}</span>}
      </Command.Item>
    );
  };
  return (
    <Command className="cmdk" label={t("Move to folder")} loop filter={(value, search) => (value.startsWith("new-folder") ? 1 : wordPrefixScore(value, search))}>
      <Command.Input className="cmdk-input" placeholder={t("Move to folder…")} autoFocus value={q} onValueChange={setQ} />
      <Command.List className="cmdk-list">
        <Command.Empty className="cmdk-empty">{t("No folder with that name")}</Command.Empty>
        {recent.length > 0 && !name && (
          <Command.Group heading={t("Recent")} className="cmdk-group">
            {recent.map((f) => item(f, `recent:${f.id}`))}
          </Command.Group>
        )}
        {groups.map((mb) => (
          <Command.Group key={mb.id} heading={own.has(mb.id) || !own.size ? mb.email : t("{email} (copies the mail there)", { email: mb.email })} className="cmdk-group">
            {folders.filter((f) => f.mailboxId === mb.id && isMoveTarget(f)).map((f) => item(f, f.id))}
          </Command.Group>
        ))}
        {home && !exact && (
          <Command.Group className="cmdk-group">
            <Command.Item value="new-folder" className="cmdk-item" disabled={busy} onSelect={() => void create()}>
              <FolderPlus className="cmdk-icon" />
              <span style={{ flex: 1, minWidth: 0 }}>{name ? t("New folder “{name}”", { name }) : t("New folder…")}</span>
              {mailboxes.length > 1 && <span className="cmdk-meta">{home.email}</span>}
            </Command.Item>
          </Command.Group>
        )}
      </Command.List>
    </Command>
  );
}

function TagPicker({ ids, onDone }: { ids: ID[]; onDone: () => void }) {
  const mc = useMC();
  const actions = useThreadActions();
  const tags = useSorted("tag");
  const settings = useSettings();
  // Tags 1–9 toggle with the number keys (not while shortcuts are off).
  const digits = settings.shortcuts !== "off";
  const [q, setQ] = useState("");
  const has = (tagId: ID) => ids.every((id) => mc.store.get("thread", rowThreadId(mc.store, id))?.tagIds.includes(tagId));
  const exact = tags.some((tg) => tg.name.toLowerCase() === q.trim().toLowerCase());
  const create = async () => {
    const name = q.trim();
    if (!name) return;
    try {
      // The same colours as Settings → Tags.
      const tag = await mc.api.tags.create({ name, color: COLOR_SWATCHES[tags.length % COLOR_SWATCHES.length]! });
      mc.store.upsert("tag", tag);
      actions.tag(ids, tag.id, true);
      onDone();
    } catch (e) {
      toast.error(t("Couldn't create the tag. {reason}", { reason: errorText(e) }));
    }
  };
  return (
    <Command className="cmdk" label={t("Tag")} loop filter={wordPrefixScore}>
      <Command.Input className="cmdk-input" placeholder={t("Tag with…")} autoFocus value={q} onValueChange={setQ} />
      <Command.List className="cmdk-list">
        <Command.Empty className="cmdk-empty">{tags.length ? t("No tag with that name") : t("No tags yet. Type a name to create one.")}</Command.Empty>
        {tags.map((tg, i) => (
          <Command.Item
            key={tg.id}
            value={tg.name}
            className="cmdk-item"
            onSelect={() => {
              actions.tag(ids, tg.id, !has(tg.id));
              onDone();
            }}
          >
            <span className="dot" style={{ "--dot": tg.color } as React.CSSProperties} />
            <span style={{ flex: 1 }}>{tg.name}</span>
            {has(tg.id) && <Check className="cmdk-icon" />}
            {digits && i < 9 && <Keys keys={String(i + 1)} className="cmdk-key" />}
          </Command.Item>
        ))}
        {q.trim() && !exact && (
          <Command.Item value={`create ${q}`} className="cmdk-item" onSelect={() => void create()}>
            <Plus className="cmdk-icon" />
            {t("Create tag “{name}”", { name: q.trim() })}
          </Command.Item>
        )}
      </Command.List>
    </Command>
  );
}

export function Pickers() {
  return (
    <>
      <FolderDialogs />
      <PickerShell />
    </>
  );
}

function PickerShell() {
  const picker = ui.useStore((s) => s.picker);
  const actions = useThreadActions();
  if (!picker) return null;
  const close = () => ui.set({ picker: null });
  const { kind, threadIds } = picker;
  const n = threadIds.length;
  const titles: Record<typeof kind, string> = {
    snooze: n > 1 ? plural(n, "Snooze {n} conversation", "Snooze {n} conversations") : t("Snooze"),
    followUp: t("Set a follow-up"),
    move: n > 1 ? plural(n, "Move {n} conversation to a folder", "Move {n} conversations to a folder") : t("Move to folder"),
    tag: n > 1 ? plural(n, "Tag {n} conversation", "Tag {n} conversations") : t("Tag"),
    flagDue: t("Due date"),
  };
  return (
    <Shell title={titles[kind]} onClose={close}>
      {kind === "snooze" && (
        <WhenPicker
          title={threadIds.length > 1 ? plural(threadIds.length, "Snooze {n} conversation until…", "Snooze {n} conversations until…") : t("Snooze until…")}
          presets="snooze"
          onPick={(d, label) => {
            close();
            actions.snooze(threadIds, d, label);
          }}
        />
      )}
      {kind === "followUp" && (
        <WhenPicker
          title={t("Remind me if nobody has replied by…")}
          presets="followUp"
          onPick={(d, label) => {
            close();
            actions.followUp(threadIds, d, label);
          }}
        />
      )}
      {kind === "flagDue" && (
        <WhenPicker
          title={t("Flag due on…")}
          presets="due"
          onPick={(d, label) => {
            close();
            actions.flagWith(threadIds, { dueAt: d.toISOString() }, t("Due {when}", { when: label }));
          }}
        />
      )}
      {kind === "move" && <MovePicker ids={threadIds} onDone={close} />}
      {kind === "tag" && <TagPicker ids={threadIds} onDone={close} />}
    </Shell>
  );
}
