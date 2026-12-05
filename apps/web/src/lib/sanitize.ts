/**
 * Small allow-list sanitizer for HTML the app renders inline (signatures,
 * templates previews). Message bodies never go through this: they are
 * sanitised by the engine and then either checked again and drawn in a
 * shadow root or put in a sandboxed iframe (features/mail/MailBody.tsx).
 *
 * The result is serialised and parsed again by the caller, so only elements
 * without special parsing rules survive (no raw-text, foreign or template
 * content), and their attributes are an allow-list.
 */
const ALLOWED = new Set(["a", "b", "strong", "i", "em", "u", "s", "br", "p", "div", "span", "ul", "ol", "li", "blockquote", "img", "h2", "h3", "small", "code", "pre", "hr", "table", "tbody", "tr", "td", "th"]);
const ATTRS = new Set(["href", "src", "alt", "title", "width", "height", "colspan", "rowspan"]);

export function sanitizeHtml(html: string): string {
  const doc = new DOMParser().parseFromString(`<div>${html}</div>`, "text/html");
  const root = doc.body.firstElementChild!;
  const walk = (el: Element) => {
    for (const child of [...el.children]) {
      const tag = child.tagName.toLowerCase();
      if (!ALLOWED.has(tag)) {
        if (["script", "style", "iframe", "object", "embed", "form", "input", "button", "textarea", "select", "meta", "link", "base", "svg", "math", "template", "noscript", "noembed", "noframes", "xmp", "plaintext", "title", "frame", "frameset"].includes(tag)) child.remove();
        else {
          walk(child);
          child.replaceWith(...child.childNodes);
        }
        continue;
      }
      for (const attr of [...child.attributes]) {
        const name = attr.name.toLowerCase();
        if (!ATTRS.has(name)) child.removeAttribute(attr.name);
        else if ((name === "href" || name === "src") && !/^(https?:|mailto:|cid:|data:image\/|\/)/i.test(attr.value.trim())) child.removeAttribute(attr.name);
      }
      if (tag === "a") {
        child.setAttribute("target", "_blank");
        child.setAttribute("rel", "noopener noreferrer");
      }
      walk(child);
    }
  };
  walk(root);
  return root.innerHTML;
}
