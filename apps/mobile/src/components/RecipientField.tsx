import { displayName, formatAddress, isValidEmail, parseAddressList, trimAddressText } from "@postern/core";
import type { Address, Contact } from "@postern/protocol";
import { memo, useEffect, useImperativeHandle, useRef, useState, type ReactNode, type Ref } from "react";
import { Pressable, StyleSheet, View, type AccessibilityActionEvent, type TextInputInstance } from "react-native";

import { useClient } from "@/data/ClientProvider";
import { haptic } from "@/lib/haptics";
import { t } from "@/lib/i18n";
import { usePalette } from "@/theme/ThemeProvider";
import { MIN_TOUCH, radius, space } from "@/theme/tokens";
import { type } from "@/theme/typography";

import { SteadyTextInput } from "./SteadyTextInput";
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
  const { valid, invalid } = parseAddressList(raw);
  return valid.length && !invalid.length ? valid : null;
}

/** Whether typed text could be committed as it is (for enabling Send). */
export function isCompleteAddressList(raw: string): boolean {
  return parseAll(raw) !== null;
}

/**
 * Recipients as tokens plus a text field. Typing asks for matching contacts
 * after a short pause. Pasted addresses become tokens at once; tapping a token,
 * or Backspace in an empty field, turns it back into text to be edited. Typed
 * text becomes a recipient on comma, semicolon, return, a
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
  // What the native field last reported, and the part of it that already became
  // tokens. Clearing the field takes a moment: keys pressed in that moment arrive
  // behind the old text, which must not be read a second time.
  const reported = useRef(initialText);
  const consumed = useRef("");
  const [focused, setFocused] = useState(false);
  const [invalid, setInvalid] = useState(false);
  const [suggestions, setSuggestions] = useState<Contact[]>([]);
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
    if (addrs.length) onAdd(addrs);
    consumed.current = rest ? "" : reported.current;
    setText(rest);
    setSuggestions([]);
    setInvalid(false);
  };

  /** Commits the typed text. True when nothing is left behind. */
  const commitTyped = (): boolean => {
    const raw = trimAddressText(typed.current);
    if (!raw) return true;
    const parsed = parseAll(raw);
    if (parsed) {
      add(parsed);
      return true;
    }
    // The good addresses in a list become tokens; only what is wrong stays to be fixed.
    const { valid, invalid: wrong } = parseAddressList(raw);
    if (valid.length && wrong.length) add(valid, wrong.join(", "));
    return false;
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

  const onChangeText = (raw: string) => {
    if (invalid) setInvalid(false);
    reported.current = raw;
    let t = raw;
    if (consumed.current && raw.length > consumed.current.length && raw.startsWith(consumed.current)) {
      t = raw.slice(consumed.current.length);
    } else {
      consumed.current = "";
    }
    // More than one new character at once is a paste or an AutoFill.
    const pasted = t.length - typed.current.length > 1;
    // Nothing starts with a space or a separator (a copied address often brings
    // some). They are skipped here, not cut out of the field: rewriting a field
    // while it is being typed into loses keys.
    const next = t.replace(/^[\s\u00a0\u200b-\u200f\u2060\ufeff,;]+/, "");
    // A separator ends an address; a space ends one only after a complete address
    // (names contain spaces).
    const ended = /[,;\n]\s*$/.test(next) || /@[^\s@]+\.[^\s@<>]+>?\s$/.test(next);
    if (pasted || ended) {
      const parsed = parseAll(next);
      if (parsed) {
        add(parsed);
        return;
      }
      // A pasted list with something wrong in it: take the good ones, leave the rest to fix.
      if (pasted && /[,;\n]/.test(next)) {
        const { valid, invalid: wrong } = parseAddressList(next);
        if (valid.length) {
          add(valid, wrong.join(", "));
          return;
        }
      }
    }
    setText(t);
  };

  const remove = (email: string) => {
    haptic.selection();
    onRemove(email);
  };

  /** Puts a recipient back into the field as text. Whatever was typed there becomes a token first. */
  const edit = (a: Address) => {
    if (!commitTyped()) {
      haptic.error();
      setInvalid(true);
      input.current?.focus();
      return;
    }
    haptic.selection();
    onRemove(a.email);
    setInvalid(false);
    consumed.current = "";
    setText(isValidEmail(a.email) ? formatAddress(a) : a.email);
    input.current?.focus();
  };

  return (
    <View>
      <Pressable onPress={() => input.current?.focus()} style={[styles.row, { borderBottomColor: p.separator }]} accessible={false}>
        <Text variant="body" tone="secondary" style={styles.label}>
          {label}
        </Text>
        <View style={styles.tokens}>
          {value.map((a) => (
            <Pressable
              key={a.email}
              onPress={() => {
                if (editable) edit(a);
              }}
              hitSlop={TOKEN_SLOP}
              accessibilityRole="button"
              accessibilityLabel={t("{name}, {email}", { name: displayName(a), email: a.email })}
              accessibilityHint={t("Double tap to edit")}
              accessibilityActions={TOKEN_ACTIONS}
              onAccessibilityAction={(e: AccessibilityActionEvent) => {
                if (e.nativeEvent.actionName === "delete" && editable) remove(a.email);
              }}
              style={({ pressed }) => [styles.token, { backgroundColor: p.accentSoft, opacity: pressed ? 0.6 : 1 }]}
            >
              <Text variant="subhead" style={{ color: isValidEmail(a.email) ? p.accent : p.danger }} numberOfLines={1}>
                {a.name || a.email}
              </Text>
            </Pressable>
          ))}
          <SteadyTextInput
            ref={input}
            value={text}
            onChangeText={onChangeText}
            onKeyPress={(e) => {
              if (e.nativeEvent.key !== "Backspace" || typed.current.length > 0 || value.length === 0) return;
              edit(value[value.length - 1]!);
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
            accessibilityLabel={t("{field} recipients", { field: label.replace(/:$/, "") })}
            accessibilityHint={invalid ? t("This is not a complete email address") : undefined}
          />
        </View>
        {trailing}
      </Pressable>
      {invalid && text.trim() ? (
        <Text variant="footnote" tone="danger" style={styles.problem} accessibilityRole="alert" accessibilityLiveRegion="assertive">
          {t("“{text}” isn’t a complete email address. Fix it or delete it.", { text: text.trim() })}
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
                accessibilityLabel={t("Add {name}, {email}", { name: c.name ?? email, email })}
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
const TOKEN_ACTIONS = [{ name: "delete", label: t("Remove") }] as const;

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
