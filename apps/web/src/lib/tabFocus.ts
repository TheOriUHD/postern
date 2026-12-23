/** Keys that work on what Tab reached: they keep the focus outline as it is. */
const KEEP = new Set(["ArrowUp", "ArrowDown", "ArrowLeft", "ArrowRight", "Enter", " ", "Shift"]);

/**
 * Focus outlines show only while the user moves through the page with Tab. Any other key and any
 * click hides them again (`html[data-tab-focus]`, see base.css).
 */
export function watchTabFocus(doc: Document = document): () => void {
  const root = doc.documentElement;
  const onKey = (e: KeyboardEvent) => {
    if (e.key === "Tab") {
      if (!e.ctrlKey && !e.metaKey && !e.altKey) root.setAttribute("data-tab-focus", "");
    } else if (!KEEP.has(e.key)) {
      root.removeAttribute("data-tab-focus");
    }
  };
  const onPointer = () => root.removeAttribute("data-tab-focus");
  doc.addEventListener("keydown", onKey, true);
  doc.addEventListener("pointerdown", onPointer, true);
  return () => {
    doc.removeEventListener("keydown", onKey, true);
    doc.removeEventListener("pointerdown", onPointer, true);
  };
}
