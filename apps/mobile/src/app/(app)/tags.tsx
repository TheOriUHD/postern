import { userMessage, type EntityStore, type StoreKey } from "@postern/core";
import type { ID, Tag } from "@postern/protocol";
import { useLocalSearchParams, useRouter } from "expo-router";
import { useMemo, useState } from "react";
import { ScrollView, StyleSheet, View } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";

import { Icon } from "@/components/Icon";
import { useSnackbar } from "@/components/Snackbar";
import { SteadyTextInput } from "@/components/SteadyTextInput";
import { Dot, Row, Section, Spinner, Text, TextButton } from "@/components/ui";
import { useThreadActions } from "@/data/actions";
import { useClient } from "@/data/ClientProvider";
import { useList, useStoreSelect } from "@/data/hooks";
import { haptic } from "@/lib/haptics";
import { bySortOrder } from "@/lib/sort";
import { usePalette } from "@/theme/ThemeProvider";
import { MIN_TOUCH, space } from "@/theme/tokens";
import { type } from "@/theme/typography";

const THREAD_KEYS: readonly StoreKey[] = ["thread"];
/** Colours a new tag gets in turn. */
const NEW_TAG_COLORS = ["#3B6CF6", "#30A46C", "#E5484D", "#E58A00", "#8E4EC6", "#12A594", "#D6409F", "#646464"];

type TagState = "none" | "some" | "all";

/** Tag sheet: toggles tags on the selected conversations and creates new ones. */
export default function TagsSheet() {
  const { ids } = useLocalSearchParams<{ ids: string }>();
  const threadIds = useMemo(() => (ids ?? "").split(",").filter(Boolean), [ids]);
  const client = useClient();
  const router = useRouter();
  const p = usePalette();
  const insets = useSafeAreaInsets();
  const snack = useSnackbar();
  const actions = useThreadActions();
  const tags = useList("tag", bySortOrder);
  const [name, setName] = useState("");
  const [creating, setCreating] = useState(false);

  // Only the tag ids of these conversations: other threads changing re-render nothing here.
  const selectTagIds = useMemo(() => (store: EntityStore) => threadIds.map((id) => store.get("thread", id)?.tagIds ?? NONE), [threadIds]);
  const tagIds = useStoreSelect(selectTagIds, THREAD_KEYS, sameLists);

  const state = (tagId: ID): TagState => {
    const n = tagIds.filter((list) => list.includes(tagId)).length;
    return n === 0 ? "none" : n === tagIds.length ? "all" : "some";
  };

  const create = async () => {
    const tagName = name.trim();
    if (!tagName || creating) return;
    const existing = tags.find((t) => t.name.toLowerCase() === tagName.toLowerCase());
    if (existing) {
      setName("");
      if (state(existing.id) !== "all") actions.tag(threadIds, existing.id, true, existing.name);
      return;
    }
    setCreating(true);
    try {
      const tag: Tag = await client.api.tags.create({ name: tagName, color: NEW_TAG_COLORS[tags.length % NEW_TAG_COLORS.length]! });
      client.store.upsert("tag", tag);
      setName("");
      haptic.success();
      actions.tag(threadIds, tag.id, true, tag.name);
    } catch (err) {
      haptic.error();
      snack.show({ message: userMessage(err, `The tag “${tagName}” couldn't be created. Try again.`), tone: "error" });
    } finally {
      setCreating(false);
    }
  };

  return (
    <ScrollView style={{ backgroundColor: p.groupedBackground }} contentContainerStyle={[styles.content, { paddingBottom: insets.bottom + space.xxl }]} keyboardShouldPersistTaps="handled">
      <View style={styles.header}>
        <View style={styles.headerSpacer} />
        <Text variant="headline" accessibilityRole="header" style={styles.title}>
          Tags
        </Text>
        <TextButton title="Done" bold onPress={() => router.back()} />
      </View>
      {tags.length > 0 ? (
        <Section style={styles.section}>
          {tags.map((t, i) => {
            const s = state(t.id);
            return (
              <Row
                key={t.id}
                title={t.name}
                leading={<Dot color={t.color} size={14} style={styles.dot} />}
                last={i === tags.length - 1}
                accessibilityRole="checkbox"
                accessibilityState={{ checked: s === "all" ? true : s === "some" ? "mixed" : false }}
                accessibilityLabel={s === "some" ? `${t.name}, on some of them` : t.name}
                trailing={s === "all" ? <Icon name="check" size={18} color={p.accent} weight="semibold" /> : s === "some" ? <Text tone="secondary">–</Text> : null}
                onPress={() => actions.tag(threadIds, t.id, s !== "all", t.name)}
              />
            );
          })}
        </Section>
      ) : null}
      <Section style={styles.section} footer={tags.length === 0 ? "Tags work across all your mailboxes. They become labels in Gmail, categories in Outlook and keywords elsewhere." : undefined}>
        <View style={styles.newRow}>
          <Icon name="add" size={18} color={p.accent} />
          <SteadyTextInput
            value={name}
            onChangeText={setName}
            onSubmitEditing={() => void create()}
            placeholder={tags.length ? "New tag" : "Create your first tag"}
            placeholderTextColor={p.textTertiary}
            returnKeyType="done"
            autoCapitalize="sentences"
            maxLength={60}
            editable={!creating}
            selectionColor={p.accent}
            accessibilityLabel="Name of a new tag"
            style={[type.body, styles.input, { color: p.text }]}
          />
          {creating ? <Spinner /> : name.trim() ? <TextButton title="Add" bold onPress={() => void create()} /> : null}
        </View>
      </Section>
    </ScrollView>
  );
}

const NONE: readonly ID[] = [];

function sameLists(a: readonly (readonly ID[])[], b: readonly (readonly ID[])[]): boolean {
  if (a.length !== b.length) return false;
  for (let i = 0; i < a.length; i++) if (a[i] !== b[i]) return false;
  return true;
}

const styles = StyleSheet.create({
  content: { paddingTop: space.md },
  header: { flexDirection: "row", alignItems: "center", paddingHorizontal: space.sm },
  title: { flex: 1, textAlign: "center" },
  headerSpacer: { width: 64 },
  section: { marginTop: space.lg },
  dot: { marginRight: 14 },
  newRow: { flexDirection: "row", alignItems: "center", gap: space.md, paddingLeft: space.lg, paddingRight: space.sm, minHeight: MIN_TOUCH + 4 },
  input: { flex: 1, paddingVertical: 10 },
});
