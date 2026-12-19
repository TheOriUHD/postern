import type { ID, SwipeAction, ThreadListQuery, ThreadSummary } from "@postern/protocol";
import { memo, useCallback, useMemo } from "react";

import { swipeActionName, swipeSpec } from "@/data/actions";
import { useClient } from "@/data/ClientProvider";
import { useThread } from "@/data/hooks";
import { useIsSelected, useSelecting, type SelectionStore } from "@/data/selection";
import { haptic } from "@/lib/haptics";
import { t } from "@/lib/i18n";
import { usePalette } from "@/theme/ThemeProvider";

import { SwipeableRow, type SwipeSpec } from "./SwipeableRow";
import { ThreadRow, type RowAccessibilityAction, type ThreadRowContext } from "./ThreadRow";

/**
 * Everything the rows of one list share. Create it once per list (useMemo) and
 * keep it stable: a new object re-renders every mounted row.
 */
export interface ThreadListEnv {
  /** The list these rows belong to (decides what a swipe does to the row). */
  query: ThreadListQuery;
  ctx: ThreadRowContext;
  swipeLeft: SwipeAction;
  swipeRight: SwipeAction;
  /** Multi-select; leave out for lists without it. */
  selection?: SelectionStore;
  onOpen: (id: ID) => void;
  /** The conversation shown beside the list (two columns). */
  current?: ID | null;
  onSwipe: (spec: SwipeSpec, thread: ThreadSummary) => void;
}

/**
 * A list row addressed by thread id. It subscribes to its own thread and to its
 * own selection state, so it re-renders when — and only when — one of those
 * changes: a refresh that changes nothing, another row being selected, sync
 * progress or new mail elsewhere in the list leave it alone.
 */
export const ThreadListRow = memo(function ThreadListRow({ id, env }: { id: ID; env: ThreadListEnv }) {
  const thread = useThread(id);
  // Listed but not in the store (a moment during sign-out or a wipe): nothing to draw.
  if (!thread) return null;
  return <Row thread={thread} env={env} />;
});

function Row({ thread, env }: { thread: ThreadSummary; env: ThreadListEnv }) {
  const client = useClient();
  const p = usePalette();
  const { selection, query, swipeLeft, swipeRight, onOpen, onSwipe } = env;
  const id = thread.id;
  const selected = useIsSelected(selection, id);
  const selecting = useSelecting(selection);

  const leading = useMemo(() => swipeSpec(swipeRight, thread, p, query, client), [swipeRight, thread, p, query, client]);
  const trailing = useMemo(() => swipeSpec(swipeLeft, thread, p, query, client), [swipeLeft, thread, p, query, client]);

  const onPress = useCallback(
    (tid: ID) => {
      if (selection?.active) {
        haptic.selection();
        selection.toggle(tid);
        return;
      }
      onOpen(tid);
    },
    [selection, onOpen],
  );

  const onLongPress = useCallback(
    (tid: ID) => {
      if (!selection) return;
      if (selection.active) {
        haptic.selection();
        selection.toggle(tid);
        return;
      }
      haptic.longPress();
      selection.add(tid);
    },
    [selection],
  );

  // The conversation starts loading while the finger is still down.
  const onPressIn = useCallback(
    (tid: ID) => {
      if (!selection?.active) client.prefetchThread(tid);
    },
    [client, selection],
  );

  const onCommit = useCallback((spec: SwipeSpec) => onSwipe(spec, thread), [onSwipe, thread]);

  // VoiceOver: the swipes (and selecting) as named actions on the row.
  const a11yActions = useMemo(() => {
    const out: RowAccessibilityAction[] = [];
    if (trailing) out.push({ name: "trailing", label: swipeActionName(trailing) });
    if (leading) out.push({ name: "leading", label: swipeActionName(leading) });
    if (selection) out.push({ name: "select", label: selected ? t("Deselect") : t("Select") });
    return out;
  }, [leading, trailing, selection, selected]);

  const onA11yAction = useCallback(
    (name: string) => {
      if (name === "trailing" && trailing) onSwipe(trailing, thread);
      else if (name === "leading" && leading) onSwipe(leading, thread);
      else if (name === "select" && selection) {
        haptic.selection();
        selection.toggle(thread.id);
      }
    },
    [leading, trailing, selection, onSwipe, thread],
  );

  return (
    <SwipeableRow rowKey={id} enabled={!selecting} leading={leading} trailing={trailing} onCommit={onCommit}>
      <ThreadRow
        thread={thread}
        ctx={env.ctx}
        selected={selected}
        current={env.current === id}
        selecting={selecting}
        onPress={onPress}
        onLongPress={selection ? onLongPress : undefined}
        onPressIn={onPressIn}
        actions={a11yActions}
        onAction={onA11yAction}
      />
    </SwipeableRow>
  );
}
