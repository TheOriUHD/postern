import { formatAddress, isValidEmail, parseAddress, parseAddressList, trimAddressText } from "@postern/core";
import type { Address, Contact } from "@postern/protocol";
import { Building2, Star, X } from "lucide-react";
import { forwardRef, useEffect, useId, useImperativeHandle, useMemo, useRef, useState, type KeyboardEvent } from "react";
import { useMC } from "../../app/session";
import { Avatar, cx } from "../../components/ui";
import { t } from "../../lib/i18n";
import { contactAddress, ContactLookup, selectableContacts } from "./contactLookup";

export interface RecipientHandle {
  /** Turn text that is still being typed into a recipient (valid or marked as wrong). */
  commit: () => void;
  focus: () => void;
}

interface Props {
  label: string;
  /** Which field this is; also lets the composer put the focus back after it was re-drawn. */
  name: "to" | "cc" | "bcc";
  value: Address[];
  onChange: (v: Address[]) => void;
  autoFocus?: boolean;
  /** Addresses that must not be suggested. */
  exclude?: readonly string[];
  /** Shown under the field; the field is marked as wrong. */
  error?: string | null;
  /** Lower-case addresses outside the sender's organisation (marked amber), and that organisation. */
  external?: ReadonlySet<string>;
  organisation?: string | null;
}

const NO_EXTERNAL: ReadonlySet<string> = new Set();

// Stable defaults: a new array on every render must never look like "something changed".
const NO_EXCLUDE: readonly string[] = [];
const NO_CONTACTS: Contact[] = [];

export const RecipientField = forwardRef<RecipientHandle, Props>(function RecipientField({ label, name, value, onChange, autoFocus, exclude = NO_EXCLUDE, error, external = NO_EXTERNAL, organisation }, ref) {
  const mc = useMC();
  const [text, setText] = useState("");
  const [contacts, setContacts] = useState<Contact[]>(NO_CONTACTS);
  const [active, setActive] = useState(0);
  const [focused, setFocused] = useState(false);
  /** The user moved through the suggestions (arrow keys, pointer): Enter then means "this one". */
  const navigated = useRef(false);
  const inputRef = useRef<HTMLInputElement>(null);
  const lookupRef = useRef<ContactLookup<Contact> | null>(null);
  const listId = useId();
  const errorId = useId();

  // What is typed, and the list as it is right now: read by handlers that outlive a render.
  const textRef = useRef(text);
  textRef.current = text;
  const valueRef = useRef(value);
  valueRef.current = value;
  const onChangeRef = useRef(onChange);
  onChangeRef.current = onChange;

  useEffect(() => {
    if (autoFocus) inputRef.current?.focus();
    // Only when the field first appears.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // Suggestions: asked for once the text has stood still, never for the same text twice, and
  // never because the component drew again (see ContactLookup).
  useEffect(() => {
    const lookup = new ContactLookup<Contact>({
      search: (q, signal) => mc.api.contacts.list({ q, limit: 8 }, signal).then((r) => r.contacts),
      onResults: (_q, list) => {
        navigated.current = false;
        setActive(0);
        setContacts((prev) => (prev.length === 0 && list.length === 0 ? prev : list));
      },
    });
    lookupRef.current = lookup;
    return () => {
      lookup.dispose();
      lookupRef.current = null;
    };
  }, [mc]);

  useEffect(() => {
    lookupRef.current?.set(text);
  }, [text]);

  const results = useMemo(() => selectableContacts(contacts, value, exclude), [contacts, value, exclude]);
  const open = focused && results.length > 0 && text.trim().length > 0;

  const clearSuggestions = () => {
    lookupRef.current?.clear();
    setContacts((prev) => (prev.length ? NO_CONTACTS : prev));
  };

  const add = (list: Address[]) => {
    if (!list.length) return;
    const current = valueRef.current;
    const seen = new Set(current.map((a) => a.email.toLowerCase()));
    const fresh: Address[] = [];
    for (const a of list) {
      const k = a.email.toLowerCase();
      if (seen.has(k)) continue;
      seen.add(k);
      fresh.push(a);
    }
    if (fresh.length) {
      const next = [...current, ...fresh];
      valueRef.current = next;
      onChangeRef.current(next);
    }
  };

  /** Everything typed becomes recipients; what is not an address stays visible, marked, to be fixed. */
  const commitText = (): boolean => {
    const raw = textRef.current.trim();
    if (!raw) return false;
    const { valid, invalid } = parseAddressList(raw);
    add([...valid, ...invalid.map((s) => ({ email: s }))]);
    textRef.current = "";
    setText("");
    clearSuggestions();
    return true;
  };

  useImperativeHandle(ref, () => ({ commit: () => void commitText(), focus: () => inputRef.current?.focus() }));

  const pick = (c: Contact) => {
    add([contactAddress(c, valueRef.current)]);
    textRef.current = "";
    setText("");
    clearSuggestions();
  };

  const removeAt = (i: number) => {
    const next = valueRef.current.filter((_, j) => j !== i);
    valueRef.current = next;
    onChangeRef.current(next);
  };

  /** A click on a chip, or Backspace behind it, puts it back into the field as text. */
  const edit = (a: Address) => {
    commitText();
    removeAt(valueRef.current.findIndex((x) => x.email === a.email));
    const next = isValidEmail(a.email) ? formatAddress(a) : a.email;
    textRef.current = next;
    setText(next);
    inputRef.current?.focus();
  };

  const chipButtons = (from: HTMLElement) => [...(from.closest(".rcpt-chips")?.querySelectorAll<HTMLButtonElement>("button[data-chip]") ?? [])];

  const onKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.nativeEvent.isComposing) return;
    if (open && (e.key === "ArrowDown" || e.key === "ArrowUp")) {
      e.preventDefault();
      navigated.current = true;
      setActive((a) => (a + (e.key === "ArrowDown" ? 1 : -1) + results.length) % results.length);
      return;
    }
    if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) {
      // Send: take what is typed along, then let the composer handle the key.
      commitText();
      return;
    }
    if ((e.key === "Enter" || e.key === "Tab") && open && results[active]) {
      e.preventDefault();
      // A complete address that was typed out wins over a suggestion nobody pointed at.
      if (!navigated.current && parseAddress(text)) commitText();
      else pick(results[active]!);
      return;
    }
    if (e.key === "Enter" || e.key === "," || e.key === ";" || (e.key === "Tab" && !e.shiftKey && text.trim())) {
      // Inside an open quote a comma is part of the name: "Lovelace, Ada" <ada@example.com>.
      if ((e.key === "," || e.key === ";") && (text.split('"').length - 1) % 2 === 1) return;
      if (commitText()) e.preventDefault();
      return;
    }
    if (e.key === "Backspace" && !text && value.length) {
      e.preventDefault();
      edit(value[value.length - 1]!);
      return;
    }
    if (e.key === "ArrowLeft" && !text && value.length) {
      const buttons = chipButtons(e.currentTarget);
      buttons[buttons.length - 1]?.focus();
      return;
    }
    if (e.key === "Escape" && open) {
      // Close the suggestions only; the composer stays.
      e.stopPropagation();
      e.preventDefault();
      clearSuggestions();
    }
  };

  /** Recipients are one tab stop; inside, the arrow keys walk the chips and Backspace removes one. */
  const onChipKeyDown = (e: KeyboardEvent<HTMLButtonElement>, i: number) => {
    const buttons = chipButtons(e.currentTarget);
    if (e.key === "ArrowLeft") {
      e.preventDefault();
      buttons[i - 1]?.focus();
    } else if (e.key === "ArrowRight") {
      e.preventDefault();
      if (buttons[i + 1]) buttons[i + 1]!.focus();
      else inputRef.current?.focus();
    } else if (e.key === "Backspace" || e.key === "Delete") {
      e.preventDefault();
      removeAt(i);
      inputRef.current?.focus();
    }
  };

  return (
    <div className={cx("rcpt", focused && "is-focused", error && "is-invalid")} onClick={() => inputRef.current?.focus()}>
      <span className="rcpt-label">{label}</span>
      <div className="rcpt-chips">
        {value.map((a, i) => {
          const bad = !isValidEmail(a.email);
          const outside = !bad && external.has(a.email.trim().toLowerCase());
          const shown = a.name ? `${a.name} <${a.email}>` : a.email;
          return (
            <span
              key={`${a.email}-${i}`}
              className={cx("rcpt-chip", bad && "is-invalid", outside && "is-external")}
              title={bad ? t("Not an email address") : outside && organisation ? t("{address} is outside {domain}", { address: shown, domain: organisation }) : shown}
            >
              {outside && <Building2 className="rcpt-chip-ext" role="img" aria-label={organisation ? t("Outside {domain}", { domain: organisation }) : t("Outside your organisation")} />}
              <span
                className="rcpt-chip-text"
                onClick={(e) => {
                  e.stopPropagation();
                  edit(a);
                }}
              >
                {a.name || a.email}
              </span>
              <button
                type="button"
                data-chip
                tabIndex={-1}
                aria-label={t("Remove {email}", { email: a.email })}
                onKeyDown={(e) => onChipKeyDown(e, i)}
                onClick={(e) => {
                  e.stopPropagation();
                  removeAt(i);
                  inputRef.current?.focus();
                }}
              >
                <X aria-hidden />
              </button>
            </span>
          );
        })}
        <input
          ref={inputRef}
          className="rcpt-input"
          data-focus-key={name}
          value={text}
          onChange={(e) => {
            navigated.current = false;
            // Nothing starts with a space or a separator (a copied address often brings some).
            const next = e.target.value.replace(/^[\s\u200b-\u200f\u2060\ufeff,;]+/, "");
            textRef.current = next;
            setText(next);
            // Phone keyboards send no key for a comma, so the text says it too. A space ends an
            // address only once it is one (names contain spaces).
            const quoting = (next.split('"').length - 1) % 2 === 1;
            if (!quoting && (/[,;]\s*$/.test(next) || (/\s$/.test(next) && parseAddress(next)))) {
              const { valid, invalid } = parseAddressList(next);
              if (valid.length && !invalid.length) commitText();
            }
          }}
          onKeyDown={onKeyDown}
          onFocus={() => setFocused(true)}
          onBlur={() => {
            setFocused(false);
            // Leaving the field (not just the window): half-typed text must not be dropped silently
            // at send time, so it becomes a recipient now, marked if it is not an address.
            if (typeof document !== "undefined" && !document.hasFocus()) return;
            commitText();
          }}
          onPaste={(e) => {
            const pasted = e.clipboardData.getData("text");
            const field = e.currentTarget;
            const replacing = !textRef.current || (field.selectionStart === 0 && field.selectionEnd === field.value.length);
            const alone = parseAddressList(pasted);
            const complete = replacing && alone.valid.length > 0 && alone.invalid.length === 0;
            if (complete || /[,;\n]/.test(trimAddressText(pasted))) {
              e.preventDefault();
              const { valid, invalid } = replacing ? alone : parseAddressList(`${textRef.current} ${pasted}`);
              add([...valid, ...invalid.map((s) => ({ email: s }))]);
              textRef.current = "";
              setText("");
              clearSuggestions();
            }
          }}
          aria-label={label}
          role="combobox"
          aria-expanded={open}
          aria-controls={listId}
          aria-activedescendant={open ? `${listId}-${active}` : undefined}
          aria-autocomplete="list"
          aria-invalid={error ? true : undefined}
          aria-describedby={error ? errorId : undefined}
          autoComplete="off"
          autoCapitalize="off"
          autoCorrect="off"
          spellCheck={false}
        />
      </div>
      {error && (
        <div className="rcpt-error" id={errorId} role="alert">
          {error}
        </div>
      )}
      {open && (
        <ul className="rcpt-pop" id={listId} role="listbox" aria-label={t("Suggestions")}>
          {results.map((c, i) => {
            const address = contactAddress(c, value);
            return (
              <li
                key={c.id}
                id={`${listId}-${i}`}
                role="option"
                aria-selected={i === active}
                className={cx("rcpt-opt", i === active && "is-active")}
                onMouseDown={(e) => {
                  e.preventDefault();
                  pick(c);
                }}
                onMouseMove={() => {
                  if (i !== active) {
                    navigated.current = true;
                    setActive(i);
                  }
                }}
              >
                <Avatar address={address} size={24} />
                <span className="rcpt-opt-text">
                  <span className="rcpt-opt-name">
                    {c.name ?? address.email} {c.vip && <Star className="msg-vip" aria-label={t("VIP")} />}
                  </span>
                  <span className="rcpt-opt-email">{address.email}</span>
                </span>
              </li>
            );
          })}
        </ul>
      )}
    </div>
  );
});
