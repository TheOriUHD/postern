# Compose HTML: the one subset every editor reads and writes

Postern has four rich-text editors: TipTap on the web, NSTextView on the Mac, UITextView
(TextKit 2) on iPhone and iPad, and a WebView2 `contenteditable` on Windows. A draft written on one
device is opened and saved again on another, so all four read and write **the same HTML**.
This file is that contract. If an editor shows something it cannot write in this subset, the
user loses it on the next save. So every editor keeps everything listed here, and writes nothing
else.

It covers the **user's text** (the "body" part of a draft). The signature block, the quoted original and the
forward block (`DraftHTML` / `draftHtml.ts`) keep their own wrappers and are sent as they are.
When the user edits them in place ("Edit for this message", "Edit quoted text"), they are read
and written with the same rules.

Round-trip fixtures: `tests/compose-html/` (see [Tests](#tests)).

## 1. Blocks

| Element | Notes |
|---|---|
| `<p>` | Paragraph. An empty paragraph is `<p><br></p>` (readers also accept `<p></p>`). |
| `<h1>` `<h2>` `<h3>` | Headings. Readers turn `<h4>`–`<h6>` into `<h3>`. |
| `<blockquote>` | Quote; may nest. Quotes of the original mail carry `type="cite"`; written as read. |
| `<ul>` `<ol>` `<li>` | Lists. A nested list sits inside the `<li>` after its text: `<li>one<ul><li>two</li></ul></li>`. `<ol start="N">` is kept. Readers accept `<li><p>…</p></li>` (TipTap) and write `<li>…</li>`. |
| `<pre>` | Code block: plain text only (no marks inside), newlines kept. Readers accept `<pre><code>…</code></pre>` and write `<pre>…</pre>`. |
| `<hr>` | Horizontal rule. |
| `<table>` `<tbody>` `<tr>` `<th>` `<td>` | Simple tables: rows of cells, `colspan` / `rowspan` greater than 1 kept. Cell content is inline text and `<br>` (readers flatten paragraphs inside a cell into lines with `<br>`). No `<thead>`/`<tfoot>`/`<colgroup>` in output (readers move their rows into `<tbody>`). Editors write bare tables; **the Hub adds borders and padding at send** (§6). |
| `<br>` | Line break inside a block. |

Block styles (in the `style` attribute, on `p`, `h1`–`h3`, and on `td`/`th` for `text-align`):

| Property | Values written | Readers also accept |
|---|---|---|
| `text-align` | `center`, `right`, `justify` (left is the default and never written) | `left` (dropped), `start`/`end` (as left/right), the `align` attribute |
| `margin-left` | `40px`, `80px`, … (indent level × 40px, at most 8 levels) | any px/pt/em value, rounded to the nearest level; Gmail's `<blockquote style="margin:0 0 0 40px;border:none;padding:0">` and `padding-left` become one level each |

When both are present, `text-align` comes first. Nothing else goes in a block's style. Lists
are indented by nesting, not by margin.

## 2. Inline

| Element | Meaning | Readers also accept |
|---|---|---|
| `<b>` | bold | `<strong>`, `font-weight:bold` / ≥ 600 |
| `<i>` | italic | `<em>`, `font-style:italic` |
| `<u>` | underline | `text-decoration:underline` |
| `<s>` | strikethrough | `<strike>`, `<del>`, `text-decoration:line-through` |
| `<code>` | inline code | `<tt>`, `<kbd>`, `<samp>` |
| `<sub>` `<sup>` | subscript, superscript | |
| `<a href>` | link: `http`, `https`, `mailto`, `tel` only | other schemes: the text stays, the link goes |
| `<span style>` | text style, see below | `<font color face size>`, `<mark>` (= yellow background) |
| `<img>` | picture, see §3 | |

Text style: one `<span>` per run, its declarations in this order, each written only when it
differs from the default:

| Property | Values written |
|---|---|
| `font-family` | one of the stacks in §4, exactly as written there |
| `font-size` | integer px from the list in §4 (`font-size:18px`) |
| `color` | `#rrggbb`, lowercase |
| `background-color` | `#rrggbb`, lowercase (highlight) |

Readers convert `rgb()`, 3-digit hex and named colours to `#rrggbb`, `pt` to px (× 4/3, rounded),
and `font-family` values that match a stack (whole, or by its **first family**, see §4) to that stack. An unknown family is **kept as written** (it round-trips; the editor
shows it in its nearest font or the default). The default text colour (black, or the editor's own
text colour in dark mode) is never written as `color`.

**Nesting order**, outermost first: `a`, `span`, `b`, `i`, `u`, `s`, `code`, `sub`/`sup`.
Example: `<a href="https://x.example"><span style="color:#c00000"><b><i>Hi</i></b></span></a>`.
Inside a link, underline is not written (links are underlined anyway).

Whitespace: HTML rules apply when reading (a run of ordinary spaces is one space; `&nbsp;` is a
non-breaking space and stays one). Spaces the user typed in a row are written as alternating
` ` and `&nbsp;`; a tab outside `<pre>` becomes four `&nbsp;`. `&`, `<` and `>` are escaped in text; `"` too in attribute values.

## 3. Pictures

`<img src alt width>`; `height` only together with `width`, written when the source had it.

| `src` | Meaning |
|---|---|
| `cid:<content-id>` | an upload of this draft, sent as an inline part |
| `/api/v1/uploads/<id>` … (Hub-signed links) | how some editors show an upload while editing; `draftHtml`/`DraftHTML` map it to `cid:` before saving |
| `https://…`, `http://…` | a picture on the web (signature logos, quoted mail); kept as is |
| `postern-asset:<id>` | a signature picture in the Hub's asset store (batch 2C) |
| `data:image/…` | **not written** in a draft: editors upload it and write `cid:`. Readers keep one if it is there (old drafts, quotes). |

**Image size** (every editor that shows pictures offers it, like Apple Mail's Image Size):
Small = `width="320"`, Medium = `width="640"`, Large = `width="1024"`, Actual size = no `width`
(the editor shows it at most as wide as the text). The width is CSS pixels. The editor offers the
menu on the picture (context menu, or a small bar when the picture is selected).

**Downscale on send** (Hub, §6): an inline upload referenced with `width="W"` whose pixel width
is more than 2 × W is scaled to 2 × W before sending (JPEG stays JPEG at quality 85; PNG stays
PNG; GIF and other types are sent as they are). Recipients get retina-sharp pictures, not
4000-pixel screenshots. Editors may also scale before upload (the Mac does, `scaledForMail`).

## 4. Fonts and sizes

The font menu in every editor, in this order. `key` is what an identity stores (§5).

| key | Menu name (en / de) | `font-family` written |
|---|---|---|
| `sans` | Sans Serif / Serifenlos | `Arial, Helvetica, sans-serif` |
| `serif` | Serif / Serif | `Georgia, 'Times New Roman', serif` |
| `mono` | Fixed Width / Feste Breite | `'Courier New', Courier, monospace` |
| `arial` | Arial | `Arial, sans-serif` |
| `calibri` | Calibri | `Calibri, Carlito, sans-serif` |
| `georgia` | Georgia | `Georgia, serif` |
| `helvetica` | Helvetica | `Helvetica, Arial, sans-serif` |
| `times` | Times New Roman | `'Times New Roman', Times, serif` |
| `trebuchet` | Trebuchet MS | `'Trebuchet MS', sans-serif` |
| `verdana` | Verdana | `Verdana, Geneva, sans-serif` |

Two pairs of stacks share a first family (`sans`/`arial`: Arial, `serif`/`georgia`: Georgia),
so a reader matches in two steps: a value equal to a whole stack (compared case-insensitively,
quotes and spaces ignored) is that stack; otherwise the first family decides, and for Arial and
Georgia that is the font's own stack (`arial`, `georgia`), not the generic one. Single quotes
inside the value (the attribute uses double quotes).

Sizes (menu name en / de, px): Small / Klein `12`, Normal / Normal — (no `font-size`), Large /
Groß `18`, Huge / Riesig `24`. Readers keep any other px size as written (it round-trips) and
show it in the size menu as "Other".

The editor's own default (system font, the platform's normal size) is **not** a font from this
list and is never written.

## 5. Default compose font per identity

`Identity` gets two optional fields (protocol `packages/protocol/src/index.ts`, Hub
`mailapi.Identity`, PosternKit, Postern.Core):

```ts
composeFont?: string;      // a key from §4; "" or absent = the app's default
composeFontSize?: number;  // px from §4 (12, 18, 24); 0 or absent = normal
```

`PATCH /api/v1/identities/{id}` accepts both (unknown keys and sizes are refused with 400).

- **Editors** show the body in the identity's font and size (so the user sees what will be
  sent) and switch it when the From changes. They do **not** write the default font into the
  draft HTML: only text the user styled differently gets a `<span>`.
- **The Hub** applies it at send: when the identity has a compose font or size, the user's
  text (everything before the signature block, the quote or the forward block) is wrapped in
  `<div style="font-family:…;font-size:…px">…</div>`. A draft is therefore sent in the font of
  the identity it is sent from, whatever device wrote it.
- **Settings**: every app's identity (address) settings get "Font" and "Size" pickers, with a
  preview line.

## 6. What the Hub does at send

1. Compose font wrapper (§5).
2. Tables in the user's text without a `style` get `border-collapse:collapse`; their `td`/`th`
   without border styles get `border:1px solid #d0d0d0;padding:4px 8px;vertical-align:top`
   (text-align kept). Tables in the signature and the quote (often layout tables) are left alone.
3. Inline pictures downscaled (§3).
4. The reading sanitizer (`hub/internal/mail/sanitize`) keeps every element and style in this
   subset, so a sent message reads back as written (tested in `sanitize_test.go`).

## 7. Plain-text compose

Every composer has a **Plain Text / Rich Text** switch (web: format menu; Mac: Format ▸ Make
Plain Text / Make Rich Text, ⇧⌘T like Apple Mail; iOS: in the composer's ⋯ menu; Windows: format
bar menu). Switching to plain text warns once if the text has formatting ("Formatting,
pictures and links will be removed") and converts the body with the shared HTML-to-text rules;
switching back turns each line into a paragraph.

Protocol: `DraftInput.plainText?: boolean`. When true:

- `text` is the body, written by the user, and `html` is `""`. The signature and quote are
  plain text too: the signature as `-- \n<signature text>`, the quoted original as
  `"On … wrote:"` + lines prefixed with `> `.
- `POST /api/v1/compose/prefill` takes `plainText: true` and answers with `text` in that form
  and `html: ""`.
- **The Hub sends `text/plain` only** (no `multipart/alternative`), `charset=utf-8;
  format=flowed; delsp=no` (RFC 3676): lines longer than 72 characters are wrapped at spaces
  with soft breaks (a trailing space), quoted lines (`>`) are not re-wrapped, lines starting with
  a space, `>` (outside quotes) or `From ` are space-stuffed, and the `-- ` signature separator
  is never touched. Inline pictures cannot exist; attachments are sent as usual
  (`multipart/mixed`).

A plain-text draft opens as plain text on every device. Editors show it in a plain text view
(the platform's monospace font is optional; the web uses the body font).

## 8. Tests

`tests/compose-html/` holds pairs: `NAME.in.html` (what a draft may contain, as another editor or
an older draft wrote it) and `NAME.out.html` (what every editor must write after reading it). Each
platform has a test that, for every pair:

1. reads `NAME.in.html` into its editor model and writes it out: the result, **canonicalized**,
   must equal `NAME.out.html` canonicalized;
2. reads `NAME.out.html` and writes it out again: unchanged after canonicalizing (idempotent).

| Platform | Test | Reads with |
|---|---|---|
| Web | `apps/web/src/features/compose/composeHtml.test.ts` | a headless TipTap `Editor` with the composer's extensions |
| Mac / iOS | `apps/mac/PosternKit/Tests/ComposeHTMLRoundTripTests.swift` | `RichTextHTML.editorText` → `RichTextHTML.html` |
| Windows | `apps/windows/tests/Postern.Core.Tests/ComposeHtmlRoundTripTests.cs` | `ComposeHtml.Normalize` (the normalizer every save and paste goes through) |
| Hub | `hub/internal/mail/sanitize/sanitize_test.go` (`TestComposeSubsetSurvives`) | the reading sanitizer must keep every `*.out.html` |

**Canonicalizing** (only for comparing; editors still write the exact form above): outside `<pre>`, remove
whitespace that contains a line break between two tags; inside `style`, lowercase property names, remove spaces around `:` and
`;` and after commas, drop a trailing `;`; sort attributes by name; `<strong>`→`<b>`,
`<em>`→`<i>`, `<p></p>`→`<p><br></p>`, the character U+00A0 → `&nbsp;`, `&quot;` in text → `"`,
trim the whole string. Nothing else: the nesting order, the colour format and the
font stacks must match exactly.

Fixtures that an editor genuinely can't hold (none are expected) must be listed in that
platform's test with the reason, never silently skipped.
