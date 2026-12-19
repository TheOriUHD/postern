import { ApiError, formatBytes, htmlToText, mentionsAttachment, userMessage } from "@postern/core";
import type { Address, Draft, Template } from "@postern/protocol";
import * as DocumentPicker from "expo-document-picker";
import * as ImagePicker from "expo-image-picker";
import { Stack, useLocalSearchParams, usePreventRemove, useRouter } from "expo-router";
import { useHeaderHeight } from "expo-router/react-navigation";
import { useCallback, useEffect, useMemo, useRef, useState, useSyncExternalStore } from "react";
import { Alert, AppState, Keyboard, Pressable, StyleSheet, View } from "react-native";
import { KeyboardAwareScrollView, KeyboardStickyView, type KeyboardAwareScrollViewRef } from "react-native-keyboard-controller";
import { useSafeAreaInsets } from "react-native-safe-area-context";

import {
  AttachmentList,
  BodyEditor,
  ComposeHeaderActions,
  ComposeToolbar,
  Notice,
  SubjectField,
  TOOLBAR_HEIGHT,
  type BodyEditorHandle,
  type PendingUpload,
  type SubjectFieldHandle,
} from "@/components/ComposeParts";
import { FollowUpRow, FromRow, QuoteBlock, SaveStatusLine, SignatureBlock } from "@/components/ComposeSections";
import { RecipientField, type RecipientFieldHandle } from "@/components/RecipientField";
import { useSnackbar } from "@/components/Snackbar";
import { ErrorState, Text, TextButton } from "@/components/ui";
import { useClient, useDownloadHeaders, useIsDemo, useMailStarting } from "@/data/ClientProvider";
import { useDateFormat } from "@/data/dateFormat";
import { useCollection, useList, useSettings } from "@/data/hooks";
import { bodyOnlyHtml, quoteAsEditableText } from "@/lib/composeHtml";
import { initFromDraft, initialCompose, type ComposeInit, type ComposeParams } from "@/lib/composeInit";
import { deviceNoun } from "@/lib/device";
import { addAddresses, fieldsFromDraft, fieldsFromPrefill, pickIdentity, type ComposeFields, type RecipientKey } from "@/lib/composeModel";
import { useDraftOwner } from "@/lib/draftOwner";
import { DraftSession, syncLocalDrafts } from "@/lib/draftSession";
import { haptic } from "@/lib/haptics";
import { t } from "@/lib/i18n";
import { keyboardScroll } from "@/lib/keyboardScroll";
import { isEditing, setEditing, useLocalDrafts } from "@/lib/localDrafts";
import { registerPick } from "@/lib/pickerBridge";
import { actionSheet } from "@/lib/sheet";
import { ATTACHMENT_WARN_BYTES, uploadAttachment, type PickedFile, type UploadTask } from "@/lib/uploads";
import { usePalette } from "@/theme/ThemeProvider";
import { space } from "@/theme/tokens";

const bySort = (a: { sortOrder: number }, b: { sortOrder: number }) => a.sortOrder - b.sortOrder;

const TITLES = { new: t("New message"), reply: t("Reply"), replyAll: t("Reply all"), forward: t("Forward") } as const;

/**
 * The composer. It opens at once from what is on this iPhone (a reply has its
 * recipients, subject and a text quote before the server answers), keeps an
 * always-current copy of the message on the device until the server has confirmed
 * it, and sends exactly what is on screen or nothing.
 */
export default function Compose() {
  const params = useLocalSearchParams<ComposeParams & Record<string, string>>();
  const client = useClient();
  const { owner } = useDraftOwner();
  const [init, setInit] = useState(() => initialCompose(client, owner, params));
  if (init === "fetch") return <DraftLoader draftId={params.draftId ?? ""} owner={owner} onLoaded={setInit} />;
  return <ComposeEditor init={init} owner={owner} />;
}

/** A draft that is not on this iPhone yet (opened right after launch, or from another device). */
function DraftLoader({ draftId, owner, onLoaded }: { draftId: string; owner: string; onLoaded: (init: ComposeInit) => void }) {
  const client = useClient();
  const router = useRouter();
  const p = usePalette();
  const [attempt, setAttempt] = useState(0);
  const [problem, setProblem] = useState<{ error: unknown } | "missing" | null>(null);

  useEffect(() => {
    let alive = true;
    client.api.drafts
      .list()
      .then(({ drafts }) => {
        if (!alive) return;
        const d = drafts.find((x) => x.id === draftId);
        if (!d) {
          setProblem("missing");
          return;
        }
        client.store.upsert("draft", d);
        onLoaded(initFromDraft(owner, d));
      })
      .catch((error: unknown) => {
        if (alive) setProblem({ error });
      });
    return () => {
      alive = false;
    };
  }, [client, draftId, owner, onLoaded, attempt]);

  const options = useMemo(() => ({ title: t("Draft"), headerLeft: () => <TextButton title={t("Close")} onPress={() => router.back()} /> }), [router]);
  return (
    <View style={[styles.center, { backgroundColor: p.background }]}>
      <Stack.Screen options={options} />
      {problem === "missing" ? (
        <Text variant="body" tone="secondary" style={styles.centerText}>
          {t("This draft isn’t there any more. It may have been sent or deleted on another device.")}
        </Text>
      ) : problem ? (
        <ErrorState
          error={problem.error}
          title={t("Couldn’t open this draft")}
          onRetry={() => {
            setProblem(null);
            setAttempt((n) => n + 1);
          }}
        />
      ) : (
        <Text variant="body" tone="secondary">
          {t("Opening the draft…")}
        </Text>
      )}
    </View>
  );
}

type PrefillState = { kind: "idle" } | { kind: "loading" } | { kind: "loaded" } | { kind: "failed"; message: string };

interface UploadEntry {
  file: PickedFile;
  task: UploadTask;
  shown: number;
}

function alertAsync(title: string, message?: string): Promise<void> {
  return new Promise((resolve) => Alert.alert(title, message, [{ text: t("OK"), onPress: () => resolve() }], { onDismiss: () => resolve() }));
}

function confirmAsync(title: string, message: string, confirm: string): Promise<boolean> {
  return new Promise((resolve) =>
    Alert.alert(
      title,
      message,
      [
        { text: t("Keep editing"), style: "cancel", onPress: () => resolve(false) },
        { text: confirm, onPress: () => resolve(true) },
      ],
      { onDismiss: () => resolve(false) },
    ),
  );
}

function ComposeEditor({ init, owner }: { init: ComposeInit; owner: string }) {
  const client = useClient();
  const demo = useIsDemo();
  const router = useRouter();
  const p = usePalette();
  const insets = useSafeAreaInsets();
  const snack = useSnackbar();
  const settings = useSettings();
  const dates = useDateFormat();
  const identities = useList("identity", bySort);
  const mailboxes = useCollection("mailbox");
  const templates = useList("template", bySort);
  const uploadHeaders = useDownloadHeaders();
  const starting = useMailStarting();
  const localCopies = useLocalDrafts(owner);

  const [session] = useState(
    () =>
      new DraftSession({
        client,
        owner,
        localKey: init.localKey,
        fields: init.fields,
        draftId: init.draftId,
        baseUpdatedAt: init.baseUpdatedAt,
        createId: init.createId,
        createTried: init.createTried,
        origin: init.origin,
        unsaved: init.unsaved,
        hasLocalCopy: init.hasLocalCopy,
      }),
  );
  const state = useSyncExternalStore(session.subscribe, session.getState);
  // Everything on screen except the text and the subject, which their inputs hold themselves
  // (so a keystroke re-renders only the input it happened in).
  const [view, setView] = useState<ComposeFields>(() => session.fields);
  const update = useCallback(
    (patch: Partial<ComposeFields>) => {
      session.edit(patch);
      setView(session.fields);
    },
    [session],
  );

  const toRef = useRef<RecipientFieldHandle>(null);
  const ccRef = useRef<RecipientFieldHandle>(null);
  const bccRef = useRef<RecipientFieldHandle>(null);
  const subjectRef = useRef<SubjectFieldHandle>(null);
  const bodyRef = useRef<BodyEditorHandle>(null);
  const scrollRef = useRef<KeyboardAwareScrollViewRef>(null);
  // The list runs under the header, so its top is that far above offset 0.
  const headerHeight = useHeaderHeight();
  // What the user changed by hand: the server's version of a reply never overwrites it.
  const touched = useRef({ recipients: false, subject: false, from: false, quote: false });

  const [showCc, setShowCc] = useState(() => init.fields.cc.length + init.fields.bcc.length > 0 || !!init.fields.pending.cc || !!init.fields.pending.bcc);
  const [bodyFocused, setBodyFocused] = useState(false);
  const [sending, setSending] = useState(false);
  const [leaving, setLeaving] = useState(false);
  const [leaveProblem, setLeaveProblem] = useState<string | null>(null);
  const [restoredNote, setRestoredNote] = useState(init.restored);
  const [fromNote, setFromNote] = useState<string | undefined>(undefined);
  const [prefill, setPrefill] = useState<PrefillState>(init.prefill ? { kind: "loading" } : { kind: "idle" });
  const [prefillAttempt, setPrefillAttempt] = useState(0);
  const prefillWait = useRef<Promise<void> | null>(null);
  const [uploads, setUploads] = useState<PendingUpload[]>([]);
  const uploadTasks = useRef(new Map<string, UploadEntry>());
  const pickRelease = useRef<(() => void) | null>(null);

  // ── lifecycle ────────────────────────────────────────────────────────────────

  useEffect(() => {
    session.setClient(client);
  }, [client, session]);

  useEffect(() => {
    session.open();
    setEditing(session.localKey, true);
    const tasks = uploadTasks.current;
    return () => {
      setEditing(session.localKey, false);
      // Saves what is left and keeps the copy on this device until the server has it.
      session.close();
      for (const entry of tasks.values()) entry.task.cancel();
      tasks.clear();
      pickRelease.current?.();
    };
  }, [session]);

  // Leaving the app (switcher, home, a call): the copy on disk is brought up to date now.
  useEffect(() => {
    const sub = AppState.addEventListener("change", (s) => {
      if (s === "active") return;
      session.flushLocal();
      session.saveSoon();
    });
    return () => sub.remove();
  }, [session]);

  // A copy restored from this iPhone goes to the server as soon as it can; older leftovers too.
  useEffect(() => {
    if (init.unsaved) session.saveSoon();
    void syncLocalDrafts(client, owner);
  }, [client, owner, session, init.unsaved]);

  // ── the server's version of a reply / forward ────────────────────────────────

  useEffect(() => {
    const req = init.prefill;
    if (!req) return;
    const ctrl = new AbortController();
    const run = client.api.compose.prefill(req, ctrl.signal).then(
      (pre) => {
        if (ctrl.signal.aborted) return;
        const server = fieldsFromPrefill(pre);
        const edited = touched.current;
        const cur = session.fields;
        const patch: Partial<ComposeFields> = {
          meta: { ...cur.meta, ...server.meta },
          extraAttachmentIds: server.extraAttachmentIds,
        };
        if (!edited.quote) {
          patch.quoteHtml = server.quoteHtml;
          patch.quoteHasSignature = server.quoteHasSignature;
        }
        if (!edited.recipients) {
          patch.to = server.to;
          patch.cc = server.cc;
          patch.bcc = server.bcc;
        } else if (!init.fromDevice) {
          // Typed before the original arrived: keep those and add the server's.
          patch.to = addAddresses(cur.to, server.to);
          patch.cc = addAddresses(cur.cc, server.cc);
          patch.bcc = addAddresses(cur.bcc, server.bcc);
        }
        if (!edited.subject && server.subject && server.subject !== cur.subject) {
          patch.subject = server.subject;
          subjectRef.current?.setText(server.subject);
        }
        if (!edited.from && server.identityId) patch.identityId = server.identityId;
        session.apply(patch);
        setView(session.fields);
        if ((patch.cc?.length ?? 0) + (patch.bcc?.length ?? 0) > 0) setShowCc(true);
        setPrefill({ kind: "loaded" });
        if (!init.fromDevice && !edited.recipients && server.to.length > 0) bodyRef.current?.focus();
      },
      (err: unknown) => {
        if (ctrl.signal.aborted) return;
        const has = session.fields.quoteHtml !== "";
        const reason = userMessage(err, "");
        const message = !init.fromDevice
          ? (req.mode === "forward" ? t("Couldn’t load the message you’re forwarding. {reason}", { reason }) : t("Couldn’t load the message you’re answering. {reason}", { reason })).trim()
          : has
            ? t("Couldn’t load the full original. Your message includes it as plain text.")
            : t("Couldn’t load the original, so it isn’t included yet.");
        setPrefill({ kind: "failed", message });
      },
    );
    prefillWait.current = run;
    return () => {
      ctrl.abort();
      if (prefillWait.current === run) prefillWait.current = null;
    };
  }, [client, session, init.prefill, init.fromDevice, prefillAttempt]);

  const retryPrefill = () => {
    setPrefill({ kind: "loading" });
    setPrefillAttempt((n) => n + 1);
  };

  // ── sender ───────────────────────────────────────────────────────────────────

  const identity = pickIdentity(identities, view.identityId);
  const fromLabel = identity ? (identity.name ? `${identity.name} <${identity.email}>` : identity.email) : t("No sending address");
  const fromColor = identity && mailboxes.size > 1 ? mailboxes.get(identity.mailboxId)?.color : undefined;

  // Smart From, new messages only: the address the recipients know, said on screen when it changes.
  const recipientKey = view.to.map((a) => a.email.toLowerCase()).join(",");
  useEffect(() => {
    if (init.mode !== "new" || touched.current.from || !recipientKey) return;
    let alive = true;
    const timer = setTimeout(() => {
      client.api.compose
        .identity({ to: session.fields.to })
        .then((r) => {
          if (!alive || touched.current.from || !r.identityId || r.identityId === session.fields.identityId) return;
          session.apply({ identityId: r.identityId });
          setView(session.fields);
          setFromNote(t("Picked for these recipients"));
        })
        .catch(() => undefined);
    }, 400);
    return () => {
      alive = false;
      clearTimeout(timer);
    };
  }, [client, session, init.mode, recipientKey]);

  const chooseFrom = () => {
    if (identities.length < 2) return;
    actionSheet({
      title: t("Send from"),
      message: identity ? t("Now: {address}", { address: fromLabel }) : undefined,
      tintColor: p.accent,
      options: identities.map((i) => ({
        label: i.name ? `${i.name} <${i.email}>` : i.email,
        disabled: i.id === identity?.id,
        onPress: () => {
          touched.current.from = true;
          setFromNote(undefined);
          haptic.selection();
          update({ identityId: i.id });
        },
      })),
    });
  };

  // ── recipients ───────────────────────────────────────────────────────────────

  const recipients = useMemo(() => {
    const make = (key: RecipientKey) => ({
      onAdd: (add: Address[]) => {
        touched.current.recipients = true;
        update({ [key]: addAddresses(session.fields[key], add) } as Partial<ComposeFields>);
      },
      onRemove: (email: string) => {
        touched.current.recipients = true;
        update({ [key]: session.fields[key].filter((a) => a.email !== email) } as Partial<ComposeFields>);
      },
      onPendingText: (text: string) => session.setPending(key, text),
    });
    return { to: make("to"), cc: make("cc"), bcc: make("bcc") };
  }, [session, update]);

  /** Turns text typed in the recipient fields into recipients. False (and the field says why) when one isn't an address. */
  const commitRecipients = (): boolean => {
    for (const ref of [toRef, ccRef, bccRef]) {
      if (ref.current && !ref.current.commit()) return false;
    }
    return true;
  };

  // ── text ─────────────────────────────────────────────────────────────────────

  const onBodyText = useCallback((text: string) => session.edit({ text }), [session]);
  const onSubjectText = useCallback(
    (subject: string) => {
      touched.current.subject = true;
      session.edit({ subject });
    },
    [session],
  );
  const focusBody = useCallback(() => bodyRef.current?.focus(), []);

  // Worked out again only when the signature or the quote changes (React Compiler memoizes these).
  const signatureHtml = identity?.signatureHtml ?? "";
  const signatureText = signatureHtml ? htmlToText(signatureHtml).trim() : "";
  const quotePreview = view.quoteHtml ? htmlToText(view.quoteHtml).slice(0, 20_000).trim() : "";
  const isForward = (view.meta.replyMode ?? init.mode) === "forward";

  const editQuote = () => {
    touched.current.quote = true;
    bodyRef.current?.append(quoteAsEditableText(session.fields.quoteHtml));
    update({ quoteHtml: "", quoteHasSignature: false });
  };
  const removeQuote = () => {
    const prev = { quoteHtml: session.fields.quoteHtml, quoteHasSignature: session.fields.quoteHasSignature };
    touched.current.quote = true;
    haptic.selection();
    update({ quoteHtml: "", quoteHasSignature: false });
    snack.show({ message: t("Quoted text removed"), actionLabel: t("Undo"), persistent: false, onAction: () => update(prev) });
  };

  const insertTemplate = (tpl: Template) => {
    bodyRef.current?.append(htmlToText(tpl.html).trim());
    if (tpl.subject && !session.fields.subject.trim()) {
      subjectRef.current?.setText(tpl.subject);
      onSubjectText(tpl.subject);
    }
    haptic.selection();
  };
  const chooseTemplate = () =>
    actionSheet({ title: t("Insert template"), tintColor: p.accent, options: templates.map((tpl) => ({ label: tpl.name, onPress: () => insertTemplate(tpl) })) });

  // ── attachments ──────────────────────────────────────────────────────────────

  const startUpload = (file: PickedFile, key = `${file.uri}:${Date.now()}`) => {
    const entry: UploadEntry = {
      file,
      shown: 0,
      task: uploadAttachment({
        client,
        headers: uploadHeaders,
        demo,
        file,
        onProgress: (fraction) => {
          // Whole steps only: the screen re-renders for each one.
          const pct = Math.floor(fraction * 50) * 2;
          if (pct === entry.shown) return;
          entry.shown = pct;
          setUploads((list) => list.map((u) => (u.key === key ? { ...u, progress: pct / 100, measured: true } : u)));
        },
      }),
    };
    uploadTasks.current.set(key, entry);
    setUploads((list) => [
      ...list.filter((u) => u.key !== key),
      { key, filename: file.name, size: file.size ?? 0, progress: 0, measured: false, state: "uploading" },
    ]);
    entry.task.done.then(
      (upload) => {
        if (uploadTasks.current.get(key) !== entry) return;
        uploadTasks.current.delete(key);
        setUploads((list) => list.filter((u) => u.key !== key));
        update({ attachments: [...session.fields.attachments, upload] });
      },
      (err: unknown) => {
        if (uploadTasks.current.get(key) !== entry) return;
        if (ApiError.is(err, "aborted")) return;
        haptic.error();
        const message = ApiError.is(err, "too_large") ? t("This file is too big to attach.") : userMessage(err, t("This file couldn’t be attached."));
        setUploads((list) => list.map((u) => (u.key === key ? { ...u, state: "failed", message } : u)));
      },
    );
  };

  const retryUpload = (key: string) => {
    const entry = uploadTasks.current.get(key);
    if (entry) startUpload(entry.file, key);
  };
  const cancelUpload = useCallback((key: string) => {
    uploadTasks.current.get(key)?.task.cancel();
    uploadTasks.current.delete(key);
    setUploads((list) => list.filter((u) => u.key !== key));
  }, []);
  const removeAttachment = useCallback(
    (id: string) => {
      haptic.selection();
      update({ attachments: session.fields.attachments.filter((a) => a.id !== id) });
    },
    [session, update],
  );

  const pickPhotos = async () => {
    const res = await ImagePicker.launchImageLibraryAsync({ mediaTypes: ["images", "videos"], allowsMultipleSelection: true, quality: 0.85 });
    if (res.canceled) return;
    for (const a of res.assets) startUpload({ uri: a.uri, name: a.fileName ?? `photo-${Date.now()}.jpg`, mimeType: a.mimeType ?? "image/jpeg", size: a.fileSize });
  };
  const takePhoto = async () => {
    const perm = await ImagePicker.requestCameraPermissionsAsync();
    if (!perm.granted) {
      await alertAsync(t("Camera not allowed"), t("Allow camera access for Postern in the Settings app to take a photo here."));
      return;
    }
    const res = await ImagePicker.launchCameraAsync({ mediaTypes: ["images", "videos"], quality: 0.85 });
    if (res.canceled) return;
    for (const a of res.assets) startUpload({ uri: a.uri, name: a.fileName ?? `photo-${Date.now()}.jpg`, mimeType: a.mimeType ?? "image/jpeg", size: a.fileSize });
  };
  const pickFiles = async () => {
    const res = await DocumentPicker.getDocumentAsync({ multiple: true, copyToCacheDirectory: true });
    if (res.canceled) return;
    for (const a of res.assets) startUpload({ uri: a.uri, name: a.name, mimeType: a.mimeType, size: a.size });
  };
  const chooseAttachment = () =>
    actionSheet({
      tintColor: p.accent,
      options: [
        { label: t("Photo Library"), onPress: () => void pickPhotos() },
        { label: t("Take Photo or Video"), onPress: () => void takePhoto() },
        { label: t("Choose File"), onPress: () => void pickFiles() },
      ],
    });

  const totalBytes = view.attachments.reduce((n, a) => n + a.size, 0) + uploads.reduce((n, u) => n + (u.state === "uploading" ? u.size : 0), 0);

  // ── leaving ──────────────────────────────────────────────────────────────────

  // Something would be lost by closing: ask (Cancel and the swipe down both land here).
  // Everything deleted again after a save is caught too, so no blank draft stays behind.
  const guard = !leaving && !sending && state.touched && (state.content || uploads.length > 0 || state.draftId !== null);

  // Swipe down / back while something would be lost: ask instead (the handler is set below).
  const onPrevented = useRef<() => void>(() => undefined);
  const disablePrevention = usePreventRemove(guard, () => onPrevented.current());

  const leave = (count: 1 | 2 = 1) => {
    disablePrevention();
    setLeaving(true);
    if (count === 2) router.dismiss(2);
    else router.back();
  };

  const saveAndLeave = async () => {
    commitRecipients();
    setLeaveProblem(null);
    setLeaving(true);
    const out = await session.save();
    if (out.ok) {
      leave();
      snack.show({ message: session.getState().unsaved ? t("Kept in Drafts on this {device}", { device: deviceNoun() }) : t("Saved to Drafts") });
      return;
    }
    setLeaving(false);
    haptic.error();
    if (out.reason === "failed") setLeaveProblem(t("{reason} What you wrote is kept on this {device}.", { reason: out.message, device: deviceNoun() }));
    scrollRef.current?.scrollTo({ y: -headerHeight, animated: true });
  };

  const deleteAndLeave = () => {
    leave();
    void session.discard().then((out) => {
      if (!out.ok) snack.show({ message: t("{reason} It’s still in Drafts.", { reason: out.message }), tone: "error" });
    });
  };

  const askLeave = () => {
    actionSheet({
      tintColor: p.accent,
      options: [
        { label: t("Delete Draft"), destructive: true, onPress: deleteAndLeave },
        { label: t("Save Draft"), onPress: () => void saveAndLeave() },
      ],
      cancelLabel: t("Keep Editing"),
    });
  };

  const close = () => {
    commitRecipients();
    const s = session.getState();
    if (!s.touched) leave();
    else if (s.content || uploads.length > 0) askLeave();
    else if (s.draftId !== null) deleteAndLeave();
    else leave();
  };

  useEffect(() => {
    onPrevented.current = close;
  });

  const cancel = () => {
    if (sending || leaving) return;
    close();
  };

  // ── sending ──────────────────────────────────────────────────────────────────

  /** Everything that has to be right before a message goes out. Runs before the time picker too. */
  const prepareSend = async (): Promise<boolean> => {
    if (!commitRecipients()) {
      haptic.error();
      return false;
    }
    const f = session.fields;
    if (f.to.length + f.cc.length + f.bcc.length === 0) {
      haptic.error();
      await alertAsync(t("Add a recipient"), t("Who should get this message?"));
      toRef.current?.focus();
      return false;
    }
    if (!pickIdentity(client.store.values("identity"), f.identityId)) {
      haptic.error();
      await alertAsync(t("No sending address"), t("Add a mailbox in Settings before sending mail."));
      return false;
    }
    if (isForward && !init.fromDevice && prefill.kind !== "loaded") {
      haptic.error();
      await alertAsync(t("Not ready yet"), t("The message you’re forwarding hasn’t loaded yet. Try again in a moment."));
      return false;
    }
    const warnings: string[] = [];
    const attached = f.attachments.length + f.extraAttachmentIds.length > 0 || !!f.meta.includeOriginalAttachments;
    if (!attached && mentionsAttachment(bodyOnlyHtml(f.text, f.marks))) warnings.push(t("Your message mentions an attachment, but nothing is attached."));
    if (!f.subject.trim()) warnings.push(t("The subject is empty."));
    if (uploads.some((u) => u.state === "uploading")) warnings.push(t("An attachment is still uploading and won’t be included."));
    if (uploads.some((u) => u.state === "failed")) warnings.push(t("An attachment couldn’t be added and won’t be included."));
    if (!warnings.length) return true;
    return confirmAsync(t("Send anyway?"), warnings.join("\n\n"), t("Send"));
  };

  const reopen = (draft: Draft) => {
    client.store.upsert("draft", draft);
    router.push({ pathname: "/compose", params: { draftId: draft.id } });
  };

  /** Saves exactly what is on screen and queues it. False when nothing was sent (the user was told). */
  const performSend = async (sendAt?: Date, fromSheet = false): Promise<boolean> => {
    setSending(true);
    Keyboard.dismiss();
    // A reply waits for the original it quotes (if it is still on its way).
    if (prefillWait.current) await prefillWait.current.catch(() => undefined);
    const undoSeconds = sendAt ? 0 : settings.undoSendSeconds;
    const out = await session.send({ sendAt, undoSeconds });
    if (!out.ok) {
      haptic.error();
      setSending(false);
      await alertAsync(out.stage === "unknown" ? t("Not sure it was sent") : t("Not sent"), out.message);
      return false;
    }
    haptic.success();
    leave(fromSheet ? 2 : 1);
    const item = out.item;
    const undo = () =>
      void client.api.outbox.cancel(item.id).then(
        (draft) => {
          client.store.remove("outbox", item.id);
          reopen(draft);
        },
        (err: unknown) =>
          snack.show({
            message: ApiError.is(err, "conflict") || ApiError.is(err, "not_found") ? t("Too late to undo. The message was sent.") : t("{reason} It may still go out.", { reason: userMessage(err, t("Couldn’t stop the message.")) }),
            tone: "error",
          }),
      );
    if (sendAt) {
      snack.show({ message: t("Scheduled for {when}", { when: dates.futureDate(sendAt) }), actionLabel: t("Undo"), onAction: undo, duration: 6000, persistent: false });
    } else if (undoSeconds > 0) {
      snack.show({ id: "send", message: t("Sending…"), actionLabel: t("Undo"), onAction: undo, duration: undoSeconds * 1000 });
    } else {
      snack.show({ id: "send", message: t("Sent") });
    }
    return true;
  };

  const onSend = async () => {
    if (sending || leaving) return;
    if (!(await prepareSend())) return;
    await performSend();
  };

  const openPicker = (kind: "send" | "followup") => {
    pickRelease.current?.();
    const { token, release } = registerPick(async (date) => {
      if (kind === "followup") {
        update({ followUpAt: date.toISOString() });
        return "back";
      }
      return (await performSend(date, true)) ? "handled" : "back";
    });
    pickRelease.current = release;
    router.push({ pathname: "/snooze", params: { mode: kind === "send" ? "send" : "remind", pick: token } });
  };

  const onSendLater = async () => {
    if (sending || leaving) return;
    // Checks first, while nothing else is on screen (an alert over a closing sheet can be lost).
    if (!(await prepareSend())) return;
    openPicker("send");
  };

  // ── header ───────────────────────────────────────────────────────────────────

  const title = TITLES[init.mode];
  const canSend = state.addressed;
  const busy = sending || leaving;
  // Built only when this screen renders, which typing in the text or subject never causes
  // (the compiler keeps the same object while nothing it uses changed).
  const options = {
    title,
    // Swiping down is allowed; with something to lose it asks first (usePreventRemove).
    gestureEnabled: true,
    headerLeft: () => <TextButton title={t("Cancel")} onPress={cancel} disabled={busy} />,
    headerRight: () => <ComposeHeaderActions canSend={canSend} sending={sending} onSend={() => void onSend()} onSendLater={() => void onSendLater()} />,
  };

  // ── what to say ──────────────────────────────────────────────────────────────

  const status = state.status;
  let statusText = "";
  if (status.kind === "saving") statusText = starting ? t("Saved on this {device}", { device: deviceNoun() }) : t("Saving…");
  else if (status.kind === "saved" && !state.unsaved) statusText = t("Saved to Drafts");
  else if (state.unsaved && state.touched && status.kind !== "failed") statusText = t("Saved on this {device}", { device: deviceNoun() });

  const otherCopy = init.mode === "new" && !state.touched && !init.restored ? localCopies.find((c) => !c.synced && c.key !== session.localKey && !isEditing(c.key)) : undefined;
  const editable = !busy;
  const toAutoFocus = init.fromDevice && init.fields.to.length + init.fields.cc.length + init.fields.bcc.length === 0;
  const bodyAutoFocus = !toAutoFocus && (init.mode === "reply" || init.mode === "replyAll") && !init.restored;

  return (
    <>
      <Stack.Screen options={options} />
      <KeyboardAwareScrollView
        {...keyboardScroll}
        ref={scrollRef}
        scrollToOverflowEnabled
        style={{ backgroundColor: p.background }}
        contentContainerStyle={{ paddingBottom: insets.bottom + TOOLBAR_HEIGHT + space.xxl }}
        keyboardShouldPersistTaps="handled"
        keyboardDismissMode="interactive"
        bottomOffset={TOOLBAR_HEIGHT + space.md}
        contentInsetAdjustmentBehavior="automatic"
      >
        {leaveProblem ? (
          <Notice
            tone="danger"
            icon="error"
            actions={[
              { title: t("Close"), onPress: () => leave() },
              { title: t("Try again"), onPress: () => void saveAndLeave(), bold: true },
            ]}
          >
            {leaveProblem}
          </Notice>
        ) : status.kind === "failed" ? (
          <Notice tone="warning" icon="warning" actions={[{ title: t("Try again"), onPress: () => void session.save(), bold: true }]}>
            {status.retrying
              ? t("Not saved yet. {reason} What you wrote is kept on this {device} and saved as soon as possible.", { reason: status.message, device: deviceNoun() })
              : t("Not saved yet. {reason} What you wrote is kept on this {device}.", { reason: status.message, device: deviceNoun() })}
          </Notice>
        ) : null}
        {status.kind === "conflict" ? (
          <Notice
            tone="warning"
            icon="warning"
            actions={[
              ...(status.theirs
                ? [
                    {
                      title: t("Use theirs"),
                      onPress: () => {
                        const theirs = status.theirs!;
                        const { fields } = fieldsFromDraft(theirs);
                        session.adopt(theirs, fields);
                        bodyRef.current?.setText(fields.text);
                        subjectRef.current?.setText(fields.subject);
                        setView(session.fields);
                      },
                    },
                  ]
                : []),
              { title: t("Keep mine"), onPress: () => void session.keepMine(), bold: true },
            ]}
          >
            {t("This draft was changed on another device. Keep your version here, or use the other one.")}
          </Notice>
        ) : null}
        {status.kind === "sentElsewhere" ? (
          <Notice
            tone="warning"
            icon="warning"
            actions={[
              {
                title: t("Close"),
                onPress: () => {
                  session.abandon();
                  leave();
                },
              },
              { title: t("Keep as new draft"), onPress: () => void session.saveAsNew(), bold: true },
            ]}
          >
            {t("This message was already sent from another device.")}
          </Notice>
        ) : null}
        {restoredNote ? (
          <Notice icon="info" actions={[{ title: t("OK"), onPress: () => setRestoredNote(false) }]}>
            {t("This is what you were writing. It wasn’t saved yet, so it was kept on this {device}.", { device: deviceNoun() })}
          </Notice>
        ) : null}
        {otherCopy ? (
          <Notice icon="drafts" actions={[{ title: t("Open it"), onPress: () => router.replace({ pathname: "/compose", params: { local: otherCopy.key } }), bold: true }]}>
            {otherCopy.fields.subject ? t("A message you were writing wasn’t saved yet: “{subject}”.", { subject: otherCopy.fields.subject }) : t("A message you were writing wasn’t saved yet.")}
          </Notice>
        ) : null}
        {init.foreign ? <Notice icon="info">{t("This draft has formatting from another app. If you change or send it here, it goes out as plain text.")}</Notice> : null}

        <RecipientField
          ref={toRef}
          label={t("To:")}
          value={view.to}
          {...recipients.to}
          initialText={init.fields.pending.to}
          autoFocus={toAutoFocus}
          editable={editable}
          onSubmitEmpty={showCc ? () => ccRef.current?.focus() : () => subjectRef.current?.focus()}
          trailing={
            !showCc ? (
              <Pressable onPress={() => setShowCc(true)} accessibilityRole="button" accessibilityLabel={t("Add Cc and Bcc")} style={styles.ccToggle}>
                <Text variant="subhead" tone="accent">
                  Cc/Bcc
                </Text>
              </Pressable>
            ) : undefined
          }
        />
        {showCc ? (
          <>
            <RecipientField ref={ccRef} label="Cc:" value={view.cc} {...recipients.cc} initialText={init.fields.pending.cc} editable={editable} onSubmitEmpty={() => bccRef.current?.focus()} />
            <RecipientField ref={bccRef} label="Bcc:" value={view.bcc} {...recipients.bcc} initialText={init.fields.pending.bcc} editable={editable} onSubmitEmpty={() => subjectRef.current?.focus()} />
          </>
        ) : null}

        <FromRow label={fromLabel} color={fromColor} note={fromNote} onPress={chooseFrom} disabled={!editable || identities.length < 2} />
        <SubjectField ref={subjectRef} initialText={init.fields.subject} onChangeText={onSubjectText} onSubmit={focusBody} editable={editable} />

        {view.followUpAt ? (
          <FollowUpRow when={dates.futureDate(view.followUpAt)} onChange={() => openPicker("followup")} onRemove={() => update({ followUpAt: null })} disabled={!editable} />
        ) : null}

        <BodyEditor
          ref={bodyRef}
          initialText={init.fields.text}
          onChangeText={onBodyText}
          onFocusChange={setBodyFocused}
          placeholder={isForward ? t("Add a note") : t("Write your message")}
          autoFocus={bodyAutoFocus}
          editable={editable}
        />

        {signatureText && !view.quoteHasSignature ? (
          <SignatureBlock
            text={signatureText}
            off={view.signatureOff}
            editable={editable}
            onRemove={() => update({ signatureOff: true })}
            onRestore={() => update({ signatureOff: false })}
            onEdit={() => {
              bodyRef.current?.append(signatureText);
              update({ signatureOff: true });
            }}
          />
        ) : null}

        <AttachmentList attachments={view.attachments} uploads={uploads} editable={editable} onRemove={removeAttachment} onRetry={retryUpload} onCancel={cancelUpload} />
        {totalBytes > ATTACHMENT_WARN_BYTES ? (
          <Notice tone="warning" icon="warning">
            {t("The attachments add up to {size}. Many mail services don’t accept messages over {limit}.", { size: formatBytes(totalBytes), limit: formatBytes(ATTACHMENT_WARN_BYTES) })}
          </Notice>
        ) : null}
        {view.meta.includeOriginalAttachments ? (
          <Text variant="footnote" tone="secondary" style={styles.note}>
            {t("The original attachments will be included.")}
          </Text>
        ) : null}

        <QuoteBlock
          preview={quotePreview}
          forward={isForward}
          loading={prefill.kind === "loading"}
          problem={prefill.kind === "failed" ? prefill.message : undefined}
          editable={editable}
          onEdit={editQuote}
          onRemove={removeQuote}
          onRetry={retryPrefill}
        />

        <SaveStatusLine text={statusText} />
      </KeyboardAwareScrollView>

      <KeyboardStickyView offset={{ closed: 0, opened: Math.max(0, insets.bottom - 4) }}>
        <ComposeToolbar
          bottomInset={insets.bottom}
          bodyFocused={bodyFocused}
          disabled={!editable}
          hasTemplates={templates.length > 0}
          reminderSet={!!view.followUpAt}
          onBullets={() => bodyRef.current?.toggleBullets()}
          onTemplates={chooseTemplate}
          onReminder={() => openPicker("followup")}
          onAttach={chooseAttachment}
        />
      </KeyboardStickyView>
    </>
  );
}

const styles = StyleSheet.create({
  center: { flex: 1, alignItems: "center", justifyContent: "center", padding: space.xl },
  centerText: { textAlign: "center" },
  ccToggle: { minHeight: 44, minWidth: 44, justifyContent: "center", paddingLeft: space.sm },
  note: { paddingHorizontal: space.lg, paddingTop: space.xs },
});
