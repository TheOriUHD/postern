import { changesSearchMembership, matchesQuery, queryKey, tokenizeQuery } from "@postern/core";
import type { Command, ID, ServerSearchResult, ThreadListQuery, ThreadSummary } from "@postern/protocol";
import { CloudDownload, TriangleAlert } from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useCollection, useHasCapability } from "../../app/hooks";
import { useMC } from "../../app/session";
import { Spinner } from "../../components/ui";
import { errorText, serverSentence } from "../../lib/errors";
import { plural, t } from "../../lib/i18n";

/** True when the query has words of its own (operators alone have no relevance to rank by). */
export function hasFreeText(q: string | undefined): boolean {
  return !!q && tokenizeQuery(q).some((tok) => !tok.op && !tok.negated && !tok.or && !/^(and|or)$/i.test(tok.value) && tok.value.trim().length > 0);
}

/** Put conversations a search found into the store (rows read them there), keeping newer copies. */
function keep(store: ReturnType<typeof useMC>["store"], threads: readonly ThreadSummary[]): ID[] {
  store.transaction(() => {
    for (const th of threads) if (!store.get("thread", th.id)) store.upsert("thread", th);
  });
  return threads.map((th) => th.id);
}

const NO_RESULTS: ID[] = [];

/** Exclude definitively out-of-scope (including wholly trashed) or deleted extra results. */
export function visibleSearchResults(ids: ID[], q: string | undefined, scope: { space?: ID; mailbox?: string }, threads: ReadonlyMap<ID, ThreadSummary>, ctx: Parameters<typeof matchesQuery>[2]): ID[] {
  return ids.filter((id) => {
    const thread = threads.get(id);
    return !!thread && matchesQuery(thread, { view: "search", q, ...scope }, ctx) !== false;
  });
}

function useVisibleSearchResults(ids: ID[], q: string | undefined, scope: { space?: ID; mailbox?: string }): ID[] {
  const threads = useCollection("thread");
  const folders = useCollection("folder");
  const spaces = useCollection("space");
  return useMemo(() => visibleSearchResults(ids, q, scope, threads, { folders, spaces, now: Date.now() }), [ids, q, scope.space, scope.mailbox, threads, folders, spaces]); // eslint-disable-line react-hooks/exhaustive-deps
}

/**
 * "Top results": the best matches by relevance for a search with free text (capability
 * "searchTop"), shown above the newest-first list. Empty while loading, on error, or without words.
 */
export function useTopResults(q: string | undefined, scope: { space?: ID; mailbox?: string }): ID[] {
  const mc = useMC();
  const available = useHasCapability("searchTop");
  const [top, setTop] = useState<{ key: string; ids: ID[] } | null>(null);
  const key = `${q ?? ""}|${scope.space ?? ""}|${scope.mailbox ?? ""}`;
  const wanted = available && hasFreeText(q);
  const [revision, setRevision] = useState(0);
  const generation = useRef(0);
  useEffect(() => {
    if (!wanted) return;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const bump = () => {
      generation.current++;
      clearTimeout(timer);
      timer = setTimeout(() => setRevision((value) => value + 1), 250);
    };
    const offMove = mc.outbox.events.on("confirmed", ({ command }) => {
      if (changesSearchMembership(command)) bump();
    });
    const offFeed = mc.sync.events.on("changes", (changes) => {
      if (changes.some((change) => change.entity === "thread" || change.entity === "message" || (change.entity === "invalidate" && change.id === "threads"))) bump();
    });
    return () => { offMove(); offFeed(); clearTimeout(timer); };
  }, [mc, wanted]);
  useEffect(() => {
    if (!wanted || !q) return;
    const ctrl = new AbortController();
    const currentGeneration = generation.current;
    mc.api.search
      .top({ q, space: scope.space, mailbox: scope.mailbox, limit: 3 }, ctrl.signal)
      .then((r) => {
        if (!ctrl.signal.aborted && generation.current === currentGeneration) setTop({ key, ids: keep(mc.store, r.threads.slice(0, 3)) });
      })
      .catch(() => undefined);
    return () => ctrl.abort();
  }, [mc, wanted, key, revision]); // eslint-disable-line react-hooks/exhaustive-deps
  return useVisibleSearchResults(wanted && top?.key === key ? top.ids : NO_RESULTS, q, scope);
}

type ArchiveStore = ReturnType<typeof useMC>["store"];
export interface ArchivedSearchRows { threads: Set<ID>; messages: Set<ID> }

/** A normal search covers all mail, including Archive. Hide only mail archived while the user
 * processes this particular search; a new search and explicit folder searches still find it. */
export function hidesArchivedSearchRows(query: ThreadListQuery): boolean {
  return query.view === "search" && !!query.q && !/\bin\s*:/i.test(query.q);
}

/** Capture only Inbox mail that Archive can actually move. Message-level actions never hide a
 * multi-message conversation: its other messages may still match the query. */
export function archivedRowsFor(store: ArchiveStore, command: Command): ArchivedSearchRows {
  const threads = new Set<ID>();
  const messages = new Set<ID>();
  if (command.type === "thread.archive") {
    for (const id of command.threadIds) if (store.baseThread(id)?.inInbox) threads.add(id);
  } else if (command.type === "message.archive") {
    for (const id of command.messageIds) {
      const row = store.get("messageRow", id);
      const base = store.baseMessage(id);
      if (!row?.inInbox && !base?.folderIds.some((folder) => store.get("folder", folder)?.role === "inbox")) continue;
      messages.add(id);
      const tid = row?.id ?? base?.threadId;
      if (tid && store.baseThread(tid)?.messageCount === 1) threads.add(tid);
    }
  }
  return { threads, messages };
}

export function filterArchivedSearchRows(ids: readonly ID[], records: ReadonlyMap<ID, ArchivedSearchRows>, store: ArchiveStore, messageMode: boolean): readonly ID[] {
  if (!records.size) return ids;
  const visible = ids.filter((id) => ![...records.values()].some((record) => {
    const row = messageMode ? store.get("messageRow", id) : undefined;
    return record.messages.has(id) || record.threads.has(row?.id ?? id);
  }));
  return visible.length === ids.length ? ids : visible;
}

/** Transient presentation state, deliberately kept out of the global cache and persisted mail. */
export function useArchivedSearchRows(query: ThreadListQuery): ReadonlyMap<ID, ArchivedSearchRows> {
  const mc = useMC();
  const key = queryKey(query);
  const enabled = hidesArchivedSearchRows(query);
  const [state, setState] = useState<{ key: string; records: Map<ID, ArchivedSearchRows> }>({ key, records: new Map() });
  useEffect(() => {
    let active = true;
    const records = new Map<ID, ArchivedSearchRows>();
    const publish = () => { if (active) setState({ key, records: new Map(records) }); };
    publish();
    if (!enabled) return;
    const off = mc.outbox.events.on("enqueued", ({ command, handle }) => {
      if (command.type === "thread.archive" || command.type === "message.archive") {
        const record = archivedRowsFor(mc.store, command);
        if (!record.threads.size && !record.messages.size) return;
        records.set(command.id, record);
        publish();
        void handle.done.then((result) => { if (!result.ok && records.delete(command.id)) publish(); });
      } else if (command.type === "command.restore") {
        const previous = records.get(command.commandId);
        if (!previous) return;
        records.delete(command.commandId);
        publish();
        void handle.done.then((result) => { if (!result.ok) { records.set(command.commandId, previous); publish(); } });
      } else if (command.type === "thread.moveToInbox" || command.type === "message.moveToInbox") {
        // Older Hubs undo with inverse commands rather than command.restore.
        const restored = new Map<ID, ArchivedSearchRows>();
        for (const [id, record] of records) {
          const threads = new Set(record.threads), messages = new Set(record.messages);
          if (command.type === "thread.moveToInbox") command.threadIds.forEach((tid) => threads.delete(tid));
          else command.messageIds.forEach((mid) => { messages.delete(mid); const tid = mc.store.baseMessage(mid)?.threadId ?? mc.store.get("messageRow", mid)?.id; if (tid) threads.delete(tid); });
          if (threads.size !== record.threads.size || messages.size !== record.messages.size) {
            restored.set(id, record);
            if (threads.size || messages.size) records.set(id, { threads, messages }); else records.delete(id);
          }
        }
        if (restored.size) {
          publish();
          void handle.done.then((result) => { if (!result.ok) { for (const [id, record] of restored) records.set(id, record); publish(); } });
        }
      }
    });
    return () => { active = false; off(); };
  }, [mc, key, enabled]);
  return enabled && state.key === key ? state.records : EMPTY_ARCHIVED_ROWS;
}
const EMPTY_ARCHIVED_ROWS = new Map<ID, ArchivedSearchRows>();

export type ServerSearchState = { status: "idle" } | { status: "loading" } | { status: "done"; ids: ID[]; mailboxes: ServerSearchResult["mailboxes"] } | { status: "error"; message: string };

/** "Search on server" (capability "searchServer"): asked for by the user, forgotten when the query changes. */
export function useServerSearch(q: string | undefined, scope: { space?: ID; mailbox?: string }) {
  const mc = useMC();
  const available = useHasCapability("searchServer");
  const key = `${q ?? ""}|${scope.space ?? ""}|${scope.mailbox ?? ""}`;
  const [state, setState] = useState<{ key: string; s: ServerSearchState }>({ key, s: { status: "idle" } });
  const request = useRef(0);
  useEffect(() => {
    // Never commit a provider response to a later instance of this search (A → B → A).
    request.current++;
    setState({ key, s: { status: "idle" } });
    return () => { request.current++; };
  }, [key]);
  useEffect(() => mc.outbox.events.on("confirmed", ({ command }) => {
    if (!changesSearchMembership(command)) return;
    // The provider may have found mail just before it was moved. Don't import an old response
    // or repeat a provider search on the user's behalf; completed results use live membership.
    request.current++;
    setState((cur) => cur.s.status === "loading" ? { key, s: { status: "idle" } } : cur);
  }), [mc, key]);
  const run = useCallback(() => {
    if (!q?.trim()) return;
    const id = ++request.current;
    setState({ key, s: { status: "loading" } });
    mc.api.search.server({ q, space: scope.space, mailbox: scope.mailbox }).then(
      (r) => {
        if (request.current === id) setState({ key, s: { status: "done", ids: keep(mc.store, r.threads), mailboxes: r.mailboxes } });
      },
      (e: unknown) => {
        if (request.current === id) setState({ key, s: { status: "error", message: errorText(e) } });
      },
    );
  }, [mc, key]); // eslint-disable-line react-hooks/exhaustive-deps
  const s: ServerSearchState = state.key === key ? state.s : { status: "idle" };
  const visible = useVisibleSearchResults(s.status === "done" ? s.ids : NO_RESULTS, q, scope);
  const filtered = useMemo(() => s.status === "done" ? { ...s, ids: visible } : s, [s, visible]);
  return { available: available && !!q?.trim(), state: filtered, run };
}

/**
 * The end of the search results: a "Search on server" button, then a spinner while the providers
 * answer, then what they found (the rows are in the list above) and a note for each mailbox that
 * couldn't be searched.
 */
export function ServerSearchFooter({ state, extra, onRun }: { state: ServerSearchState; extra: number; onRun: () => void }) {
  const mailboxes = useCollection("mailbox");
  const notes = useMemo(() => {
    if (state.status !== "done") return [];
    return state.mailboxes
      .filter((m) => m.status !== "searched")
      .map((m) => {
        const email = mailboxes.get(m.mailboxId)?.email ?? t("A mailbox");
        return { id: m.mailboxId, text: m.status === "unsupported" ? t("{email} can't be searched on the server.", { email }) : t("{email} couldn't be searched. {reason}", { email, reason: serverSentence(m.error) ?? "" }).trim() };
      });
  }, [state, mailboxes]);
  return (
    <div className="server-search" aria-live="polite">
      {state.status === "idle" && (
        <button type="button" className="btn btn-sm" onClick={onRun}>
          <CloudDownload aria-hidden /> {t("Search on server")}
        </button>
      )}
      {state.status === "loading" && (
        <span className="server-search-busy">
          <Spinner size={14} /> {t("Asking your mail providers…")}
        </span>
      )}
      {state.status === "error" && (
        <span className="server-search-note" role="alert">
          <TriangleAlert aria-hidden /> {t("Couldn't search on the server. {reason}", { reason: state.message })}
          <button type="button" className="link-btn" onClick={onRun}>
            {t("Try again")}
          </button>
        </span>
      )}
      {state.status === "done" && <span className="server-search-done">{extra > 0 ? plural(extra, "{n} more conversation found on the server.", "{n} more conversations found on the server.") : t("Nothing more on the server.")}</span>}
      {notes.map((n) => (
        <span key={n.id} className="server-search-note">
          <TriangleAlert aria-hidden /> {n.text}
        </span>
      ))}
    </div>
  );
}
