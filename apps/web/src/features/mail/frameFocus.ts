/**
 * A message shown in the sandboxed frame takes the keyboard when it is clicked: keys pressed
 * afterwards go into the frame, where nothing listens, and every shortcut (J, E, Esc, ⌘K…)
 * would be dead until the user clicks elsewhere. The frame cannot tell us anything (no scripts,
 * no same-origin), so the page watches for the moment it loses the keyboard to a mail frame and
 * takes it straight back. The click itself still does what it did: links open, text is selected
 * and stays selected.
 *
 * Copying is the one thing that needs the frame to have the keyboard: the browser copies from
 * the focused document. So when the user presses ⌘C / Ctrl+C with nothing selected in the app
 * right after using a frame, the frame gets the keyboard for a moment.
 */

export const FRAME_SELECTOR = "iframe.mail-frame";

/** How long a frame keeps the keyboard after ⌘C handed it over. */
export const COPY_LEND_MS = 2500;

export type FrameFocusStep = "return" | "wait" | "none";

/** What to do when the page notices where the keyboard is. */
export function frameFocusStep(s: { activeIsMailFrame: boolean; now: number; lentUntil: number }): FrameFocusStep {
  if (!s.activeIsMailFrame) return "none";
  return s.now < s.lentUntil ? "wait" : "return";
}

/** Should this key press hand the keyboard to the frame the user just worked in, so the copy reaches its selection? */
export function shouldLendForCopy(s: { key: string; mod: boolean; shift: boolean; alt: boolean; frameInUse: boolean; appHasSelection: boolean; typing: boolean }): boolean {
  if (!s.mod || s.shift || s.alt || s.key.toLowerCase() !== "c") return false;
  return s.frameInUse && !s.appHasSelection && !s.typing;
}

interface Options {
  /** Shown when the keyboard was handed to the frame for copying (the copy may need a second press). */
  onLend?: () => void;
  isMac?: boolean;
}

let installed = 0;
let uninstall: (() => void) | null = null;

/**
 * Start watching (counted: every mounted frame asks for it, the last one to go stops it).
 * Returns the function that takes this request back.
 */
export function watchFrameFocus(opts: Options = {}): () => void {
  installed++;
  if (!uninstall) uninstall = install(opts);
  let done = false;
  return () => {
    if (done) return;
    done = true;
    installed--;
    if (installed <= 0 && uninstall) {
      uninstall();
      uninstall = null;
      installed = 0;
    }
  };
}

function install(opts: Options): () => void {
  if (typeof window === "undefined" || typeof document === "undefined") return () => undefined;
  const mac = opts.isMac ?? /Mac|iPhone|iPad/.test(navigator.platform || navigator.userAgent);
  /** The frame the user last put the pointer or the keyboard in, until they use the app again. */
  let used: HTMLIFrameElement | null = null;
  let lentUntil = 0;
  let timer: ReturnType<typeof setTimeout> | null = null;

  const activeFrame = (): HTMLIFrameElement | null => {
    const a = document.activeElement;
    return a instanceof HTMLIFrameElement && a.matches(FRAME_SELECTOR) ? a : null;
  };

  const giveBack = (frame: HTMLIFrameElement) => {
    // The reading pane's scroll area: Space, Page Down and the arrow keys keep scrolling the conversation.
    const target = frame.closest<HTMLElement>("[data-focus-home]") ?? frame.closest<HTMLElement>(".reading-scroll");
    if (target) target.focus({ preventScroll: true });
    if (document.activeElement === frame) frame.blur();
    if (document.activeElement === frame) window.focus();
  };

  const check = () => {
    timer = null;
    const frame = activeFrame();
    const step = frameFocusStep({ activeIsMailFrame: !!frame, now: Date.now(), lentUntil });
    if (!frame || step === "none") return;
    used = frame;
    if (step === "wait") {
      schedule(Math.max(30, lentUntil - Date.now()));
      return;
    }
    giveBack(frame);
  };

  const schedule = (ms: number) => {
    if (timer) clearTimeout(timer);
    timer = setTimeout(check, ms);
  };

  // Losing the keyboard to a frame shows up as the window's "blur" with the frame as active element.
  const onBlur = () => schedule(0);
  // Coming back from another tab or app with the frame still holding the keyboard.
  const onFocus = () => schedule(0);

  // Any use of the app itself ends the frame's turn.
  const onPointerDown = () => {
    used = null;
    lentUntil = 0;
  };

  const onKeyDown = (e: KeyboardEvent) => {
    const frame = used && used.isConnected ? used : null;
    const sel = document.getSelection();
    const t = e.target as HTMLElement | null;
    const typing = !!t && (t.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(t.tagName));
    const lend = shouldLendForCopy({
      key: e.key,
      mod: mac ? e.metaKey : e.ctrlKey,
      shift: e.shiftKey,
      alt: e.altKey,
      frameInUse: !!frame,
      appHasSelection: !!sel && !sel.isCollapsed,
      typing,
    });
    if (!lend || !frame) return;
    lentUntil = Date.now() + COPY_LEND_MS;
    frame.focus({ preventScroll: true });
    schedule(COPY_LEND_MS);
    opts.onLend?.();
  };

  window.addEventListener("blur", onBlur);
  window.addEventListener("focus", onFocus);
  document.addEventListener("pointerdown", onPointerDown, true);
  document.addEventListener("keydown", onKeyDown, true);
  // A frame that is clicked while the page is busy: one more look shortly after.
  const poll = setInterval(() => {
    if (!timer && activeFrame() && Date.now() >= lentUntil) schedule(0);
  }, 400);
  return () => {
    window.removeEventListener("blur", onBlur);
    window.removeEventListener("focus", onFocus);
    document.removeEventListener("pointerdown", onPointerDown, true);
    document.removeEventListener("keydown", onKeyDown, true);
    clearInterval(poll);
    if (timer) clearTimeout(timer);
  };
}
