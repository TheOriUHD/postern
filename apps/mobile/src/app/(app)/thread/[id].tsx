import { displayName, isSnoozed } from "@postern/core";
import type { Address, ID, Mailbox, Message, MessageBody, ThreadSummary } from "@postern/protocol";
import { Stack, useFocusEffect, useLocalSearchParams, useNavigation, useRouter } from "expo-router";
import { memo, useCallback, useEffect, useRef, useState } from "react";
import { Platform, Pressable, ScrollView, StyleSheet, View } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";

import { Icon, sfSymbol, type IconName } from "@/components/Icon";
import { MessageBodyView, messageViewerHref, useHeld } from "@/components/MessageBodyView";
import { AttachmentList, InviteCard, RemoteImagesBanner, RiskBanner, SecurityWarnings } from "@/components/MessageParts";
import { useSnackbarInset } from "@/components/Snackbar";
import { Avatar, Button, Chip, EmptyState, ErrorState, HeaderButton, Spinner, Text } from "@/components/ui";
import { useThreadActions } from "@/data/actions";
import { useClient, useClientRoute } from "@/data/ClientProvider";
import { useDateFormat, type DateFormat } from "@/data/dateFormat";
import { useCollection, useMailboxColors, useMyEmails, useSettings, useSingleton, useThread, useThreadMessages } from "@/data/hooks";
import { continueToThread, finishesThread, neighboursOf, originOf, rememberOrigin } from "@/data/threadNav";
import { MOVE_TO_TRASH, STAR, UNSTAR } from "@/lib/copy";
import { deviceNoun } from "@/lib/device";
import { haptic } from "@/lib/haptics";
import { plural, t } from "@/lib/i18n";
import { actionSheet, confirmDestructive } from "@/lib/sheet";
import { usePalette } from "@/theme/ThemeProvider";
import { MIN_TOUCH, space } from "@/theme/tokens";

/** Height of the bottom toolbar above the safe area. */
const TOOLBAR = 56;
/** A sheet that was above this screen needs this long to slide away before the screen itself can go. */
const SHEET_DISMISS_MS = 420;

type ReplyMode = "reply" | "replyAll" | "forward";

/**
 * `/thread/<id>` shows a conversation. `/thread/lookup?messageIdHeader=…&threadId=…`
 * opens at once for a notification whose thread id is not known yet and finds
 * the conversation itself ("Opening message…" with a way to try again).
 */
export default function ThreadRoute() {
  const { id, messageIdHeader, threadId } = useLocalSearchParams<{ id: string; messageIdHeader?: string; threadId?: string }>();
  if (id === "lookup") return <ThreadLookup messageIdHeader={messageIdHeader} hubThreadId={threadId} />;
  // Keyed: another conversation in the same screen starts from a clean slate.
  return <ThreadScreen key={id} id={id} />;
}

// ───────────────────────────────────────────── opening from a notification ──

function ThreadLookup({ messageIdHeader, hubThreadId }: { messageIdHeader?: string; hubThreadId?: string }) {
  const client = useClient();
  const router = useRouter();
  const p = usePalette();
  const direct = useClientRoute()?.mode === "direct";
  const [failed, setFailed] = useState(false);
  const [slow, setSlow] = useState(false);
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    const ctrl = new AbortController();
    setSlow(false);
    const slowTimer = setTimeout(() => setSlow(true), 5000);
    // On this device's own copy the Hub's thread id means nothing: only the Message-ID finds it.
    // Mail that arrived a second ago has to be fetched first (the lookup itself starts that), and
    // an app woken by the tap may need a moment before its mail engine answers. Keep looking for
    // half a minute before asking the person to do anything.
    void client
      .resolveNotificationThread({ threadId: direct ? undefined : hubThreadId, messageIdHeader }, { signal: ctrl.signal, waitMs: direct ? 30_000 : 6000, intervalMs: 600 })
      .then((found) => {
        if (ctrl.signal.aborted) return;
        clearTimeout(slowTimer);
        if (found) router.setParams({ id: found, messageIdHeader: undefined, threadId: undefined });
        else setFailed(true);
      });
    return () => {
      clearTimeout(slowTimer);
      ctrl.abort();
    };
  }, [client, router, direct, hubThreadId, messageIdHeader, attempt]);

  return (
    <View style={[styles.center, { backgroundColor: p.groupedBackground }]}>
      <Stack.Screen options={{ title: "" }} />
      {failed ? (
        <EmptyState
          icon="mail"
          title={t("That message isn't on this {device} yet", { device: deviceNoun() })}
          message={t("It may still be on its way. Try again in a moment.")}
          action={
            <Button
              title={t("Try again")}
              kind="tinted"
              onPress={() => {
                setFailed(false);
                setAttempt((a) => a + 1);
              }}
            />
          }
        />
      ) : (
        <View style={styles.opening} accessible accessibilityLabel={t("Opening message")}>
          <Spinner />
          <Text variant="subhead" tone="secondary">
            {slow ? t("Getting this message from your mailbox…") : t("Opening message…")}
          </Text>
        </View>
      )}
    </View>
  );
}

// ─────────────────────────────────────────────────────────── conversation ──

/** Messages that were unread when the conversation opened, plus the latest one, start expanded. */
function initiallyExpanded(messages: readonly Message[]): ReadonlySet<ID> {
  const s = new Set<ID>();
  for (const m of messages) if (!m.seen) s.add(m.id);
  const last = messages[messages.length - 1];
  if (last) s.add(last.id);
  return s;
}

/** A conversation shown as a column beside its list: it has no header of its own and no screen to leave. */
export interface ThreadPane {
  show(id: ID | null): void;
}

export function ThreadScreen({ id, pane }: { id: ID; pane?: ThreadPane }) {
  const client = useClient();
  const router = useRouter();
  const navigation = useNavigation();
  const p = usePalette();
  const insets = useSafeAreaInsets();
  const thread = useThread(id);
  const messages = useThreadMessages(id);
  const settings = useSettings();
  const actions = useThreadActions();
  const fmt = useDateFormat();
  const myEmails = useMyEmails();
  const tags = useCollection("tag");
  const severalMailboxes = useMailboxColors().size > 1;
  const [loadError, setLoadError] = useState<unknown>(null);
  const [attempt, setAttempt] = useState(0);
  // Decided once, when the messages are first known: marking them read must not collapse them.
  const [expanded, setExpanded] = useState<ReadonlySet<ID> | null>(() => (messages?.length ? initiallyExpanded(messages) : null));
  if (expanded === null && messages?.length) setExpanded(initiallyExpanded(messages));
  const [showAllOlder, setShowAllOlder] = useState(false);
  useSnackbarInset(thread ? TOOLBAR : 0);

  // Cached messages are on screen already; this refreshes them (and fetches them the first time).
  useEffect(() => {
    const ctrl = new AbortController();
    client
      .loadThread(id, ctrl.signal)
      .then(() => {
        if (!ctrl.signal.aborted) setLoadError(null);
      })
      .catch((err: unknown) => {
        if (!ctrl.signal.aborted) setLoadError(err);
      });
    return () => ctrl.abort();
  }, [client, id, attempt]);

  // A load that failed tries again by itself when the connection is back.
  useEffect(() => {
    if (!loadError) return;
    let was = client.sync.connection.get().status;
    return client.sync.connection.subscribe((c) => {
      if (c.status === "online" && was !== "online") setAttempt((a) => a + 1);
      was = c.status;
    });
  }, [client, loadError]);

  // The conversations next to this one in the list it was opened from: fetched ahead,
  // so going on to one of them opens it complete. Remembered while this one is still in
  // the list: after it was archived it no longer has neighbours there.
  const neighbours = useRef<{ previous?: ID; next?: ID }>({});
  useEffect(() => {
    const update = () => {
      const n = neighboursOf(client, id);
      if (n.previous || n.next) neighbours.current = n;
    };
    update();
    const timer = setTimeout(() => {
      client.prefetchThread(neighbours.current.next);
      client.prefetchThread(neighbours.current.previous);
    }, 400);
    const off = client.cache.subscribe(originOf(id), update);
    return () => {
      clearTimeout(timer);
      off();
    };
  }, [client, id]);

  // Mark read on open (per settings).
  const markedRead = useRef(false);
  const unread = (thread?.unreadCount ?? 0) > 0;
  useEffect(() => {
    if (!unread || markedRead.current || settings.markReadOnOpen === "never") return;
    const timer = setTimeout(
      () => {
        markedRead.current = true;
        client.commands.markRead([id], true);
      },
      settings.markReadOnOpen === "delay" ? 2000 : 0,
    );
    return () => clearTimeout(timer);
  }, [client, id, unread, settings.markReadOnOpen]);

  // ── leaving ──
  // One rule for every way of being done with a conversation (archive, Trash, spam, delete,
  // move, snooze — from the toolbar or from a sheet): the next conversation of the list,
  // the previous one, or the list itself, as Settings → "After archiving" says.
  const leave = useCallback(() => {
    const after = client.store.getSingleton("settings").afterArchive;
    const { previous, next } = neighbours.current;
    const target = after === "next" ? (next ?? previous) : after === "previous" ? (previous ?? next) : undefined;
    const going = target && target !== id && client.store.get("thread", target) ? target : null;
    if (pane) {
      if (going) rememberOrigin(going, originOf(id));
      pane.show(going);
    } else if (going) continueToThread(router, id, going);
    else if (router.canGoBack()) router.back();
  }, [client, router, id, pane]);
  const leaveWhenBack = useRef(false);
  const known = useRef(!!thread);
  useEffect(
    () =>
      client.outbox.events.on("enqueued", ({ command }) => {
        if (!finishesThread(command, id)) return;
        // A sheet is on top (Snooze): it closes itself first; see the focus effect below.
        if (navigation.isFocused()) leave();
        else leaveWhenBack.current = true;
      }),
    [client, id, navigation, leave],
  );
  // The conversation no longer exists (deleted forever, here or on another device).
  useEffect(() => {
    if (thread) known.current = true;
    else if (known.current && navigation.isFocused()) leave();
  }, [thread, navigation, leave]);
  useFocusEffect(
    useCallback(() => {
      const gone = known.current && !client.store.get("thread", id);
      if (!leaveWhenBack.current && !gone) return;
      leaveWhenBack.current = false;
      const timer = setTimeout(() => {
        if (navigation.isFocused()) leave();
      }, SHEET_DISMISS_MS);
      return () => clearTimeout(timer);
    }, [client, id, navigation, leave]),
  );

  const lastMessage = messages?.[messages.length - 1];
  const lastId = lastMessage?.id;

  const reply = useCallback(
    (mode: ReplyMode, messageId?: ID) => {
      const target = messageId ?? lastId;
      if (target) router.push({ pathname: "/compose", params: { mode, messageId: target } });
    },
    [router, lastId],
  );

  const toggleMessage = useCallback((mid: ID) => {
    haptic.selection();
    setExpanded((prev) => {
      const next = new Set(prev ?? []);
      if (next.has(mid)) next.delete(mid);
      else next.add(mid);
      return next;
    });
  }, []);

  // Nothing at all is known about this conversation (opened from a link or notification).
  if (!thread && !messages) {
    return (
      <View style={[styles.center, { backgroundColor: p.groupedBackground }]}>
        {pane ? null : <Stack.Screen options={{ title: "" }} />}
        {loadError ? <ErrorState error={loadError} title={t("Couldn't open this conversation")} onRetry={() => setAttempt((a) => a + 1)} /> : <Spinner />}
      </View>
    );
  }

  const subject = thread?.subject || lastMessage?.subject || t("(no subject)");
  const threadTags = (thread?.tagIds ?? []).map((tagId) => tags.get(tagId)).filter((tag) => !!tag);
  const list = messages ?? [];
  const open = expanded ?? NONE;
  // Long conversations fold their middle — unless something in it is open (it was unread).
  const middleOpen = list.slice(1, -2).some((m) => open.has(m.id));
  const collapseOlder = !showAllOlder && list.length > 4 && !middleOpen;
  const visible: (Message | { kind: "older"; count: number })[] = collapseOlder ? [list[0]!, { kind: "older", count: list.length - 3 }, ...list.slice(-2)] : list;

  const replyMenu = () => {
    haptic.longPress();
    actionSheet({
      options: [
        { label: t("Reply"), onPress: () => reply("reply") },
        { label: t("Reply all"), onPress: () => reply("replyAll") },
        { label: t("Forward"), onPress: () => reply("forward") },
      ],
    });
  };

  const moreActions = () => thread && router.push({ pathname: "/actions", params: lastId ? { id: thread.id, messageId: lastId, from: "thread" } : { id: thread.id, from: "thread" } });

  return (
    <>
      {pane ? null : (
        <Stack.Screen
          options={{
            title: "",
            headerRight: () =>
              thread ? (
                <View style={styles.headerRight}>
                  <HeaderButton icon={thread.flagged ? "starFill" : "starred"} label={thread.flagged ? UNSTAR : STAR} color={thread.flagged ? p.star : p.accent} onPress={() => actions.flag([thread.id], !thread.flagged)} />
                  <HeaderButton icon="moreCircle" label={t("More actions")} onPress={moreActions} />
                </View>
              ) : null,
          }}
        />
      )}
      <ScrollView contentInsetAdjustmentBehavior="automatic" style={{ backgroundColor: p.background }} contentContainerStyle={[styles.content, styles.measure, { paddingBottom: insets.bottom + TOOLBAR + space.xxl }]}>
        <View style={styles.subjectBlock}>
          <Text variant="title2" selectable accessibilityRole="header">
            {subject}
          </Text>
          {thread ? <ThreadChips thread={thread} fmt={fmt} showMailbox={severalMailboxes} tags={threadTags} /> : null}
        </View>

        {thread?.screened ? <ScreenerBanner thread={thread} onDecide={(d) => actions.screen(thread.lastFrom.email, d)} /> : null}

        {messages === undefined ? (
          loadError ? (
            <ErrorState error={loadError} title={t("Couldn't load this conversation")} onRetry={() => setAttempt((a) => a + 1)} />
          ) : thread ? (
            <PendingCard thread={thread} fmt={fmt} />
          ) : null
        ) : null}

        {visible.map((item) =>
          "kind" in item ? (
            <Pressable
              key="older"
              onPress={() => setShowAllOlder(true)}
              accessibilityRole="button"
              accessibilityLabel={plural(item.count, "Show {n} older message", "Show {n} older messages")}
              style={({ pressed }) => [styles.older, { borderTopColor: p.separator }, pressed && styles.pressed]}
            >
              <Text variant="subhead" tone="accent" weight="600">
                {plural(item.count, "{n} older message", "{n} older messages")}
              </Text>
            </Pressable>
          ) : (
            <MessageCard
              key={item.id}
              message={item}
              expanded={list.length === 1 || open.has(item.id)}
              isLast={item.id === lastId}
              single={list.length === 1}
              threadId={id}
              myEmails={myEmails}
              fmt={fmt}
              onToggle={toggleMessage}
              onReply={reply}
            />
          ),
        )}
      </ScrollView>

      {thread && Platform.OS === "ios" && !pane ? (
        // The system toolbar: the same floating glass as the header on iOS 26 (a translucent bar
        // before), instead of an opaque slab of our own.
        <Stack.Toolbar placement="bottom">
          {thread.inInbox ? (
            <Stack.Toolbar.Button icon={sfSymbol("archive")} accessibilityLabel={t("Archive")} tintColor={p.accent} onPress={() => actions.archive([thread.id])} />
          ) : (
            <Stack.Toolbar.Button icon={sfSymbol("inbox")} accessibilityLabel={t("Move to Inbox")} tintColor={p.accent} onPress={() => actions.moveToInbox([thread.id])} />
          )}
          <Stack.Toolbar.Spacer />
          <Stack.Toolbar.Button icon={sfSymbol("trash")} accessibilityLabel={MOVE_TO_TRASH} tintColor={p.accent} onPress={() => actions.trash([thread.id])} />
          <Stack.Toolbar.Spacer />
          <Stack.Toolbar.Button icon={sfSymbol("move")} accessibilityLabel={t("Move")} tintColor={p.accent} onPress={() => actions.openMove([thread.id], "thread")} />
          <Stack.Toolbar.Spacer />
          <Stack.Toolbar.Button icon={sfSymbol("snoozed")} accessibilityLabel={t("Snooze")} tintColor={p.accent} onPress={() => actions.openSnooze([thread.id], "snooze", true)} />
          <Stack.Toolbar.Spacer />
          {/* Tap: the default reply. Reply all and Forward are under each message (and in its menu). */}
          <Stack.Toolbar.Button
            icon={sfSymbol(settings.defaultReply === "replyAll" ? "replyAll" : "reply")}
            accessibilityLabel={settings.defaultReply === "replyAll" ? t("Reply all") : t("Reply")}
            tintColor={p.accent}
            onPress={() => reply(settings.defaultReply)}
          />
        </Stack.Toolbar>
      ) : thread ? (
        <View
          style={[styles.toolbar, { paddingBottom: insets.bottom + 6, paddingLeft: insets.left, paddingRight: insets.right, backgroundColor: p.background }]}
          accessibilityRole="toolbar"
        >
          {thread.inInbox ? (
            <ToolbarButton icon="archive" label={t("Archive")} onPress={() => actions.archive([thread.id])} />
          ) : (
            <ToolbarButton icon="inbox" label={t("Move to Inbox")} onPress={() => actions.moveToInbox([thread.id])} />
          )}
          <ToolbarButton icon="trash" label={MOVE_TO_TRASH} onPress={() => actions.trash([thread.id])} />
          <ToolbarButton icon="move" label={t("Move")} onPress={() => actions.openMove([thread.id], "thread")} />
          <ToolbarButton icon="snoozed" label={t("Snooze")} onPress={() => actions.openSnooze([thread.id], "snooze", true)} />
          <ToolbarButton
            icon={settings.defaultReply === "replyAll" ? "replyAll" : "reply"}
            label={settings.defaultReply === "replyAll" ? t("Reply all") : t("Reply")}
            hint={t("Touch and hold for Reply, Reply all and Forward")}
            onPress={() => reply(settings.defaultReply)}
            onLongPress={replyMenu}
          />
          {/* In a column these have no header to live in. */}
          {pane ? (
            <>
              <ToolbarButton icon={thread.flagged ? "starFill" : "starred"} label={thread.flagged ? UNSTAR : STAR} onPress={() => actions.flag([thread.id], !thread.flagged)} />
              <ToolbarButton icon="moreCircle" label={t("More actions")} onPress={moreActions} />
            </>
          ) : null}
        </View>
      ) : null}
    </>
  );
}

const NONE: ReadonlySet<ID> = new Set();

function ThreadChips({ thread, fmt, showMailbox, tags }: { thread: ThreadSummary; fmt: DateFormat; showMailbox: boolean; tags: ({ id: ID; name: string; color: string } | undefined)[] }) {
  const client = useClient();
  const actions = useThreadActions();
  const p = usePalette();
  const id = thread.id;
  const snoozed = isSnoozed(thread);
  // With one mailbox its address on every conversation says nothing.
  const mailboxes: Mailbox[] = [];
  if (showMailbox) {
    for (const mid of thread.mailboxIds) {
      const m = client.store.get("mailbox", mid);
      if (m) mailboxes.push(m);
    }
  }
  if (!mailboxes.length && !tags.length && !snoozed && !thread.followUpAt && !thread.muted) return null;
  return (
    <View style={styles.meta}>
      {mailboxes.map((m) => (
        <Chip key={m.id} label={m.email} color={m.color} />
      ))}
      {tags.map((tag) => (tag ? <Chip key={tag.id} label={tag.name} color={tag.color} accessibilityLabel={t("Tag {name}. Opens tags", { name: tag.name })} onPress={() => actions.openTags([id])} /> : null))}
      {snoozed ? <Chip icon="snoozed" color={p.swipeSnooze} label={fmt.futureDate(thread.snoozedUntil!)} accessibilityLabel={t("Snoozed until {date}", { date: fmt.futureDate(thread.snoozedUntil!) })} onRemove={() => actions.unsnooze([id])} /> : null}
      {thread.followUpAt ? <Chip icon="alarm" color={p.warning} label={t("Follow-up {date}", { date: fmt.futureDate(thread.followUpAt) })} onRemove={() => actions.followUp([id], null)} /> : null}
      {thread.muted ? <Chip icon="mute" label={t("Muted")} onRemove={() => actions.mute([id], false)} /> : null}
    </View>
  );
}

/** The conversation's messages are being fetched: what the list already knew about it stands in. */
function PendingCard({ thread, fmt }: { thread: ThreadSummary; fmt: DateFormat }) {
  const p = usePalette();
  return (
    <View style={[styles.card, { borderTopColor: p.separator }]} accessible accessibilityLabel={t("From {sender}. {snippet}. Loading the conversation", { sender: displayName(thread.lastFrom), snippet: thread.snippet })}>
      <View style={[styles.cardHeadMain, styles.cardHeadInset, styles.pendingHead]}>
        <Avatar address={thread.lastFrom} size={38} />
        <View style={styles.flex}>
          <View style={styles.row}>
            <Text variant="headline" numberOfLines={1} style={styles.flex}>
              {displayName(thread.lastFrom)}
            </Text>
            <Text variant="footnote" tone="secondary">
              {fmt.listDate(thread.lastMessageAt)}
            </Text>
          </View>
        </View>
      </View>
      <View style={styles.cardBody}>
        {thread.snippet ? (
          <Text variant="body" tone="secondary" numberOfLines={4}>
            {thread.snippet}
          </Text>
        ) : null}
        <Spinner style={styles.pendingSpinner} />
      </View>
    </View>
  );
}

function ToolbarButton({ icon, label, hint, onPress, onLongPress }: { icon: IconName; label: string; hint?: string; onPress: () => void; onLongPress?: () => void }) {
  const p = usePalette();
  return (
    <Pressable
      onPress={onPress}
      onLongPress={onLongPress}
      delayLongPress={350}
      accessibilityRole="button"
      accessibilityLabel={label}
      accessibilityHint={hint}
      style={({ pressed }) => [styles.toolbarButton, pressed && styles.pressed]}
    >
      <Icon name={icon} size={23} color={p.accent} />
    </Pressable>
  );
}

function ScreenerBanner({ thread, onDecide }: { thread: ThreadSummary; onDecide: (d: "allow" | "block") => void }) {
  const p = usePalette();
  return (
    <View style={[styles.screener, { backgroundColor: p.accentSoft }]}>
      <Icon name="screener" size={22} color={p.accent} />
      <View style={styles.flex}>
        <Text variant="subhead" weight="600">
          {t("First message from {sender}", { sender: displayName(thread.lastFrom) })}
        </Text>
        <Text variant="footnote" tone="secondary">
          {t("Allow to let future mail into your inbox, or block to send it to Spam.")}
        </Text>
        <View style={styles.screenerActions}>
          <Button title={t("Allow")} kind="tinted" onPress={() => onDecide("allow")} style={styles.flex} />
          <Button title={t("Block")} kind="tinted" destructive onPress={() => onDecide("block")} style={styles.flex} />
        </View>
      </View>
    </View>
  );
}

// ───────────────────────────────────────────────────────────── message ──

function recipientNames(message: Message, myEmails: ReadonlySet<string>): string {
  const names: string[] = [];
  for (const a of [...message.to, ...message.cc]) {
    const n = myEmails.has(a.email.toLowerCase()) ? t("me") : displayName(a);
    if (!names.includes(n)) names.push(n);
  }
  return names.join(", ");
}

const addresses = (list: Address[]) => list.map((a) => (a.name ? `${a.name} <${a.email}>` : a.email)).join(", ");

const MessageCard = memo(function MessageCard({
  message,
  expanded,
  isLast,
  single,
  threadId,
  myEmails,
  fmt,
  onToggle,
  onReply,
}: {
  message: Message;
  expanded: boolean;
  isLast: boolean;
  /** The only message of its conversation: it cannot be collapsed. */
  single: boolean;
  threadId: ID;
  myEmails: ReadonlySet<string>;
  fmt: DateFormat;
  onToggle: (id: ID) => void;
  onReply: (mode: ReplyMode, messageId?: ID) => void;
}) {
  const p = usePalette();
  const router = useRouter();
  const actions = useThreadActions();
  const scamCheck = useSingleton("hub")?.capabilities.includes("scamCheck") ?? false;
  const risky = scamCheck && !!message.risk && !myEmails.has(message.from.email.toLowerCase());
  const held = useHeld(message);
  const folders = useCollection("folder");
  const inSpam = message.folderIds.some((f) => folders.get(f)?.role === "spam");
  const [details, setDetails] = useState(false);
  const [remote, setRemote] = useState<"load" | undefined>(undefined);
  const [body, setBody] = useState<MessageBody | null>(null);
  const [imagesFailed, setImagesFailed] = useState(false);

  const onLoadFailed = useCallback((which: "load" | "block" | undefined) => {
    if (which !== "load") return;
    setImagesFailed(true);
    setRemote(undefined);
  }, []);

  const loadImages = () => {
    setImagesFailed(false);
    setRemote("load");
  };

  const recipients = recipientNames(message, myEmails);
  const sender = displayName(message.from);
  const date = fmt.listDate(message.date);
  const blocked = body?.remoteContent === "blocked";

  const unsubscribe = () =>
    confirmDestructive({
      title: t("Unsubscribe from {sender}?", { sender }),
      message: t("The sender is asked to stop sending you these emails."),
      confirmLabel: t("Unsubscribe"),
      onConfirm: () => actions.unsubscribe(threadId, message.from),
    });

  const menu = () =>
    actionSheet({
      options: [
        { label: t("Reply"), onPress: () => onReply("reply", message.id) },
        { label: t("Reply all"), onPress: () => onReply("replyAll", message.id) },
        { label: t("Forward"), onPress: () => onReply("forward", message.id) },
        { label: t("View full size"), onPress: () => router.push(messageViewerHref(message.id, remote)) },
      ],
    });

  return (
    <View style={[styles.card, { borderTopColor: p.separator }]}>
      <View style={styles.cardHead}>
        <Pressable
          // One message: there is nothing to collapse to; the sender row shows who it went to instead.
          onPress={single ? () => setDetails((d) => !d) : () => onToggle(message.id)}
          accessibilityRole="button"
          accessibilityState={single ? { expanded: details } : { expanded }}
          accessibilityLabel={
            expanded
              ? t("From {sender}, {date}", { sender, date: fmt.fullDate(message.date) })
              : t("From {sender}, {date}, {snippet}", { sender, date: fmt.fullDate(message.date), snippet: message.snippet })
          }
          accessibilityHint={single ? (details ? t("Hides the addresses") : t("Shows the addresses")) : expanded ? t("Collapses the message") : t("Expands the message")}
          // Collapsed rows have no "…" button at the right, so they need their own right inset.
          style={[styles.cardHeadMain, !expanded && styles.cardHeadInset]}
        >
          <Avatar address={message.from} size={38} />
          <View style={styles.flex}>
            <View style={styles.row}>
              <Text variant="headline" numberOfLines={1} style={styles.flex}>
                {sender}
              </Text>
              {message.attachments.some((a) => !a.inline) ? <Icon name="attach" size={13} color={p.textSecondary} /> : null}
              <Text variant="footnote" tone="secondary">
                {date}
              </Text>
            </View>
            {expanded ? (
              <Text variant="footnote" tone="secondary" numberOfLines={1}>
                {t("to {recipients}", { recipients: recipients || t("undisclosed recipients") })}
              </Text>
            ) : (
              <Text variant="subhead" tone="secondary" numberOfLines={2}>
                {message.snippet}
              </Text>
            )}
          </View>
        </Pressable>
        {expanded ? (
          <Pressable onPress={menu} accessibilityRole="button" accessibilityLabel={t("More actions for the message from {sender}", { sender })} style={({ pressed }) => [styles.cardMenu, pressed && styles.pressed]}>
            <Icon name="more" size={18} color={p.accent} />
          </Pressable>
        ) : null}
      </View>

      {expanded ? (
        <View style={styles.cardBody}>
          <Pressable
            onPress={() => setDetails((d) => !d)}
            accessibilityRole="button"
            accessibilityState={{ expanded: details }}
            accessibilityLabel={details ? t("Hide details") : t("Show details")}
            style={({ pressed }) => [styles.detailsToggle, pressed && styles.pressed]}
          >
            <Text variant="footnote" tone="accent" weight="600">
              {details ? t("Hide details") : t("Details")}
            </Text>
            <Icon name={details ? "chevronUp" : "chevronDown"} size={10} color={p.accent} weight="semibold" />
          </Pressable>
          {details ? (
            <View style={styles.details}>
              <Detail label={t("From")} value={addresses([message.from])} />
              {message.to.length ? <Detail label={t("To")} value={addresses(message.to)} /> : null}
              {message.cc.length ? <Detail label="Cc" value={addresses(message.cc)} /> : null}
              {message.replyTo.length ? <Detail label={t("Reply-To")} value={addresses(message.replyTo)} /> : null}
              <Detail label={t("Date")} value={fmt.fullDate(message.date)} />
            </View>
          ) : null}
          {risky ? (
            <RiskBanner message={message} onSpam={inSpam ? undefined : () => actions.spam([threadId])} onSafe={() => actions.markSafe([threadId])} />
          ) : (
            // Marked safe: only the first-time note is left to say.
            <SecurityWarnings warnings={message.markedSafe ? message.warnings.filter((w) => w.kind === "first_time_sender") : message.warnings} />
          )}
          {message.invite ? <InviteCard message={message} invite={message.invite} /> : null}
          {(blocked || imagesFailed) && !held ? (
            <RemoteImagesBanner
              trackers={body?.trackersBlocked ?? 0}
              state={remote === "load" ? "loading" : imagesFailed ? "failed" : "blocked"}
              onLoad={loadImages}
              onAlways={
                message.from.email
                  ? () => {
                      actions.allowImages(message.from);
                      loadImages();
                    }
                  : undefined
              }
            />
          ) : null}
          {message.bodyState === "unavailable" ? (
            <Text variant="subhead" tone="secondary">
              {t("This message's content isn't available.")}
            </Text>
          ) : (
            <MessageBodyView message={message} remote={remote} onBody={setBody} onLoadFailed={onLoadFailed} />
          )}
          <AttachmentList attachments={message.attachments} />
          {/* One row under the message: the replies, and Unsubscribe for a mailing list. */}
          <View style={styles.msgActions}>
            <SmallAction icon="reply" label={t("Reply")} onPress={() => onReply("reply", message.id)} />
            <SmallAction icon="replyAll" label={t("Reply all")} onPress={() => onReply("replyAll", message.id)} />
            <SmallAction icon="forward" label={t("Forward")} onPress={() => onReply("forward", message.id)} />
            {isLast && !held && message.listUnsubscribe ? <SmallAction icon="unsubscribe" label={t("Unsubscribe")} accessibilityLabel={t("Unsubscribe from {sender}", { sender })} onPress={unsubscribe} /> : null}
          </View>
        </View>
      ) : null}
    </View>
  );
});

function Detail({ label, value }: { label: string; value: string }) {
  return (
    <View style={styles.detailRow}>
      <Text variant="footnote" tone="secondary" style={styles.detailLabel}>
        {label}
      </Text>
      <Text variant="footnote" selectable style={styles.flex}>
        {value}
      </Text>
    </View>
  );
}

function SmallAction({ icon, label, accessibilityLabel, onPress }: { icon: IconName; label: string; accessibilityLabel?: string; onPress: () => void }) {
  const p = usePalette();
  return (
    <Pressable onPress={onPress} accessibilityRole="button" accessibilityLabel={accessibilityLabel ?? label} style={({ pressed }) => [styles.smallAction, pressed && styles.pressed]}>
      <Icon name={icon} size={16} color={p.accent} />
      <Text variant="footnote" weight="600" tone="accent">
        {label}
      </Text>
    </Pressable>
  );
}

const styles = StyleSheet.create({
  // A line of text longer than this is hard to read.
  measure: { width: "100%", maxWidth: 800, alignSelf: "center" },
  center: { flex: 1, alignItems: "center", justifyContent: "center" },
  opening: { alignItems: "center", gap: space.md },
  pressed: { opacity: 0.5 },
  // Messages run edge to edge on the screen background, divided by hairlines (no cards in a margin):
  // designed mail gets the whole width.
  content: {},
  headerRight: { flexDirection: "row", gap: 2 },
  // One 16 pt text inset for everything on this screen: subject, sender rows, body, notices, actions.
  subjectBlock: { paddingHorizontal: space.lg, paddingTop: 6, paddingBottom: space.md, gap: space.sm },
  meta: { flexDirection: "row", flexWrap: "wrap", gap: 6 },
  older: { alignItems: "center", justifyContent: "center", minHeight: MIN_TOUCH, borderTopWidth: StyleSheet.hairlineWidth },
  card: { borderTopWidth: StyleSheet.hairlineWidth },
  cardHead: { flexDirection: "row", alignItems: "flex-start" },
  cardHeadMain: { flex: 1, flexDirection: "row", gap: 10, paddingVertical: space.md, paddingLeft: space.lg, alignItems: "flex-start" },
  cardHeadInset: { paddingRight: space.lg },
  cardMenu: { width: MIN_TOUCH, minHeight: MIN_TOUCH + 4, marginRight: space.xs, alignItems: "center", justifyContent: "center" },
  cardBody: { paddingHorizontal: space.lg, paddingBottom: space.md, gap: 10 },
  pendingHead: { paddingRight: space.lg },
  pendingSpinner: { alignSelf: "flex-start", marginTop: 2 },
  row: { flexDirection: "row", alignItems: "center", gap: 6 },
  flex: { flex: 1 },
  // A text link with a full 44 pt touch height, pulled up under the sender row.
  detailsToggle: { flexDirection: "row", alignItems: "center", gap: 4, alignSelf: "flex-start", minHeight: MIN_TOUCH, marginTop: -space.md, marginBottom: -space.sm, paddingRight: space.md },
  // The addresses sit inline under "Details", without a box around them.
  details: { gap: 4, paddingBottom: space.xs },
  detailRow: { flexDirection: "row", gap: space.sm },
  detailLabel: { width: 64 },
  msgActions: { flexDirection: "row", columnGap: space.lg, flexWrap: "wrap" },
  // Plain text actions (no pill backgrounds): the reply bar below the message, not more boxes.
  smallAction: { flexDirection: "row", alignItems: "center", gap: 6, minHeight: MIN_TOUCH },
  toolbar: {
    position: "absolute",
    left: 0,
    right: 0,
    bottom: 0,
    flexDirection: "row",
    justifyContent: "space-around",
    paddingTop: 6,
  },
  toolbarButton: { flex: 1, minWidth: MIN_TOUCH, minHeight: MIN_TOUCH, alignItems: "center", justifyContent: "center" },
  // A full-width tinted band, like the other notices on this screen (no card in a margin).
  screener: { flexDirection: "row", gap: space.md, paddingHorizontal: space.lg, paddingVertical: space.md },
  screenerActions: { flexDirection: "row", gap: 10, marginTop: 10 },
});
