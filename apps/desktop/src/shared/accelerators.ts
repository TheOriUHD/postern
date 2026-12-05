/**
 * The app menu's keyboard shortcuts, per platform (documented in docs/apps.md).
 * No imports: used by the main process and `node --test`.
 *
 * Rules: Reply / Reply All / Forward use the keys every mail app uses (so ⌘R
 * never reloads the app); nothing on Windows or Linux uses Ctrl+Alt (that is
 * how AltGr types characters, and Ctrl+Alt+arrows belong to window managers);
 * the keys match the web app's own shortcut list where it has one.
 */
export type AcceleratorPlatform = "darwin" | "win32" | "linux";

export interface Accelerators {
  compose: string;
  newWindow: string;
  print: string;
  settings: string;
  search: string;
  findOnPage: string;
  findNext: string;
  findPrevious: string;
  commandPalette: string;
  toggleSidebar: string;
  goInbox: string;
  back: string;
  forward: string;
  /** macOS only: Windows and Linux have no free chord that isn't Ctrl+Alt (the app's own J / K keys work everywhere). */
  nextThread: string | undefined;
  previousThread: string | undefined;
  reply: string;
  replyAll: string;
  forwardMessage: string;
  zoomIn: string;
  /** The same key without Shift ("=" is where "+" lives on most keyboards). */
  zoomInUnshifted: string;
  zoomOut: string;
  zoomReset: string;
  /** Development builds only. */
  reload: string;
}

export function accelerators(platform: AcceleratorPlatform): Accelerators {
  const mac = platform === "darwin";
  return {
    compose: "CmdOrCtrl+N",
    newWindow: "CmdOrCtrl+Shift+N",
    print: "CmdOrCtrl+P",
    settings: "CmdOrCtrl+,",
    search: "CmdOrCtrl+F",
    findOnPage: mac ? "Alt+Command+F" : "F3",
    findNext: "CmdOrCtrl+G",
    findPrevious: "CmdOrCtrl+Shift+G",
    commandPalette: "CmdOrCtrl+K",
    toggleSidebar: "CmdOrCtrl+.",
    goInbox: "CmdOrCtrl+1",
    back: mac ? "Command+[" : "Alt+Left",
    forward: mac ? "Command+]" : "Alt+Right",
    nextThread: mac ? "Alt+Command+Down" : undefined,
    previousThread: mac ? "Alt+Command+Up" : undefined,
    reply: "CmdOrCtrl+R",
    replyAll: "CmdOrCtrl+Shift+R",
    forwardMessage: "CmdOrCtrl+Shift+F",
    zoomIn: "CmdOrCtrl+Plus",
    zoomInUnshifted: "CmdOrCtrl+=",
    zoomOut: "CmdOrCtrl+-",
    zoomReset: "CmdOrCtrl+0",
    reload: "CmdOrCtrl+Alt+Shift+R",
  };
}
