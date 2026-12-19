import { COMPOSE_FONTS, COMPOSE_SIZES, composeFontForFamily } from "@postern/core";
import type { Editor } from "@tiptap/react";
import { NodeSelection } from "@tiptap/pm/state";
import {
  AlignCenter,
  AlignJustify,
  AlignLeft,
  AlignRight,
  Baseline,
  Bold,
  ChevronDown,
  Code,
  Eraser,
  Highlighter,
  ImageIcon,
  IndentDecrease,
  IndentIncrease,
  Italic,
  Link2,
  List,
  ListOrdered,
  Minus,
  MoreHorizontal,
  Quote,
  Smile,
  SquareCode,
  Strikethrough,
  Subscript,
  Superscript,
  Table2,
  Type,
  Underline,
  X,
} from "lucide-react";
import { DropdownMenu } from "radix-ui";
import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { cx, IconButton, Keys, Menu, MenuContent, MenuItem, MenuSep, MenuSub, MenuSubContent, MenuSubTrigger, MenuTrigger, Popover } from "../../components/ui";
import { N_, t } from "../../lib/i18n";
import { canonicalAlign, canonicalColor, canonicalFontSize } from "./composeHtml";
import { clearFormatting, indent } from "./composeExtensions";
import { fontLabel, sizeLabel } from "./composeFontNames";
import { normalizeLink } from "./links";

const LINK_EVENT = "postern:link";

/** Mod-K in the editor: ask the format bar for the link field (the composer opens the bar first if it is hidden). */
export function requestLink(dom: Element): void {
  dom.dispatchEvent(new CustomEvent(LINK_EVENT, { bubbles: true }));
}

export const FORMAT_LINK_EVENT = LINK_EVENT;

const TEXT_COLORS: Array<[string, string]> = [
  ["#7f7f7f", N_("Grey")],
  ["#c00000", N_("Dark red")],
  ["#ff0000", N_("Red")],
  ["#ed7d31", N_("Orange")],
  ["#bf8f00", N_("Dark yellow")],
  ["#00b050", N_("Green")],
  ["#0070c0", N_("Blue")],
  ["#002060", N_("Dark blue")],
  ["#7030a0", N_("Purple")],
];
const HIGHLIGHTS: Array<[string, string]> = [
  ["#ffff00", N_("Yellow")],
  ["#c6efce", N_("Light green")],
  ["#bdd7ee", N_("Light blue")],
  ["#fce4d6", N_("Light orange")],
  ["#e4dfec", N_("Lavender")],
  ["#d9d9d9", N_("Light grey")],
];

const EMOJI = [
  "😀", "😃", "😄", "😁", "😆", "😅", "😂", "🙂", "😉", "😊", "😍", "😘", "😎", "🤔", "🤗", "🙃",
  "😐", "😴", "😢", "😭", "😮", "😬", "🙄", "😅", "👍", "👎", "👌", "👏", "🙌", "🙏", "💪", "👋",
  "✌️", "🤞", "👀", "🎉", "🎂", "🎁", "🥳", "❤️", "💙", "💚", "💛", "🧡", "💜", "🔥", "⭐", "✨",
  "✅", "❌", "⚠️", "❓", "💡", "📌", "📎", "📅", "⏰", "☕", "🍕", "🍺", "🌞", "🌧️", "🚀", "💯",
];

const IMAGE_SIZES: Array<[number | null, string]> = [
  [320, N_("Small")],
  [640, N_("Medium")],
  [1024, N_("Large")],
  [null, N_("Actual size")],
];

type BlockKind = "paragraph" | "h1" | "h2" | "h3" | "codeBlock";
const BLOCK_NAMES: Record<BlockKind, string> = { paragraph: N_("Body"), h1: N_("Heading 1"), h2: N_("Heading 2"), h3: N_("Heading 3"), codeBlock: N_("Code block") };

function blockKind(editor: Editor): BlockKind {
  if (editor.isActive("codeBlock")) return "codeBlock";
  for (const l of [1, 2, 3] as const) if (editor.isActive("heading", { level: l })) return `h${l}`;
  return "paragraph";
}

function setBlock(editor: Editor, kind: BlockKind): void {
  const c = editor.chain().focus();
  if (kind === "paragraph") c.setParagraph().run();
  else if (kind === "codeBlock") c.toggleCodeBlock().run();
  else c.setHeading({ level: Number(kind.slice(1)) as 1 | 2 | 3 }).run();
}

/** Groups in the order they leave the bar for "More" when it gets narrow (last first). */
const GROUP_WIDTH = { style: 228, marks: 118, color: 64, align: 92, lists: 92, insert: 84 } as const;
type Group = keyof typeof GROUP_WIDTH;
const GROUPS: Group[] = ["marks", "style", "lists", "color", "align", "insert"];

interface Props {
  editor: Editor | null;
  /** Plain text on (composer only): the bar offers the way back to rich text. */
  plainText?: boolean;
  onPlainText?: (on: boolean) => void;
  /** Goes up when the composer opened the bar for Mod-K: start in the link field. */
  linkTick?: number;
}

export function FormatBar({ editor, plainText, onPlainText, linkTick }: Props) {
  const [, force] = useState(0);
  /** null: the buttons. A string: the link field, with what is typed in it. */
  const [link, setLink] = useState<string | null>(null);
  const [linkError, setLinkError] = useState(false);
  const linkInput = useRef<HTMLInputElement>(null);
  const [bar, barRef] = useState<HTMLDivElement | null>(null);
  const [width, setWidth] = useState(10_000);
  const editing = link !== null;

  useEffect(() => {
    if (!editor) return;
    const update = () => force((n) => n + 1);
    editor.on("selectionUpdate", update);
    editor.on("transaction", update);
    return () => {
      editor.off("selectionUpdate", update);
      editor.off("transaction", update);
    };
  }, [editor]);

  const openLink = () => {
    if (!editor) return;
    setLink((editor.getAttributes("link").href as string | undefined) ?? "");
  };
  const openLinkRef = useRef(openLink);
  openLinkRef.current = openLink;

  // Mod-K in the editor.
  useEffect(() => {
    const dom = editor && !editor.isDestroyed ? editor.view.dom : null;
    if (!dom) return;
    const on = () => openLinkRef.current();
    dom.addEventListener(LINK_EVENT, on);
    return () => dom.removeEventListener(LINK_EVENT, on);
  }, [editor]);

  useEffect(() => {
    if (linkTick) openLinkRef.current();
  }, [linkTick]);

  useLayoutEffect(() => {
    const el = bar?.parentElement;
    if (!el) return;
    const measure = () => {
      const cs = getComputedStyle(el);
      setWidth(el.clientWidth - parseFloat(cs.paddingLeft) - parseFloat(cs.paddingRight));
    };
    measure();
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    return () => ro.disconnect();
  }, [bar]);

  const closeLink = (refocus = true) => {
    setLink(null);
    setLinkError(false);
    if (refocus) editor?.commands.focus();
  };

  // Esc in the link field closes the field and nothing else — not the composer, and not a
  // dialog the editor sits in (which listens on the document, before any handler on the field).
  useEffect(() => {
    if (!editing) return;
    linkInput.current?.focus();
    linkInput.current?.select();
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape" || e.target !== linkInput.current) return;
      e.stopPropagation();
      e.preventDefault();
      setLink(null);
      setLinkError(false);
      editor?.commands.focus();
    };
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  }, [editing, editor]);

  if (plainText) {
    return (
      <div ref={barRef} className="format-bar" role="toolbar" aria-label={t("Formatting")}>
        <span className="format-plain-note">{t("Plain text")}</span>
        {onPlainText && (
          <button type="button" className="btn btn-ghost btn-sm" onClick={() => onPlainText(false)}>
            <Type aria-hidden />
            {t("Make rich text")}
          </button>
        )}
      </div>
    );
  }

  if (!editor) return null;

  const keep = (e: React.MouseEvent) => e.preventDefault();
  const btn = (label: string, keys: string | undefined, active: boolean, run: () => void, icon: ReactNode) => (
    <IconButton key={label} size="sm" label={label} keys={keys} active={active} aria-pressed={active} onMouseDown={keep} onClick={run} tipSide="top">
      {icon}
    </IconButton>
  );

  const hasLink = editor.isActive("link");

  const applyLink = () => {
    const typed = (link ?? "").trim();
    if (!typed) {
      editor.chain().focus().extendMarkRange("link").unsetLink().run();
      closeLink(false);
      return;
    }
    const href = normalizeLink(typed);
    if (!href) {
      setLinkError(true);
      return;
    }
    if (editor.state.selection.empty && !hasLink) {
      // Nothing selected: the link itself becomes the text.
      editor.chain().focus().insertContent({ type: "text", text: typed, marks: [{ type: "link", attrs: { href } }] }).run();
    } else editor.chain().focus().extendMarkRange("link").setLink({ href }).run();
    closeLink(false);
  };

  if (editing) {
    return (
      <div ref={barRef} className="format-bar format-link" role="group" aria-label={t("Link")}>
        <input
          ref={linkInput}
          className="input input-sm format-link-input"
          value={link}
          onChange={(e) => {
            setLink(e.target.value);
            setLinkError(false);
          }}
          onKeyDown={(e) => {
            if (e.key === "Enter") {
              e.preventDefault();
              e.stopPropagation();
              applyLink();
            }
          }}
          placeholder={t("Paste or type a link")}
          aria-label={t("Link address")}
          aria-invalid={linkError ? true : undefined}
          autoComplete="off"
          autoCapitalize="off"
          spellCheck={false}
        />
        <button type="button" className="btn btn-sm btn-primary" onClick={applyLink}>
          {t("Apply")}
        </button>
        {hasLink && (
          <button
            type="button"
            className="btn btn-sm"
            onClick={() => {
              editor.chain().focus().extendMarkRange("link").unsetLink().run();
              closeLink(false);
            }}
          >
            {t("Remove link")}
          </button>
        )}
        <IconButton size="sm" label={t("Cancel")} onClick={() => closeLink()} tipSide="top">
          <X />
        </IconButton>
        {linkError && (
          <span className="format-link-error" role="alert">
            {t("That is not a link.")}
          </span>
        )}
      </div>
    );
  }

  // ── what is under the caret
  const style = editor.getAttributes("textStyle") as { fontFamily?: string; fontSize?: string; color?: string; backgroundColor?: string };
  const fontKey = style.fontFamily ? (composeFontForFamily(style.fontFamily)?.key ?? "other") : "";
  const sizePx = canonicalFontSize(style.fontSize) ?? 0;
  const color = canonicalColor(style.color);
  const highlight = canonicalColor(style.backgroundColor);
  const kind = blockKind(editor);
  const align = canonicalAlign((editor.getAttributes("paragraph").textAlign as string) ?? (editor.getAttributes("heading").textAlign as string)) ?? "left";
  const inTable = editor.isActive("table");
  const sel = editor.state.selection;
  const image = sel instanceof NodeSelection && sel.node.type.name === "image" ? sel.node : null;

  // ── which groups fit (the rest go into More)
  let room = width - 30 - (inTable ? 28 : 0) - (image ? 250 : 0);
  const shown = new Set<Group>();
  for (const g of GROUPS) {
    if (room < GROUP_WIDTH[g]) break;
    shown.add(g);
    room -= GROUP_WIDTH[g];
  }

  const setFont = (key: string) => {
    const f = COMPOSE_FONTS.find((x) => x.key === key);
    if (f) editor.chain().focus().setFontFamily(f.stack).run();
    else editor.chain().focus().unsetFontFamily().run();
  };
  const setSize = (px: number) => {
    if (px) editor.chain().focus().setFontSize(`${px}px`).run();
    else editor.chain().focus().unsetFontSize().run();
  };
  const setColor = (c: string | null) => (c ? editor.chain().focus().setColor(c).run() : editor.chain().focus().unsetColor().run());
  const setHighlight = (c: string | null) => (c ? editor.chain().focus().setBackgroundColor(c).run() : editor.chain().focus().unsetBackgroundColor().run());
  const setAlign = (a: string) => (a === "left" ? editor.chain().focus().unsetTextAlign().run() : editor.chain().focus().setTextAlign(a).run());

  const alignIcon = align === "center" ? <AlignCenter /> : align === "right" ? <AlignRight /> : align === "justify" ? <AlignJustify /> : <AlignLeft />;
  const ALIGNS: Array<[string, string, ReactNode]> = [
    ["left", t("Align left"), <AlignLeft key="l" />],
    ["center", t("Centre"), <AlignCenter key="c" />],
    ["right", t("Align right"), <AlignRight key="r" />],
    ["justify", t("Justify"), <AlignJustify key="j" />],
  ];

  // Menu entries, shared by the bar's menus and More.
  const styleItems = (
    <>
      {(Object.keys(BLOCK_NAMES) as BlockKind[]).map((k) => (
        <MenuItem key={k} onSelect={() => setBlock(editor, k)} right={kind === k ? "✓" : undefined}>
          <span className={cx("format-style-sample", `is-${k}`)}>{t(BLOCK_NAMES[k])}</span>
        </MenuItem>
      ))}
    </>
  );
  const fontItems = (
    <>
      <MenuItem onSelect={() => setFont("")} right={fontKey === "" ? "✓" : undefined}>
        {t("Default font")}
      </MenuItem>
      <MenuSep />
      {COMPOSE_FONTS.map((f) => (
        <MenuItem key={f.key} onSelect={() => setFont(f.key)} right={fontKey === f.key ? "✓" : undefined}>
          <span style={{ fontFamily: f.stack }}>{fontLabel(f.key, f.name)}</span>
        </MenuItem>
      ))}
      {fontKey === "other" && (
        <MenuItem disabled right="✓">
          {style.fontFamily}
        </MenuItem>
      )}
    </>
  );
  const sizeItems = (
    <>
      {COMPOSE_SIZES.map((s) => (
        <MenuItem key={s.px} onSelect={() => setSize(s.px)} right={sizePx === s.px ? "✓" : undefined}>
          <span style={s.px ? { fontSize: s.px } : undefined}>{sizeLabel(s.px)}</span>
        </MenuItem>
      ))}
      {sizePx > 0 && !COMPOSE_SIZES.some((s) => s.px === sizePx) && (
        <MenuItem disabled right="✓">
          {t("Other ({px} px)", { px: sizePx })}
        </MenuItem>
      )}
    </>
  );
  const alignItems = ALIGNS.map(([a, label, icon]) => (
    <MenuItem key={a} icon={icon} onSelect={() => setAlign(a)} right={align === a ? "✓" : undefined}>
      {label}
    </MenuItem>
  ));
  const tableItems = (
    <>
      <MenuItem onSelect={() => editor.chain().focus().addRowBefore().run()}>{t("Add row above")}</MenuItem>
      <MenuItem onSelect={() => editor.chain().focus().addRowAfter().run()}>{t("Add row below")}</MenuItem>
      <MenuItem onSelect={() => editor.chain().focus().addColumnBefore().run()}>{t("Add column left")}</MenuItem>
      <MenuItem onSelect={() => editor.chain().focus().addColumnAfter().run()}>{t("Add column right")}</MenuItem>
      <MenuSep />
      <MenuItem onSelect={() => editor.chain().focus().toggleHeaderRow().run()}>{t("Header row")}</MenuItem>
      <MenuSep />
      <MenuItem onSelect={() => editor.chain().focus().deleteRow().run()}>{t("Delete row")}</MenuItem>
      <MenuItem onSelect={() => editor.chain().focus().deleteColumn().run()}>{t("Delete column")}</MenuItem>
      <MenuItem danger onSelect={() => editor.chain().focus().deleteTable().run()}>
        {t("Delete table")}
      </MenuItem>
    </>
  );

  const trigger = (label: string, content: ReactNode, wide?: boolean) => (
    <MenuTrigger asChild>
      <button type="button" className={cx("format-select", wide && "is-wide")} aria-label={label} onMouseDown={keep} title={label}>
        <span className="format-select-text">{content}</span>
        <ChevronDown aria-hidden />
      </button>
    </MenuTrigger>
  );

  const fontName = fontKey === "" ? t("Default font") : fontKey === "other" ? (style.fontFamily ?? "").split(",")[0]!.replace(/['"]/g, "") : fontLabel(fontKey, COMPOSE_FONTS.find((f) => f.key === fontKey)!.name);

  return (
    <div ref={barRef} className="format-bar" role="toolbar" aria-label={t("Formatting")}>
      {image && (
        <>
          <span className="format-group" role="group" aria-label={t("Picture size")}>
            <ImageIcon aria-hidden className="format-group-icon" />
            {IMAGE_SIZES.map(([w, name]) => {
              const current = Number(image.attrs.width) || null;
              return (
                <button
                  key={name}
                  type="button"
                  className="format-chip"
                  aria-pressed={current === w}
                  data-active={current === w ? "true" : undefined}
                  onMouseDown={keep}
                  onClick={() => editor.chain().focus().updateAttributes("image", { width: w, height: null }).run()}
                >
                  {t(name)}
                </button>
              );
            })}
          </span>
          <span className="format-sep" />
        </>
      )}
      {shown.has("style") && (
        <>
          <Menu>
            {trigger(t("Text style"), t(BLOCK_NAMES[kind]))}
            <MenuContent side="top">{styleItems}</MenuContent>
          </Menu>
          <Menu>
            {trigger(t("Font"), fontName, true)}
            <MenuContent side="top">{fontItems}</MenuContent>
          </Menu>
          <Menu>
            {trigger(t("Size"), sizeLabel(sizePx))}
            <MenuContent side="top">{sizeItems}</MenuContent>
          </Menu>
          <span className="format-sep" />
        </>
      )}
      {shown.has("marks") && (
        <>
          {btn(t("Bold"), "mod+b", editor.isActive("bold"), () => editor.chain().focus().toggleBold().run(), <Bold />)}
          {btn(t("Italic"), "mod+i", editor.isActive("italic"), () => editor.chain().focus().toggleItalic().run(), <Italic />)}
          {btn(t("Underline"), "mod+u", editor.isActive("underline"), () => editor.chain().focus().toggleUnderline().run(), <Underline />)}
          {btn(t("Strikethrough"), "mod+shift+s", editor.isActive("strike"), () => editor.chain().focus().toggleStrike().run(), <Strikethrough />)}
          <span className="format-sep" />
        </>
      )}
      {shown.has("color") && (
        <>
          <ColorPicker label={t("Text colour")} icon={<Baseline />} value={color} swatch={color} colors={TEXT_COLORS} noneLabel={t("Automatic")} onPick={setColor} />
          <ColorPicker label={t("Highlight")} icon={<Highlighter />} value={highlight} swatch={highlight} colors={HIGHLIGHTS} noneLabel={t("No highlight")} onPick={setHighlight} />
          <span className="format-sep" />
        </>
      )}
      {shown.has("align") && (
        <>
          <Menu>
            <MenuTrigger asChild>
              <IconButton size="sm" label={t("Alignment")} onMouseDown={keep} tipSide="top">
                {alignIcon}
              </IconButton>
            </MenuTrigger>
            <MenuContent side="top">{alignItems}</MenuContent>
          </Menu>
          {btn(t("Decrease indent"), "mod+[", false, () => indent(editor, -1), <IndentDecrease />)}
          {btn(t("Increase indent"), "mod+]", false, () => indent(editor, 1), <IndentIncrease />)}
          <span className="format-sep" />
        </>
      )}
      {shown.has("lists") && (
        <>
          {btn(t("Bulleted list"), "mod+shift+8", editor.isActive("bulletList"), () => editor.chain().focus().toggleBulletList().run(), <List />)}
          {btn(t("Numbered list"), "mod+shift+7", editor.isActive("orderedList"), () => editor.chain().focus().toggleOrderedList().run(), <ListOrdered />)}
          {btn(t("Quote"), "mod+shift+b", editor.isActive("blockquote"), () => editor.chain().focus().toggleBlockquote().run(), <Quote />)}
          <span className="format-sep" />
        </>
      )}
      {shown.has("insert") && (
        <>
          {btn(t("Link"), "mod+k", hasLink, openLink, <Link2 />)}
          <EmojiPicker onPick={(e) => editor.chain().focus().insertContent(e).run()} />
          {!inTable && <TablePicker onPick={(rows, cols) => editor.chain().focus().insertTable({ rows, cols, withHeaderRow: false }).run()} />}
        </>
      )}
      {inTable && (
        <Menu>
          <MenuTrigger asChild>
            <IconButton size="sm" label={t("Table")} active onMouseDown={keep} tipSide="top">
              <Table2 />
            </IconButton>
          </MenuTrigger>
          <MenuContent side="top">{tableItems}</MenuContent>
        </Menu>
      )}
      <Menu>
        <MenuTrigger asChild>
          <IconButton size="sm" label={t("More formatting")} onMouseDown={keep} tipSide="top">
            <MoreHorizontal />
          </IconButton>
        </MenuTrigger>
        <MenuContent side="top" align="end">
          {!shown.has("style") && (
            <>
              <MenuSub>
                <MenuSubTrigger>{t("Text style")}</MenuSubTrigger>
                <MenuSubContent>{styleItems}</MenuSubContent>
              </MenuSub>
              <MenuSub>
                <MenuSubTrigger>{t("Font")}</MenuSubTrigger>
                <MenuSubContent>{fontItems}</MenuSubContent>
              </MenuSub>
              <MenuSub>
                <MenuSubTrigger>{t("Size")}</MenuSubTrigger>
                <MenuSubContent>{sizeItems}</MenuSubContent>
              </MenuSub>
              <MenuSep />
            </>
          )}
          {!shown.has("marks") && (
            <>
              <MenuItem icon={<Bold />} onSelect={() => editor.chain().focus().toggleBold().run()} right={editor.isActive("bold") ? "✓" : undefined}>
                {t("Bold")}
              </MenuItem>
              <MenuItem icon={<Italic />} onSelect={() => editor.chain().focus().toggleItalic().run()} right={editor.isActive("italic") ? "✓" : undefined}>
                {t("Italic")}
              </MenuItem>
              <MenuItem icon={<Underline />} onSelect={() => editor.chain().focus().toggleUnderline().run()} right={editor.isActive("underline") ? "✓" : undefined}>
                {t("Underline")}
              </MenuItem>
              <MenuItem icon={<Strikethrough />} onSelect={() => editor.chain().focus().toggleStrike().run()} right={editor.isActive("strike") ? "✓" : undefined}>
                {t("Strikethrough")}
              </MenuItem>
            </>
          )}
          {!shown.has("color") && (
            <>
              <MenuSub>
                <MenuSubTrigger icon={<Baseline />}>{t("Text colour")}</MenuSubTrigger>
                <MenuSubContent>
                  <MenuItem onSelect={() => setColor(null)}>{t("Automatic")}</MenuItem>
                  {TEXT_COLORS.map(([c, name]) => (
                    <MenuItem key={c} icon={<span className="format-swatch" style={{ background: c }} />} onSelect={() => setColor(c)} right={color === c ? "✓" : undefined}>
                      {t(name)}
                    </MenuItem>
                  ))}
                </MenuSubContent>
              </MenuSub>
              <MenuSub>
                <MenuSubTrigger icon={<Highlighter />}>{t("Highlight")}</MenuSubTrigger>
                <MenuSubContent>
                  <MenuItem onSelect={() => setHighlight(null)}>{t("No highlight")}</MenuItem>
                  {HIGHLIGHTS.map(([c, name]) => (
                    <MenuItem key={c} icon={<span className="format-swatch" style={{ background: c }} />} onSelect={() => setHighlight(c)} right={highlight === c ? "✓" : undefined}>
                      {t(name)}
                    </MenuItem>
                  ))}
                </MenuSubContent>
              </MenuSub>
            </>
          )}
          {!shown.has("align") && (
            <>
              <MenuSub>
                <MenuSubTrigger icon={alignIcon}>{t("Alignment")}</MenuSubTrigger>
                <MenuSubContent>{alignItems}</MenuSubContent>
              </MenuSub>
              <MenuItem icon={<IndentDecrease />} onSelect={() => indent(editor, -1)}>
                {t("Decrease indent")}
              </MenuItem>
              <MenuItem icon={<IndentIncrease />} onSelect={() => indent(editor, 1)}>
                {t("Increase indent")}
              </MenuItem>
            </>
          )}
          {!shown.has("lists") && (
            <>
              <MenuItem icon={<List />} onSelect={() => editor.chain().focus().toggleBulletList().run()}>
                {t("Bulleted list")}
              </MenuItem>
              <MenuItem icon={<ListOrdered />} onSelect={() => editor.chain().focus().toggleOrderedList().run()}>
                {t("Numbered list")}
              </MenuItem>
              <MenuItem icon={<Quote />} onSelect={() => editor.chain().focus().toggleBlockquote().run()}>
                {t("Quote")}
              </MenuItem>
            </>
          )}
          {!shown.has("insert") && (
            <>
              <MenuItem icon={<Link2 />} onSelect={openLink} right={<Keys keys="mod+k" />}>
                {t("Link")}
              </MenuItem>
              {!inTable && (
                <MenuItem icon={<Table2 />} onSelect={() => editor.chain().focus().insertTable({ rows: 3, cols: 3, withHeaderRow: false }).run()}>
                  {t("Insert table")}
                </MenuItem>
              )}
            </>
          )}
          {(shown.size < GROUPS.length) && <MenuSep />}
          <MenuItem icon={<Code />} onSelect={() => editor.chain().focus().toggleCode().run()} right={editor.isActive("code") ? "✓" : undefined}>
            {t("Code")}
          </MenuItem>
          <MenuItem icon={<SquareCode />} onSelect={() => editor.chain().focus().toggleCodeBlock().run()} right={editor.isActive("codeBlock") ? "✓" : undefined}>
            {t("Code block")}
          </MenuItem>
          <MenuItem icon={<Subscript />} onSelect={() => editor.chain().focus().toggleSubscript().run()} right={editor.isActive("subscript") ? "✓" : undefined}>
            {t("Subscript")}
          </MenuItem>
          <MenuItem icon={<Superscript />} onSelect={() => editor.chain().focus().toggleSuperscript().run()} right={editor.isActive("superscript") ? "✓" : undefined}>
            {t("Superscript")}
          </MenuItem>
          <MenuItem icon={<Minus />} onSelect={() => editor.chain().focus().setHorizontalRule().run()}>
            {t("Horizontal line")}
          </MenuItem>
          <MenuSep />
          <MenuItem icon={<Eraser />} onSelect={() => clearFormatting(editor)} right={<Keys keys={"mod+\\"} />}>
            {t("Clear formatting")}
          </MenuItem>
          {onPlainText && (
            <>
              <MenuSep />
              <MenuItem icon={<Type />} onSelect={() => onPlainText(true)}>
                {t("Make plain text")}
              </MenuItem>
            </>
          )}
        </MenuContent>
      </Menu>
    </div>
  );
}

function ColorPicker({ label, icon, value, swatch, colors, noneLabel, onPick }: { label: string; icon: ReactNode; value: string | null; swatch: string | null; colors: Array<[string, string]>; noneLabel: string; onPick: (c: string | null) => void }) {
  return (
    <DropdownMenu.Root>
      <DropdownMenu.Trigger asChild>
        <IconButton size="sm" label={label} onMouseDown={(e) => e.preventDefault()} tipSide="top" className="format-color-btn">
          {icon}
          <span className="format-color-bar" style={{ background: swatch ?? "transparent" }} />
        </IconButton>
      </DropdownMenu.Trigger>
      <DropdownMenu.Portal>
        <DropdownMenu.Content className="menu format-palette" side="top" sideOffset={5} collisionPadding={8} loop aria-label={label}>
          <DropdownMenu.Label className="menu-label">{label}</DropdownMenu.Label>
          <div className="format-palette-grid">
            <DropdownMenu.Item className={cx("format-palette-swatch", "is-none")} onSelect={() => onPick(null)} aria-label={noneLabel} title={noneLabel} data-active={value === null ? "true" : undefined}>
              <X aria-hidden />
            </DropdownMenu.Item>
            {colors.map(([c, name]) => (
              <DropdownMenu.Item key={c} className="format-palette-swatch" style={{ background: c }} onSelect={() => onPick(c)} aria-label={t(name)} title={t(name)} data-active={value === c ? "true" : undefined} />
            ))}
          </div>
        </DropdownMenu.Content>
      </DropdownMenu.Portal>
    </DropdownMenu.Root>
  );
}

function EmojiPicker({ onPick }: { onPick: (e: string) => void }) {
  const [open, setOpen] = useState(false);
  return (
    <Popover
      open={open}
      onOpenChange={setOpen}
      side="top"
      className="format-emoji"
      trigger={
        <IconButton size="sm" label={t("Emoji")} onMouseDown={(e) => e.preventDefault()} tipSide="top">
          <Smile />
        </IconButton>
      }
    >
      <div className="format-emoji-grid" role="group" aria-label={t("Emoji")}>
        {[...new Set(EMOJI)].map((e) => (
          <button
            key={e}
            type="button"
            className="format-emoji-btn"
            onClick={() => {
              setOpen(false);
              onPick(e);
            }}
          >
            {e}
          </button>
        ))}
      </div>
    </Popover>
  );
}

const GRID = 8;

function TablePicker({ onPick }: { onPick: (rows: number, cols: number) => void }) {
  const [open, setOpen] = useState(false);
  const [hover, setHover] = useState<[number, number]>([2, 2]);
  return (
    <Popover
      open={open}
      onOpenChange={setOpen}
      side="top"
      className="format-table-picker"
      trigger={
        <IconButton size="sm" label={t("Insert table")} onMouseDown={(e) => e.preventDefault()} tipSide="top">
          <Table2 />
        </IconButton>
      }
    >
      <div className="format-table-grid" role="grid" aria-label={t("Insert table")} style={{ gridTemplateColumns: `repeat(${GRID}, 18px)` }}>
        {Array.from({ length: GRID * GRID }, (_, i) => {
          const r = Math.floor(i / GRID) + 1;
          const c = (i % GRID) + 1;
          const on = r <= hover[0] && c <= hover[1];
          return (
            <button
              key={i}
              type="button"
              className={cx("format-table-cell", on && "is-on")}
              aria-label={t("{rows} by {cols}", { rows: r, cols: c })}
              onMouseEnter={() => setHover([r, c])}
              onFocus={() => setHover([r, c])}
              onClick={() => {
                setOpen(false);
                onPick(r, c);
              }}
            />
          );
        })}
      </div>
      <div className="format-table-size tabular">{t("{rows} by {cols}", { rows: hover[0], cols: hover[1] })}</div>
    </Popover>
  );
}
