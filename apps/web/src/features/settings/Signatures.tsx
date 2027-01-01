import type { ID, Identity, LibrarySignature } from "@postern/protocol";
import { Copy, Ellipsis, Pencil, Plus, Signature as SignatureIcon, TextCursorInput, Trash2 } from "lucide-react";
import { lazy, Suspense, useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { toast } from "sonner";
import { useHasCapability, useSingleton, useSorted } from "../../app/hooks";
import { useMC } from "../../app/session";
import { useConfirm } from "../../components/confirm";
import { Dialog, Menu, MenuContent, MenuItem, MenuTrigger, Spinner } from "../../components/ui";
import { N_, t } from "../../lib/i18n";
import { sanitizeHtml } from "../../lib/sanitize";
import { useShownSignature } from "../compose/signaturePictures";
import { assignedId, assignmentPatch, freeSignatureName, usedBy, type SignatureUse } from "../compose/signatures";
import { useSignatureLibrary } from "../compose/useSignatureLibrary";
import { errorMessage, Page, Row, savedToast, Section } from "./common";

const SignatureBodyEditor = lazy(() => import("./RichEditors").then((m) => ({ default: m.SignatureBodyEditor })));

// ───────────────────────────── starting points ──

export type Start = "empty" | "closing" | "company" | "handwritten";

const STARTS: ReadonlyArray<{ key: Start; label: string }> = [
  { key: "closing", label: N_("Name and closing line") },
  { key: "company", label: N_("Company") },
  { key: "handwritten", label: N_("Handwritten") },
  { key: "empty", label: N_("Empty") },
];

const escape = (s: string) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");

/** Plain, ordinary text to change: no placeholders that fill themselves in. */
function startHtml(start: Start, name: string): string {
  const me = escape(name.trim() || t("Your name"));
  switch (start) {
    case "closing":
      return `<p>${escape(t("Kind regards"))}<br>${me}</p>`;
    case "company":
      return `<p><strong>${me}</strong><br>${escape(t("Your role"))}</p><p>${escape(t("Company name"))}<br>${escape(t("Phone number"))}<br>${escape(t("www.example.com"))}</p><p>${escape(t("Legal notice: registered office, register number, managing directors"))}</p>`;
    case "handwritten":
      return `<p>${me}</p>`;
    default:
      return "";
  }
}

const startName = (start: Start) => (start === "company" ? t("Company") : start === "handwritten" ? t("Handwritten") : t("Signature"));

// ───────────────────────────── preview ──

/** The signature as a recipient sees it, on white paper, scaled to fit its box. */
export function SignaturePreview({ html }: { html: string }) {
  const mc = useMC();
  // Cleaned first: the addresses shown here (object URLs) would not survive the cleaning.
  const shown = useShownSignature(mc, useMemo(() => sanitizeHtml(html), [html]));
  const box = useRef<HTMLDivElement>(null);
  const inner = useRef<HTMLDivElement>(null);
  const [fitted, setFitted] = useState({ scale: 0.8, height: 40 });
  useLayoutEffect(() => {
    const b = box.current;
    const el = inner.current;
    if (!b || !el) return;
    const fit = () => {
      if (!el.scrollWidth || !el.scrollHeight) return;
      // As tall as the signature asks for, up to the room a row has: a single word is no big white box.
      const scale = Math.min(0.8, (b.clientWidth - 16) / el.scrollWidth, 76 / el.scrollHeight);
      setFitted({ scale, height: Math.max(40, Math.ceil(el.scrollHeight * scale) + 12) });
    };
    fit();
    const ro = typeof ResizeObserver === "function" ? new ResizeObserver(fit) : null;
    ro?.observe(el);
    ro?.observe(b);
    return () => ro?.disconnect();
  }, [shown]);
  return (
    <div className="sig-card" ref={box} style={{ height: fitted.height }} aria-hidden>
      {html ? <div className="sig-card-in" ref={inner} style={{ transform: `scale(${fitted.scale})` }} dangerouslySetInnerHTML={{ __html: shown }} /> : <span className="sig-card-empty">{t("Empty")}</span>}
    </div>
  );
}

// ───────────────────────────── the editor ──

export interface EditorRequest {
  /** The signature to edit; missing for a new one. */
  signature?: LibrarySignature;
  start?: Start;
  /** For a new one: ticked in "Used by" from the start. */
  assign?: { identityId: ID; use: SignatureUse };
}

type Uses = Record<ID, { new: boolean; reply: boolean }>;

export function SignatureDialog({ request, onClose }: { request: EditorRequest; onClose: () => void }) {
  const mc = useMC();
  const library = useSorted("signature");
  const identities = useSorted("identity");
  const user = useSingleton("user");
  const sg = request.signature;
  const [name, setName] = useState(() => sg?.name ?? freeSignatureName(library, startName(request.start ?? "empty")));
  const [initial] = useState(() => sg?.html ?? startHtml(request.start ?? "empty", user?.name ?? ""));
  const html = useRef(initial);
  const [dirty, setDirty] = useState(!sg);
  const [uploading, setUploading] = useState(false);
  const [busy, setBusy] = useState(false);
  const [uses, setUses] = useState<Uses>(() =>
    Object.fromEntries(
      identities.map((i) => [
        i.id,
        {
          new: (!!sg && assignedId(i, "new") === sg.id) || (request.assign?.identityId === i.id && request.assign.use === "new"),
          reply: (!!sg && assignedId(i, "reply") === sg.id) || (request.assign?.identityId === i.id && request.assign.use === "reply"),
        },
      ]),
    ),
  );
  const users = Object.values(uses).filter((u) => u.new || u.reply).length;
  const all = identities.length > 0 && identities.every((i) => uses[i.id]?.new && uses[i.id]?.reply);
  const set = (id: ID, use: SignatureUse, on: boolean) => {
    setDirty(true);
    setUses((u) => ({ ...u, [id]: { ...(u[id] ?? { new: false, reply: false }), [use]: on } }));
  };

  const save = async () => {
    if (busy || uploading) return;
    setBusy(true);
    try {
      const input = { name: name.trim() || t("Signature"), html: html.current };
      const saved = sg ? await mc.api.signatures.update(sg.id, input) : await mc.api.signatures.create(input);
      mc.store.upsert("signature", saved);
      for (const i of identities) {
        const patch = assignmentPatch(i, saved.id, uses[i.id] ?? { new: false, reply: false });
        if (patch) mc.store.upsert("identity", await mc.api.identities.update(i.id, patch));
      }
      savedToast(t("Signature saved"));
      onClose();
    } catch (e) {
      toast.error(t("The signature wasn't saved. {reason}", { reason: errorMessage(e) }));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog
      open
      onOpenChange={(o) => !o && !busy && onClose()}
      outsideClose={false}
      wide
      className="sig-dialog"
      title={sg ? t("Edit signature") : t("New signature")}
      description={users > 1 ? t("Changes apply everywhere this signature is used.") : undefined}
      footer={
        <>
          <button type="button" className="btn" onClick={onClose} disabled={busy}>
            {t("Cancel")}
          </button>
          <button type="button" className="btn btn-primary" onClick={() => void save()} disabled={!dirty || busy || uploading}>
            {busy ? <Spinner size={12} /> : null} {t("Save")}
          </button>
        </>
      }
    >
      <div className="field">
        <label htmlFor="sig-name">{t("Name")}</label>
        <input
          id="sig-name"
          className="input"
          value={name}
          maxLength={60}
          onChange={(e) => {
            setName(e.target.value);
            setDirty(true);
          }}
        />
      </div>
      <div className="field">
        <span className="label">{t("Signature")}</span>
        <div className="sig-paper">
          <Suspense
            fallback={
              <div className="sig-editor" aria-busy>
                <Spinner size={14} />
              </div>
            }
          >
            <SignatureBodyEditor
              initialHTML={initial}
              drawFirst={!sg && request.start === "handwritten"}
              onChange={(next) => {
                html.current = next;
                setDirty(true);
              }}
              onReady={(next) => {
                html.current = next;
              }}
              onBusy={setUploading}
            />
          </Suspense>
        </div>
      </div>
      {identities.length > 0 && (
        <fieldset className="sig-uses">
          <div className="sig-uses-head">
            <legend className="label">{t("Used by")}</legend>
            <button
              type="button"
              className="btn btn-sm btn-ghost"
              disabled={all}
              onClick={() => {
                setDirty(true);
                setUses(Object.fromEntries(identities.map((i) => [i.id, { new: true, reply: true }])));
              }}
            >
              {t("Use for all addresses")}
            </button>
          </div>
          {identities.map((i) => (
            <div key={i.id} className="sig-use" role="group" aria-label={i.email}>
              <span className="sig-use-who">{i.email}</span>
              <label className="sig-use-box">
                <input type="checkbox" className="checkbox" checked={!!uses[i.id]?.new} onChange={(e) => set(i.id, "new", e.target.checked)} />
                {t("New mail")}
              </label>
              <label className="sig-use-box">
                <input type="checkbox" className="checkbox" checked={!!uses[i.id]?.reply} onChange={(e) => set(i.id, "reply", e.target.checked)} />
                {t("Replies and forwards")}
              </label>
            </div>
          ))}
        </fieldset>
      )}
    </Dialog>
  );
}

// ───────────────────────────── the page ──

function useUsedByText() {
  const identities = useSorted("identity");
  return (id: ID): string => {
    const list = usedBy(identities, id);
    if (!list.length) return t("Not used by any address");
    return list
      .map((u) => (u.new && u.reply ? u.identity.email : u.new ? t("{email} (new mail)", { email: u.identity.email }) : t("{email} (replies and forwards)", { email: u.identity.email })))
      .join(" · ");
  };
}

function NewMenu({ onPick, trigger }: { onPick: (start: Start) => void; trigger: ReactNode }) {
  return (
    <Menu>
      <MenuTrigger asChild>{trigger}</MenuTrigger>
      <MenuContent align="end">
        {STARTS.map((s) => (
          <MenuItem key={s.key} onSelect={() => onPick(s.key)}>
            {t(s.label)}
          </MenuItem>
        ))}
      </MenuContent>
    </Menu>
  );
}

function RenameDialog({ signature, onClose }: { signature: LibrarySignature; onClose: () => void }) {
  const mc = useMC();
  const [name, setName] = useState(signature.name);
  const [busy, setBusy] = useState(false);
  const save = async () => {
    if (!name.trim() || busy) return;
    setBusy(true);
    try {
      mc.store.upsert("signature", await mc.api.signatures.update(signature.id, { name: name.trim() }));
      onClose();
    } catch (e) {
      toast.error(t("The signature wasn't saved. {reason}", { reason: errorMessage(e) }));
      setBusy(false);
    }
  };
  return (
    <Dialog
      open
      onOpenChange={(o) => !o && !busy && onClose()}
      title={t("Rename signature")}
      onSubmit={() => void save()}
      footer={
        <>
          <button type="button" className="btn" onClick={onClose} disabled={busy}>
            {t("Cancel")}
          </button>
          <button type="submit" className="btn btn-primary" disabled={!name.trim() || busy}>
            {busy ? <Spinner size={12} /> : null} {t("Rename")}
          </button>
        </>
      }
    >
      <div className="field">
        <label htmlFor="sig-rename">{t("Name")}</label>
        <input id="sig-rename" className="input" value={name} maxLength={60} autoFocus onChange={(e) => setName(e.target.value)} />
      </div>
    </Dialog>
  );
}

export function SignatureSettings() {
  const mc = useMC();
  const has = useHasCapability("signatureLibrary");
  const ready = useSignatureLibrary();
  const library = useSorted("signature");
  const identities = useSorted("identity");
  const usedByText = useUsedByText();
  const [editing, setEditing] = useState<EditorRequest | null>(null);
  const [renaming, setRenaming] = useState<LibrarySignature | null>(null);
  const [confirm, confirmDialog] = useConfirm();
  // Fetch the editor while the page is read, so "New signature" opens at once.
  useEffect(() => {
    void import("./RichEditors").catch(() => undefined);
  }, []);

  const duplicate = async (sg: LibrarySignature) => {
    try {
      mc.store.upsert("signature", await mc.api.signatures.create({ name: freeSignatureName(library, t("{name} copy", { name: sg.name })), html: sg.html }));
    } catch (e) {
      toast.error(t("The signature wasn't saved. {reason}", { reason: errorMessage(e) }));
    }
  };

  /** Back as it was: the same entry, and the addresses that used it use it again. */
  const restore = async (sg: LibrarySignature, was: ReturnType<typeof usedBy>) => {
    try {
      mc.store.upsert("signature", await mc.api.signatures.create({ id: sg.id, name: sg.name, html: sg.html, sortOrder: sg.sortOrder }));
      for (const u of was) {
        const patch = { ...(u.new ? { signatureNewId: sg.id } : {}), ...(u.reply ? { signatureReplyId: sg.id } : {}) };
        mc.store.upsert("identity", await mc.api.identities.update(u.identity.id, patch));
      }
    } catch (e) {
      toast.error(t("The signature wasn't restored. {reason}", { reason: errorMessage(e) }));
    }
  };

  const remove = (sg: LibrarySignature) => {
    const was = usedBy(identities, sg.id);
    confirm({
      title: t("Delete the signature “{name}”?", { name: sg.name }),
      description: !was.length
        ? t("No address uses it.")
        : was.length === 1
          ? t("{who} uses it and will have no signature there.", { who: was[0]!.identity.email })
          : t("These addresses use it and will have no signature there: {who}", { who: was.map((u) => u.identity.email).join(", ") }),
      confirmLabel: t("Delete signature"),
      run: async () => {
        await mc.api.signatures.remove(sg.id);
        mc.store.remove("signature", sg.id);
        toast(t("The signature “{name}” was deleted.", { name: sg.name }), { duration: 8000, action: { label: t("Undo"), onClick: () => void restore(sg, was) } });
      },
    });
  };

  const newButton = (
    <NewMenu
      onPick={(start) => setEditing({ start })}
      trigger={
        <button type="button" className="btn btn-sm btn-primary">
          <Plus aria-hidden /> {t("New signature")}
        </button>
      }
    />
  );

  return (
    <Page
      title={t("Signatures")}
      description={t("Write a signature once and choose which of your addresses use it.")}
      actions={
        has ? (
          <div className="inline-controls">
            <button type="button" className="btn btn-sm" onClick={() => setEditing({ start: "handwritten" })}>
              <SignatureIcon aria-hidden /> {t("Draw")}
            </button>
            {newButton}
          </div>
        ) : undefined
      }
    >
      {!has ? (
        <Section>
          <Row label={t("Update your Hub to keep one list of signatures. Until then, each address has its own under Identities.")} />
        </Section>
      ) : !ready && !library.length ? (
        <Section>
          <div className="set-row" aria-busy>
            <Spinner size={14} />
          </div>
        </Section>
      ) : !library.length ? (
        <Section>
          <div className="sig-empty">
            <SignatureIcon aria-hidden />
            <p>{t("No signatures yet. Create your first one and choose which addresses use it.")}</p>
            <NewMenu
              onPick={(start) => setEditing({ start })}
              trigger={
                <button type="button" className="btn btn-primary">
                  {t("Create a signature")}
                </button>
              }
            />
          </div>
        </Section>
      ) : (
        <Section>
          {library.map((sg) => (
            <div key={sg.id} className="sig-row">
              <button type="button" className="sig-card-button" onClick={() => setEditing({ signature: sg })} aria-label={t("Edit {name}", { name: sg.name })}>
                <SignaturePreview html={sg.html} />
              </button>
              <div className="sig-row-text">
                <div className="set-row-label">{sg.name}</div>
                <div className="set-row-desc">{usedByText(sg.id)}</div>
              </div>
              <div className="inline-controls sig-row-actions">
                <button type="button" className="btn btn-sm btn-ghost" onClick={() => setEditing({ signature: sg })}>
                  {t("Edit")}
                </button>
                <Menu>
                  <MenuTrigger asChild>
                    <button type="button" className="btn btn-sm btn-ghost" aria-label={t("More for {name}", { name: sg.name })}>
                      <Ellipsis aria-hidden />
                    </button>
                  </MenuTrigger>
                  <MenuContent align="end">
                    <MenuItem icon={<Pencil />} onSelect={() => setEditing({ signature: sg })}>
                      {t("Edit")}
                    </MenuItem>
                    <MenuItem icon={<TextCursorInput />} onSelect={() => setRenaming(sg)}>
                      {t("Rename…")}
                    </MenuItem>
                    <MenuItem icon={<Copy />} onSelect={() => void duplicate(sg)}>
                      {t("Duplicate")}
                    </MenuItem>
                    <MenuItem icon={<Trash2 />} danger onSelect={() => remove(sg)}>
                      {t("Delete…")}
                    </MenuItem>
                  </MenuContent>
                </Menu>
              </div>
            </div>
          ))}
        </Section>
      )}
      {editing && <SignatureDialog request={editing} onClose={() => setEditing(null)} />}
      {renaming && <RenameDialog signature={renaming} onClose={() => setRenaming(null)} />}
      {confirmDialog}
    </Page>
  );
}

// ───────────────────────────── on an address's page ──

const NEW = " new";

/** An address's two pickers and where its signature goes in a reply. Choices apply at once. */
export function AddressSignatures({ identity }: { identity: Identity }) {
  const mc = useMC();
  useSignatureLibrary();
  const library = useSorted("signature");
  const [editing, setEditing] = useState<EditorRequest | null>(null);
  const patch = (change: Partial<Identity>) =>
    void mc.api.identities
      .update(identity.id, change)
      .then((next) => mc.store.upsert("identity", next))
      .catch((e: unknown) => toast.error(t("That wasn't saved. {reason}", { reason: errorMessage(e) })));
  const picker = (use: SignatureUse, label: string) => {
    const id = `sig-${use}-${identity.id}`;
    const value = assignedId(identity, use);
    return (
      <Row label={label} htmlFor={id}>
        <select
          id={id}
          className="select select-sm sig-select"
          value={library.some((s) => s.id === value) ? value : ""}
          onChange={(e) => {
            if (e.target.value === NEW) setEditing({ start: "closing", assign: { identityId: identity.id, use } });
            else patch(use === "new" ? { signatureNewId: e.target.value } : { signatureReplyId: e.target.value });
          }}
        >
          <option value="">{t("None")}</option>
          {library.map((s) => (
            <option key={s.id} value={s.id}>
              {s.name}
            </option>
          ))}
          <option value={NEW}>{t("New signature…")}</option>
        </select>
      </Row>
    );
  };
  return (
    <>
      {picker("new", t("Signature for new mail"))}
      {picker("reply", t("For replies and forwards"))}
      <Row label={t("In replies, put the signature")} htmlFor={`sig-place-${identity.id}`}>
        <select id={`sig-place-${identity.id}`} className="select select-sm sig-select" value={identity.signaturePlacement === "below" ? "below" : "above"} onChange={(e) => patch({ signaturePlacement: e.target.value === "below" ? "below" : "above" })}>
          <option value="above">{t("Above the quoted text")}</option>
          <option value="below">{t("Below the quoted text")}</option>
        </select>
      </Row>
      {editing && <SignatureDialog request={editing} onClose={() => setEditing(null)} />}
    </>
  );
}
