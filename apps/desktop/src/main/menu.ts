import { app, Menu, type MenuItemConstructorOptions } from "electron";
import { accelerators, type AcceleratorPlatform } from "../shared/accelerators";
import type { DesktopCommand } from "../shared/ipc";
import type { MenuCommandInput } from "./shell-policy";
import { DOCS_HOME, DOCS_URL, ISSUES_URL, state } from "./state";

const isMac = process.platform === "darwin";

/** The app menu's shortcuts on this platform (see shared/accelerators.ts). */
export const ACCELERATORS = accelerators(process.platform as AcceleratorPlatform);

/** Every shortcut the fixed menu items use: the web app's own menu items can't take these. */
export function fixedAccelerators(): string[] {
  return [
    ...Object.values(ACCELERATORS).filter((a): a is string => typeof a === "string"),
    // Roles: Edit menu, window and app shortcuts.
    "CmdOrCtrl+Z",
    "CmdOrCtrl+Shift+Z",
    "CmdOrCtrl+Y",
    "CmdOrCtrl+X",
    "CmdOrCtrl+C",
    "CmdOrCtrl+V",
    "CmdOrCtrl+Shift+V",
    "CmdOrCtrl+A",
    "CmdOrCtrl+W",
    "CmdOrCtrl+Q",
    "CmdOrCtrl+M",
    "CmdOrCtrl+H",
    "Alt+CmdOrCtrl+H",
  ];
}

export interface MenuActions {
  command: (cmd: DesktopCommand | string) => void;
  newWindow: () => void;
  showMain: () => void;
  print: () => void;
  findOnPage: () => void;
  findAgain: (forward: boolean) => void;
  history: (delta: -1 | 1) => void;
  zoom: (change: "in" | "out" | "reset") => void;
  options: () => void;
  changeHub: () => void;
  makeDefaultMailApp: () => void;
  checkForUpdates: () => void;
  restartToUpdate: () => void;
  openLogs: () => void;
  openLink: (url: string) => void;
}

export interface MenuState {
  /** The window that would get a command shows a live page of the app (not loading, not the starting or offline page). */
  live: boolean;
  /** The app is open or starting: there is a main window to show. */
  appOpen: boolean;
  /** Any app window exists (print, zoom, find make sense). */
  hasWindow: boolean;
  isDefaultMailApp: boolean;
  /** Version of a downloaded update waiting for a restart. */
  updateReady: string | null;
  /** Items the web app contributes (bridge setMenuCommands). */
  webCommands: readonly MenuCommandInput[];
}

type Item = MenuItemConstructorOptions;

function webItems(s: MenuState, menu: MenuCommandInput["menu"], a: MenuActions): Item[] {
  const items: Item[] = [];
  for (const c of s.webCommands) {
    if (c.menu !== menu) continue;
    if (c.separatorBefore && items.length) items.push({ type: "separator" });
    items.push({ label: c.label, ...(c.accelerator ? { accelerator: c.accelerator } : {}), enabled: s.live && c.enabled !== false, click: () => a.command(c.id) });
  }
  return items.length ? [{ type: "separator" }, ...items] : [];
}

export function buildMenu(a: MenuActions, s: MenuState): void {
  const K = ACCELERATORS;
  const cmd = (c: DesktopCommand) => () => a.command(c);

  const updateItems: Item[] = [
    ...(s.updateReady ? [{ label: `Restart to Update to ${s.updateReady}`, click: a.restartToUpdate } as Item] : []),
    { label: "Check for Updates…", click: a.checkForUpdates },
  ];
  const appItems: Item[] = [
    { label: "Desktop App Options…", click: a.options },
    // A check mark when Postern opens email links; choosing it makes it so.
    { label: "Default Mail App", type: "checkbox", checked: s.isDefaultMailApp, click: a.makeDefaultMailApp },
    { label: "Use a Different Hub…", click: a.changeHub },
  ];

  const template: Item[] = [];
  if (isMac) {
    template.push({
      label: app.name,
      submenu: [
        { role: "about" },
        ...updateItems,
        { type: "separator" },
        { label: "Settings…", accelerator: K.settings, click: cmd("settings"), enabled: s.live },
        ...appItems,
        { type: "separator" },
        { role: "services" },
        { type: "separator" },
        { role: "hide" },
        { role: "hideOthers" },
        { role: "unhide" },
        { type: "separator" },
        { role: "quit" },
      ],
    });
  }
  template.push({
    label: "File",
    submenu: [
      { label: "New Message", accelerator: K.compose, click: cmd("compose"), enabled: s.live },
      { label: "New Window", accelerator: K.newWindow, click: a.newWindow, enabled: s.live },
      { type: "separator" },
      { label: "Print…", accelerator: K.print, click: a.print, enabled: s.live },
      { type: "separator" },
      ...(isMac
        ? [{ role: "close" } as Item]
        : [
            { label: "Settings", accelerator: K.settings, click: cmd("settings"), enabled: s.live } as Item,
            ...appItems,
            { type: "separator" } as Item,
            { role: "quit" } as Item,
          ]),
    ],
  });
  template.push({
    label: "Edit",
    submenu: [
      { role: "undo" },
      { role: "redo" },
      { type: "separator" },
      { role: "cut" },
      { role: "copy" },
      { role: "paste" },
      { role: "pasteAndMatchStyle" },
      { role: "delete" },
      { role: "selectAll" },
      { type: "separator" },
      {
        label: "Find",
        submenu: [
          { label: "Search Mail", accelerator: K.search, click: cmd("search"), enabled: s.live },
          { label: "Find on Page…", accelerator: K.findOnPage, click: a.findOnPage, enabled: s.live },
          { label: "Find Next", accelerator: K.findNext, click: () => a.findAgain(true), enabled: s.live },
          { label: "Find Previous", accelerator: K.findPrevious, click: () => a.findAgain(false), enabled: s.live },
        ],
      },
      ...(isMac ? [{ type: "separator" } as Item, { label: "Speech", submenu: [{ role: "startSpeaking" }, { role: "stopSpeaking" }] } as Item] : []),
    ],
  });
  template.push({
    label: "View",
    submenu: [
      { label: "Command Palette…", accelerator: K.commandPalette, click: cmd("commandPalette"), enabled: s.live },
      { label: "Show or Hide Sidebar", accelerator: K.toggleSidebar, click: cmd("toggleSidebar"), enabled: s.live },
      ...webItems(s, "view", a),
      { type: "separator" },
      { label: "Actual Size", accelerator: K.zoomReset, click: () => a.zoom("reset"), enabled: s.hasWindow },
      { label: "Zoom In", accelerator: K.zoomIn, click: () => a.zoom("in"), enabled: s.hasWindow },
      // "=" without Shift zooms in too, as in every browser (not shown as its own item).
      { label: "Zoom In", accelerator: K.zoomInUnshifted, click: () => a.zoom("in"), enabled: s.hasWindow, visible: false, acceleratorWorksWhenHidden: true },
      { label: "Zoom Out", accelerator: K.zoomOut, click: () => a.zoom("out"), enabled: s.hasWindow },
      { type: "separator" },
      { role: "togglefullscreen" },
      // Reloading throws away what is on screen, so it exists for development only (and never on ⌘R: that is Reply).
      ...(state.dev || process.env.POSTERN_DEVTOOLS === "1"
        ? [{ type: "separator" } as Item, { role: "reload", accelerator: K.reload } as Item, { role: "toggleDevTools" } as Item]
        : []),
    ],
  });
  template.push({
    label: "Go",
    submenu: [
      { label: "Back", accelerator: K.back, click: () => a.history(-1), enabled: s.live },
      { label: "Forward", accelerator: K.forward, click: () => a.history(1), enabled: s.live },
      { type: "separator" },
      { label: "Inbox", accelerator: K.goInbox, click: cmd("goInbox"), enabled: s.live },
      { type: "separator" },
      { label: "Next Conversation", ...(K.nextThread ? { accelerator: K.nextThread } : {}), click: cmd("nextThread"), enabled: s.live },
      { label: "Previous Conversation", ...(K.previousThread ? { accelerator: K.previousThread } : {}), click: cmd("previousThread"), enabled: s.live },
      ...webItems(s, "go", a),
    ],
  });
  template.push({
    label: "Message",
    submenu: [
      { label: "Reply", accelerator: K.reply, click: cmd("reply"), enabled: s.live },
      { label: "Reply All", accelerator: K.replyAll, click: cmd("replyAll"), enabled: s.live },
      { label: "Forward", accelerator: K.forwardMessage, click: cmd("forward"), enabled: s.live },
      ...webItems(s, "message", a),
    ],
  });
  template.push({
    role: "window",
    submenu: [
      { role: "minimize" },
      { role: "zoom" },
      { type: "separator" },
      // The main window is hidden, not closed, by its close button: this brings it back.
      { label: "Main Window", click: a.showMain, enabled: s.appOpen },
      ...(isMac ? [{ type: "separator" } as Item, { role: "front" } as Item] : [{ role: "close" } as Item]),
    ],
  });
  template.push({
    role: "help",
    submenu: [
      { label: "Postern Documentation", click: () => a.openLink(DOCS_HOME) },
      { label: "Setting Up a Hub", click: () => a.openLink(DOCS_URL) },
      { label: "Report an Issue", click: () => a.openLink(ISSUES_URL) },
      { type: "separator" },
      { label: "Open Log Folder", click: a.openLogs },
      ...(!isMac ? [{ type: "separator" } as Item, ...updateItems, { role: "about" } as Item] : []),
    ],
  });
  Menu.setApplicationMenu(Menu.buildFromTemplate(template));

  if (isMac) {
    app.dock?.setMenu(
      Menu.buildFromTemplate([
        { label: "New Message", click: cmd("compose"), enabled: s.live },
        { label: "New Window", click: a.newWindow, enabled: s.live },
        { label: "Main Window", click: a.showMain, enabled: s.appOpen },
      ]),
    );
  }
}
