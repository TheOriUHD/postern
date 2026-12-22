import { currentToken, replaceCurrentToken, SEARCH_OPERATORS } from "@postern/core";
import type { SearchSuggestion } from "@postern/protocol";
import { AtSign, Clock, Folder, Hash, Search, Tag, X } from "lucide-react";
import { useEffect, useId, useRef, useState, type KeyboardEvent } from "react";
import { useCollection } from "../../app/hooks";
import { useMC } from "../../app/session";
import { ui, useMailRoute, writeLS } from "../../app/ui";
import { cx, Keys } from "../../components/ui";
import { t } from "../../lib/i18n";
import { enterAction, scopedQuery, searchBoxValue } from "./searchModel";
import { viewTitle } from "./ThreadList";

const RECENT_KEY = "mc-recent-searches";

function recent(): string[] {
  try {
    const v = JSON.parse(localStorage.getItem(RECENT_KEY) ?? "[]") as unknown;
    return Array.isArray(v) ? v.filter((x): x is string => typeof x === "string") : [];
  } catch {
    return [];
  }
}

/** Recent searches kept on this device. */
export const RECENT_MAX = 8;

function remember(q: string) {
  const list = [q, ...recent().filter((x) => x !== q)].slice(0, RECENT_MAX);
  writeLS(RECENT_KEY, JSON.stringify(list));
}

function forgetRecent() {
  writeLS(RECENT_KEY, "[]");
}

const KIND_ICON = { contact: <AtSign />, folder: <Folder />, tag: <Tag />, operator: <Hash />, recent: <Clock /> };

type Item = SearchSuggestion | { kind: "recent"; label: string; insert: string };

/**
 * The search box. Enter searches for what is typed; a suggestion is only taken with Tab, a
 * click, or after moving onto it with the arrow keys. Outside the search results the box is empty.
 */
export function SearchBar() {
  const mc = useMC();
  const route = useMailRoute();
  const spaces = useCollection("space");
  const inputRef = useRef<HTMLInputElement>(null);
  const shown = searchBoxValue(route.view, route.q);
  const [value, setValue] = useState(shown);
  const [open, setOpen] = useState(false);
  const [items, setItems] = useState<Item[]>([]);
  // -1: nothing highlighted. Enter then searches for the text as typed.
  const [active, setActive] = useState(-1);
  const listId = useId();
  const tick = ui.useStore((s) => s.searchFocusTick);
  const space = route.spaceId ? spaces.get(route.spaceId) : undefined;
  const folders = useCollection("folder");
  const tags = useCollection("tag");
  // Searching from a list searches that list (Gmail-style): Sent → in:sent, a folder → its name in
  // its own mailbox. The inbox and All mail search everything.
  const quote = (v: string) => (/[\s"]/.test(v) ? `"${v.replace(/"/g, '\\"')}"` : v);
  const folder = route.view.startsWith("folder:") ? folders.get(route.view.slice(7)) : undefined;
  const tag = route.view.startsWith("tag:") ? tags.get(route.view.slice(4)) : undefined;
  const scopeOverride = folder ? `in:${quote(folder.path || folder.name)}` : tag ? `tag:${quote(tag.name)}` : undefined;
  const scopeMailbox = folder?.mailboxId ?? route.mailbox;
  const placeLabel = route.view !== "search" && scopedQuery("x", route.view, scopeOverride) !== "x" ? viewTitle(route.view, folders, tags) : null;

  useEffect(() => {
    if (tick) {
      inputRef.current?.focus();
      inputRef.current?.select();
    }
  }, [tick]);

  // Leaving the search results empties the box; a new search shows its query.
  useEffect(() => {
    setValue(shown);
  }, [shown]);

  useEffect(() => {
    if (!open) return;
    const token = currentToken(value).text;
    if (!value.trim()) {
      setItems(recent().map((r) => ({ kind: "recent" as const, label: r, insert: r })));
      setActive(-1);
      return;
    }
    // "ha" offers has:…; "has:" offers every has: filter (attachment kinds included).
    const local: Item[] = token ? SEARCH_OPERATORS.filter((o) => o.op.startsWith(token.toLowerCase()) && o.op !== token).slice(0, token.includes(":") ? 8 : 4).map((o) => ({ kind: "operator" as const, label: `${o.op}  ${t(o.description)}`, insert: o.op })) : [];
    setItems(local);
    setActive(-1);
    if (token.length < 1) return;
    const ctrl = new AbortController();
    const timer = setTimeout(() => {
      mc.api.search
        .suggest(value, ctrl.signal)
        .then((r) => {
          const seen = new Set(local.map((l) => l.insert));
          setItems([...local, ...r.suggestions.filter((s) => !seen.has(s.insert))].slice(0, 8));
        })
        .catch(() => undefined);
    }, 140);
    return () => {
      clearTimeout(timer);
      ctrl.abort();
    };
  }, [value, open, mc]);

  const submit = (q: string) => {
    const query = q.trim();
    if (!query) return;
    remember(query);
    setOpen(false);
    setValue(query);
    route.goView("search", { q: scopedQuery(query, route.view, scopeOverride), mailbox: route.view === "search" ? route.mailbox : scopeMailbox });
    // Results are next: the list takes the keyboard so J / K / Enter work straight away.
    inputRef.current?.blur();
    requestAnimationFrame(() => document.querySelector<HTMLElement>(".mail-layer:not(.is-parked) .list-scroll, .list-scroll")?.focus({ preventScroll: true }));
  };

  const apply = (item: Item, thenSubmit = false) => {
    if (item.kind === "recent") {
      setValue(item.insert);
      submit(item.insert);
      return;
    }
    const next = replaceCurrentToken(value, item.insert);
    setValue(next);
    setActive(-1);
    if (thenSubmit) submit(next);
    else inputRef.current?.focus();
  };

  const onKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "ArrowDown" && open && items.length) {
      e.preventDefault();
      setActive((a) => (a + 1) % items.length);
    } else if (e.key === "ArrowUp" && open && items.length) {
      e.preventDefault();
      setActive((a) => (a <= 0 ? items.length - 1 : a - 1));
    } else if (e.key === "Tab" && !e.shiftKey && open && value.trim() && items.length) {
      // Tab completes: the highlighted suggestion, else the first one.
      const it = items[active >= 0 ? active : 0];
      if (it && it.kind !== "recent") {
        e.preventDefault();
        apply(it);
      }
    } else if (e.key === "Enter") {
      e.preventDefault();
      // Enter on an emptied box ends the search.
      if (searching && !value.trim() && !(open && active >= 0)) return clear();
      const act = enterAction({ value, items, highlighted: active, open });
      if (act.kind === "apply") apply(items[act.index]!, act.thenSubmit);
      else if (act.kind === "submit") submit(act.query);
    } else if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      // First close the suggestions, then clear the text, then leave the box.
      if (open && items.length) setOpen(false);
      else if (value) setValue("");
      else inputRef.current?.blur();
    }
  };

  const searching = route.view === "search";
  const clear = () => {
    setValue("");
    setOpen(false);
    // Ending a search brings the list back, with no suggestions over it.
    if (searching) {
      route.goView("inbox");
      inputRef.current?.blur();
    } else inputRef.current?.focus();
  };

  return (
    <div className={cx("search", open && items.length > 0 && "is-open")} role="search">
      <Search className="search-icon" aria-hidden />
      <input
        ref={inputRef}
        className="search-input"
        value={value}
        placeholder={placeLabel ? t("Search {place}", { place: placeLabel }) : space ? t("Search {space}", { space: space.name }) : t("Search all mail")}
        aria-label={space ? t("Search mail in {space}", { space: space.name }) : t("Search mail")}
        role="combobox"
        aria-expanded={open && items.length > 0}
        aria-controls={listId}
        aria-activedescendant={open && active >= 0 && items[active] ? `${listId}-${active}` : undefined}
        aria-autocomplete="list"
        onChange={(e) => {
          setValue(e.target.value);
          setOpen(true);
        }}
        onFocus={() => setOpen(true)}
        onBlur={() => setTimeout(() => setOpen(false), 120)}
        onKeyDown={onKeyDown}
        spellCheck={false}
        autoComplete="off"
        enterKeyHint="search"
      />
      {/* While results show, the X stays even when the box was emptied by hand. */}
      {value || searching ? (
        <button type="button" className="search-clear" aria-label={t("Clear search")} onClick={clear}>
          <X />
        </button>
      ) : (
        <Keys keys="/" className="search-kbd" />
      )}
      {open && items.length > 0 && (
        <ul className="search-pop" id={listId} role="listbox" aria-label={value.trim() ? t("Suggestions") : t("Recent searches")}>
          {!value.trim() && (
            <li className="search-pop-label" role="presentation">
              <span>{t("Recent searches")}</span>
              <button
                type="button"
                className="link-btn search-pop-clear"
                tabIndex={-1}
                onMouseDown={(e) => {
                  // Keep the focus in the box.
                  e.preventDefault();
                  forgetRecent();
                  setItems([]);
                }}
              >
                {t("Clear")}
              </button>
            </li>
          )}
          {items.map((it, i) => (
            <li
              key={`${it.kind}-${it.insert}-${i}`}
              id={`${listId}-${i}`}
              role="option"
              aria-selected={i === active}
              className={cx("search-opt", i === active && "is-active")}
              onMouseDown={(e) => {
                e.preventDefault();
                apply(it, it.kind === "recent");
              }}
              onMouseEnter={() => setActive(i)}
            >
              <span className="search-opt-icon">{KIND_ICON[it.kind]}</span>
              <span className="search-opt-label">{it.label}</span>
              {it.kind !== "recent" && (i === active || (active < 0 && i === 0)) && <kbd className="kbd">Tab</kbd>}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
