import { displayName, parseAddress, splitAddressList } from "@postern/core";
import type { Address, Contact } from "@postern/protocol";
import { memo, useEffect, useImperativeHandle, useRef, useState, type ReactNode, type Ref } from "react";
import { Pressable, StyleSheet, TextInput, View, type AccessibilityActionEvent, type TextInputInstance } from "react-native";

import { useClient } from "@/data/ClientProvider";
import { haptic } from "@/lib/haptics";
import { usePalette } from "@/theme/ThemeProvider";
import { MIN_TOUCH, radius, space } from "@/theme/tokens";
import { type } from "@/theme/typography";

import { Text } from "./ui";

export interface RecipientFieldHandle {
  /**
   * Turns whatever is typed into recipients, now. Returns false when the text is
   * not an address: it stays in the field, the field says so and takes the focus.
   */
  commit(): boolean;
  focus(): void;
}

/** Every part of `raw` as an address, or null when one of them is not one. */
function parseAll(raw: string): Address[] | null {
  const parts = splitAddressList(raw);
  const out: Address[] = [];
  for (const part of parts) {
    const a = parseAddress(part);
    if (!a) return null;
    out.push(a);
  }
  return out.length ? out : null;
}

/** Whether typed text could be committed as it is (for enabling Send). */
export function isCompleteAddressList(raw: string): boolean {
  return raw.trim() !== "" && parseAll(raw) !== null;
}

/**
 * Recipients as tokens plus a text field. Typing asks for matching contacts
 * after a short pause. Text becomes a recipient on comma, semicolon, return, a
 * space after a complete address, when the field loses focus, and whenever the
 * composer calls `commit()` (before Send, Save and closing), so an address that
 * was typed is never left behind.
 */
export const RecipientField = memo(function RecipientField({
  ref,
  label,
  value,
  onAdd,
  onRemove,
  onPendingText,
  initialText = "",
  autoFocus,
  editable = true,
  onSubmitEmpty,
  trailing,
}: {
  ref?: Ref<RecipientFieldHandle>;
  label: string;
  value: Address[];
  onAdd: (addresses: Address[]) => void;
  onRemove: (email: string) => void;
  /** Text that is typed but not a recipient yet (kept with the draft on this device). */
  onPendingText?: (text: string) => void;
  initialText?: string;
  autoFocus?: boolean;
  editable?: boolean;
  /** Return on an empty field: move on to the next one. */
  onSubmitEmpty?: () => void;
  trailing?: ReactNode;
}) {
  const p = usePalette();
  const client = useClient();
  const [text, setTextState] = useState(initialText);
  // The handle and the blur handler must see the text as typed, not as last rendered.
  const typed = useRef(initialText);
  const [focused, setFocused] = useState(false);
  const [invalid, setInvalid] = useState(false);
  const [suggestions, setSuggestions] = useState<Contact[]>([]);
  const [selectedEmail, setSelectedEmail] = useState<string | null>(null);
  const input = useRef<TextInputInstance>(null);

  const setText = (t: string) => {
    typed.current = t;
    setTextState(t);
    onPendingText?.(t);
  };

  useEffect(() => {
    const q = text.trim();
    if (!focused || q.length < 1) return;
    const ctrl = new AbortController();
    const t = setTimeout(() => {
      client.api.contacts
        .list({ q, limit: 6 }, ctrl.signal)
        .then((r) => {
          if (!ctrl.signal.aborted) setSuggestions(r.contacts.filter((c) => !c.blocked));
        })
        .catch(() => undefined);
    }, 150);
    return () => {
      clearTimeout(t);
      ctrl.abort();
    };
  }, [client, text, focused]);

  const add = (addrs: Address[], rest = "") => {
    onAdd(addrs);
    setText(rest);
    setSuggestions([]);
    setInvalid(false);
  };

  /** Commits the typed text. True when nothing is left behind. */
  const commitTyped = (): boolean => {
    const raw = typed.current.trim();
    if (!raw) return true;
    const parsed = parseAll(raw.replace(/[,;\s]+$/, ""));
    if (!parsed) return false;
    add(parsed);
    return true;
  };

  useImperativeHandle(ref, () => ({
    commit: () => {
      if (commitTyped()) return true;
      setInvalid(true);
      input.current?.focus();
      return false;
    },
    focus: () => input.current?.focus(),
  }));

  const onChangeText = (t: string) => {
    setSelectedEmail(null);
    if (invalid) setInvalid(false);
    // A separator ends an address; a space ends one only after a complete address
    // (names contain spaces).
    const ended = /[,;\n]\s*$/.test(t) || /@[^\s@]+\.[^\s@]+\s$/.test(t);
    if (ended) {
      const parsed = parseAll(t.replace(/[,;\s]+$/, ""));
      if (parsed) {
        add(parsed);
        return;
      }
    } else if (/[,;\n]/.test(t)) {
      // Several addresses pasted at once: take the complete ones, keep typing the last.
      const cut = Math.max(t.lastIndexOf(","), t.lastIndexOf(";"), t.lastIndexOf("\n"));
      const head = parseAll(t.slice(0, cut));
      if (head) {
        add(head, t.slice(cut + 1).replace(/^\s+/, ""));
        return;
      }
    }
    setText(t);
  };

  const remove = (email: string) => {
    haptic.selection();
    onRemove(email);
    setSelectedEmail(null);
  };

  return (
    <View>
      <Pressable onPress={() => input.current?.focus()} style={[styles.row, { borderBottomColor: p.separator }]} accessible={false}>
        <Text variant="body" tone="secondary" style={styles.label}>
          {label}
        </Text>
        <View style={styles.tokens}>
          {value.map((a) => {
            const selected = selectedEmail === a.email;
            return (
              <Pressable
                key={a.email}
                onPress={() => {
                  if (!editable) return;
                  haptic.selection();
                  setSelectedEmail(selected ? null : a.email);
                  input.current?.focus();
                }}
                hitSlop={TOKEN_SLOP}
                accessibilityRole="button"
                accessibilityLabel={`${displayName(a)}, ${a.email}`}
                accessibilityHint={selected ? "Press delete to remove" : "Double tap to select"}
                accessibilityState={{ selected }}
                accessibilityActions={TOKEN_ACTIONS}
                onAccessibilityAction={(e: AccessibilityActionEvent) => {
                  if (e.nativeEvent.actionName === "delete" && editable) remove(a.email);
                }}
                style={[styles.token, { backgroundColor: selected ? p.accent : p.accentSoft }]}
              >
                <Text variant="subhead" style={{ color: selected ? p.accentText : p.accent }} numberOfLines={1}>
                  {a.name || a.email}
                </Text>
              </Pressable>
            );
          })}
          <TextInput
            ref={input}
            value={text}
            onChangeText={onChangeText}
            onKeyPress={(e) => {
              if (e.nativeEvent.key !== "Backspace" || typed.current.length > 0 || value.length === 0) return;
              if (selectedEmail !== null) remove(selectedEmail);
              else setSelectedEmail(value[value.length - 1]!.email);
            }}
            onSubmitEditing={() => {
              if (!typed.current.trim()) {
                onSubmitEmpty?.();
                return;
              }
              if (!commitTyped()) {
                haptic.error();
                setInvalid(true);
              }
            }}
            onFocus={() => setFocused(true)}
            onBlur={() => {
              setFocused(false);
              setSelectedEmail(null);
              if (!commitTyped()) setInvalid(true);
            }}
            autoFocus={autoFocus}
            editable={editable}
            autoCapitalize="none"
            autoCorrect={false}
            autoComplete="email"
            keyboardType="email-address"
            textContentType="emailAddress"
            returnKeyType="next"
            submitBehavior="submit"
            style={[type.body, styles.input, { color: invalid ? p.danger : p.text }]}
            selectionColor={p.accent}
            accessibilityLabel={`${label.replace(/:$/, "")} recipients`}
            accessibilityHint={invalid ? "This is not a complete email address" : undefined}
          />
        </View>
        {trailing}
      </Pressable>
      {invalid && text.trim() ? (
        <Text variant="footnote" tone="danger" style={styles.problem} accessibilityRole="alert" accessibilityLiveRegion="assertive">
          “{text.trim()}” isn’t a complete email address. Fix it or delete it.
        </Text>
      ) : null}
      {suggestions.length > 0 && focused && text.trim() ? (
        <View style={[styles.suggestions, { backgroundColor: p.surfaceElevated, borderColor: p.separator }]}>
          {suggestions.map((c) =>
            c.emails.slice(0, 2).map((email) => (
              <Pressable
                key={`${c.id}:${email}`}
                onPress={() => {
                  haptic.selection();
                  add([c.name ? { name: c.name, email } : { email }]);
                }}
                accessibilityRole="button"
                accessibilityLabel={`Add ${c.name ?? email}, ${email}`}
                style={({ pressed }) => [styles.suggestion, pressed && { backgroundColor: p.fill }]}
              >
                <Text variant="body" numberOfLines={1}>
                  {c.name || email}
                  {c.vip ? " ★" : ""}
                </Text>
                <Text variant="footnote" tone="secondary" numberOfLines={1}>
                  {email}
                </Text>
              </Pressable>
            )),
          )}
        </View>
      ) : null}
    </View>
  );
});

const TOKEN_SLOP = { top: 6, bottom: 6 } as const;
const TOKEN_ACTIONS = [{ name: "delete", label: "Remove" }] as const;

const styles = StyleSheet.create({
  row: { flexDirection: "row", alignItems: "flex-start", paddingHorizontal: space.lg, paddingVertical: 6, borderBottomWidth: StyleSheet.hairlineWidth, minHeight: 48 },
  label: { paddingTop: 7, minWidth: 34 },
  tokens: { flex: 1, flexDirection: "row", flexWrap: "wrap", gap: 6, alignItems: "center" },
  token: { borderRadius: radius.sm, paddingHorizontal: 10, minHeight: 32, justifyContent: "center", maxWidth: "100%" },
  input: { flexGrow: 1, minWidth: 120, paddingVertical: 6, minHeight: 36 },
  problem: { paddingHorizontal: space.lg, paddingTop: 6 },
  suggestions: { marginHorizontal: space.md, borderRadius: radius.lg, borderWidth: StyleSheet.hairlineWidth, overflow: "hidden", marginTop: 4 },
  suggestion: { paddingHorizontal: 14, paddingVertical: 9, minHeight: MIN_TOUCH, justifyContent: "center" },
});
