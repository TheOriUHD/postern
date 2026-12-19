import type { ID, ThreadSummary } from "@postern/protocol";
import { memo } from "react";
import { Pressable, StyleSheet } from "react-native";
import Animated, { FadeInDown, FadeOutDown } from "react-native-reanimated";
import { useSafeAreaInsets } from "react-native-safe-area-context";

import { anyUnread, anyUnstarred, type ThreadActions } from "@/data/actions";
import { useClient } from "@/data/ClientProvider";
import { useSelectedIds, type SelectionStore } from "@/data/selection";
import { MOVE_TO_TRASH, STAR, TRASH, UNSTAR } from "@/lib/copy";
import { t, tc } from "@/lib/i18n";
import { usePalette } from "@/theme/ThemeProvider";
import { MIN_TOUCH, motion } from "@/theme/tokens";

import { Icon, type IconName } from "./Icon";
import { Text } from "./ui";

const BAR_ENTER = FadeInDown.duration(motion.enter).easing(motion.easeOut);
const BAR_EXIT = FadeOutDown.duration(motion.exit).easing(motion.easeOut);

/** Height of the bulk bar above the safe area (what the snackbar and the last row keep clear of). */
export const BULK_BAR = 58;

/** Run an action on the selection: `removes` says whether the rows leave the list (they animate away). */
export type RunBulk = (fn: (ids: ID[]) => void, removes: boolean) => void;

/**
 * Actions for the selected rows. Labels say what will happen to this selection
 * ("Unread" when everything selected is read, "Unstar" when all are starred).
 * `view` decides which actions make sense ("search": results from anywhere).
 */
export const BulkBar = memo(function BulkBar({ view, selection, actions, run }: { view: string; selection: SelectionStore; actions: ThreadActions; run: RunBulk }) {
  const p = usePalette();
  const client = useClient();
  const insets = useSafeAreaInsets();
  const selected = useSelectedIds(selection);
  const none = selected.length === 0;
  const threads = selected.map((id) => client.store.get("thread", id)).filter((t): t is ThreadSummary => !!t);
  const markRead = anyUnread(threads) || none;
  const star = anyUnstarred(threads) || none;
  const inTrash = view === "trash" || view === "spam";
  // Only an Archive that takes rows out of this list animates them away.
  const archiveRemoves = view === "inbox" || view === "screener";
  // Search results come from everywhere: Archive brings back what is archived already.
  const allArchived = threads.length > 0 && threads.every((t) => !t.inInbox);

  return (
    <Animated.View
      entering={BAR_ENTER}
      exiting={BAR_EXIT}
      style={[styles.bar, { paddingBottom: insets.bottom + 6, paddingLeft: insets.left + 4, paddingRight: insets.right + 4, backgroundColor: p.surfaceElevated, borderTopColor: p.separator }]}
      accessibilityRole="toolbar"
    >
      {inTrash ? (
        <>
          <BulkButton icon="inbox" label={t("Inbox")} a11y={t("Move to Inbox")} disabled={none} onPress={() => run((ids) => actions.moveToInbox(ids), true)} />
          <BulkButton
            icon="trash"
            label={t("Delete")}
            a11y={t("Delete forever")}
            danger
            disabled={none}
            onPress={() => {
              // Asks first; selection mode ends once the user confirmed.
              actions.deleteForever([...selection.list()], () => selection.clear());
            }}
          />
        </>
      ) : (
        <>
          {view === "archive" || (view === "search" && allArchived) ? (
            <BulkButton icon="inbox" label={t("Inbox")} a11y={t("Move to Inbox")} disabled={none} onPress={() => run((ids) => actions.moveToInbox(ids), view === "archive")} />
          ) : (
            <BulkButton icon="archive" label={tc("verb", "Archive")} disabled={none} onPress={() => run((ids) => actions.archive(ids), archiveRemoves)} />
          )}
          <BulkButton icon="trash" label={TRASH} a11y={MOVE_TO_TRASH} disabled={none} onPress={() => run((ids) => actions.trash(ids), view !== "search")} />
        </>
      )}
      <BulkButton
        icon={markRead ? "markRead" : "markUnread"}
        label={markRead ? t("Read") : t("Unread")}
        a11y={markRead ? t("Mark as read") : t("Mark as unread")}
        disabled={none}
        onPress={() => run((ids) => actions.markRead(ids, markRead), false)}
      />
      <BulkButton icon={star ? "starred" : "starFill"} label={star ? STAR : UNSTAR} disabled={none} onPress={() => run((ids) => actions.flag(ids, star), false)} />
      <BulkButton icon="snoozed" label={t("Snooze")} disabled={none} onPress={() => run((ids) => actions.openSnooze(ids), false)} />
      <BulkButton icon="move" label={t("Move")} disabled={none} onPress={() => run((ids) => actions.openMove(ids), false)} />
      <BulkButton icon="tag" label={t("Tags")} disabled={none} onPress={() => run((ids) => actions.openTags(ids), false)} />
    </Animated.View>
  );
});

/** Icon and label are one 44 pt target. */
function BulkButton({ icon, label, a11y, onPress, danger, disabled }: { icon: IconName; label: string; a11y?: string; onPress: () => void; danger?: boolean; disabled?: boolean }) {
  const p = usePalette();
  const color = danger ? p.danger : p.accent;
  return (
    <Pressable
      onPress={onPress}
      disabled={disabled}
      accessibilityRole="button"
      accessibilityLabel={a11y ?? label}
      accessibilityState={{ disabled: !!disabled }}
      style={({ pressed }) => [styles.item, (pressed || disabled) && { opacity: disabled ? 0.35 : 0.5 }]}
    >
      <Icon name={icon} size={22} color={color} />
      <Text variant="caption2" style={{ color }} numberOfLines={1} maxFontSizeMultiplier={1.3}>
        {label}
      </Text>
    </Pressable>
  );
}

const styles = StyleSheet.create({
  bar: {
    position: "absolute",
    left: 0,
    right: 0,
    bottom: 0,
    flexDirection: "row",
    justifyContent: "space-around",
    paddingTop: 6,
    borderTopWidth: StyleSheet.hairlineWidth,
  },
  item: { flex: 1, minWidth: MIN_TOUCH, minHeight: MIN_TOUCH + 2, alignItems: "center", justifyContent: "center", gap: 2 },
});
