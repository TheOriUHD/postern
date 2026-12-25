import { app, Menu, type MenuItemConstructorOptions } from "electron";
import { accelerators, type AcceleratorPlatform } from "../shared/accelerators";
import type { DesktopCommand } from "../shared/ipc";
import type { MenuCommandInput } from "./shell-policy";
import { tr, trc } from "./i18n";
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
    ...(s.updateReady ? [{ label: tr("Restart to Update to {version}", { version: s.updateReady }), click: a.restartToUpdate } as Item] : []),
    { label: tr("Check for Updates…"), click: a.checkForUpdates },
  ];
  const appItems: Item[] = [
    { label: tr("Desktop App Options…"), click: a.options },
    // A check mark when Postern opens email links; choosing it makes it so.
    { label: tr("Default Mail App"), type: "checkbox", checked: s.isDefaultMailApp, click: a.makeDefaultMailApp },
    { label: tr("Use a Different Hub…"), click: a.changeHub },
  ];

  const template: Item[] = [];
  if (isMac) {
    template.push({
      label: app.name,
      submenu: [
        { role: "about", label: tr("About Postern") },
        ...updateItems,
        { type: "separator" },
        { label: tr("Settings…"), accelerator: K.settings, click: cmd("settings"), enabled: s.live },
        ...appItems,
        { type: "separator" },
        { role: "services", label: tr("Services") },
        { type: "separator" },
        { role: "hide", label: tr("Hide Postern") },
        { role: "hideOthers", label: tr("Hide Others") },
        { role: "unhide", label: tr("Show All") },
        { type: "separator" },
        { role: "quit", label: tr("Quit Postern") },
      ],
    });
  }
  template.push({
    label: tr("File"),
    submenu: [
      { label: tr("New Message"), accelerator: K.compose, click: cmd("compose"), enabled: s.live },
      { label: tr("New Window"), accelerator: K.newWindow, click: a.newWindow, enabled: s.live },
      { type: "separator" },
      { label: tr("Print…"), accelerator: K.print, click: a.print, enabled: s.live },
      { type: "separator" },
      ...(isMac
        ? [{ role: "close", label: tr("Close Window") } as Item]
        : [
            { label: tr("Settings"), accelerator: K.settings, click: cmd("settings"), enabled: s.live } as Item,
            ...appItems,
            { type: "separator" } as Item,
            { role: "quit", label: tr("Quit Postern") } as Item,
          ]),
    ],
  });
  template.push({
    label: tr("Edit"),
    submenu: [
      { role: "undo", label: tr("Undo") },
      { role: "redo", label: tr("Redo") },
      { type: "separator" },
      { role: "cut", label: tr("Cut") },
      { role: "copy", label: tr("Copy") },
      { role: "paste", label: tr("Paste") },
      { role: "pasteAndMatchStyle", label: tr("Paste and Match Style") },
      { role: "delete", label: tr("Delete") },
      { role: "selectAll", label: tr("Select All") },
      { type: "separator" },
      {
        label: tr("Find"),
        submenu: [
          { label: tr("Search Mail"), accelerator: K.search, click: cmd("search"), enabled: s.live },
          { label: tr("Find on Page…"), accelerator: K.findOnPage, click: a.findOnPage, enabled: s.live },
          { label: tr("Find Next"), accelerator: K.findNext, click: () => a.findAgain(true), enabled: s.live },
          { label: tr("Find Previous"), accelerator: K.findPrevious, click: () => a.findAgain(false), enabled: s.live },
        ],
      },
      ...(isMac ? [{ type: "separator" } as Item, { label: tr("Speech"), submenu: [{ role: "startSpeaking", label: tr("Start Speaking") }, { role: "stopSpeaking", label: tr("Stop Speaking") }] } as Item] : []),
    ],
  });
  template.push({
    label: tr("View"),
    submenu: [
      { label: tr("Command Palette…"), accelerator: K.commandPalette, click: cmd("commandPalette"), enabled: s.live },
      { label: tr("Show or Hide Sidebar"), accelerator: K.toggleSidebar, click: cmd("toggleSidebar"), enabled: s.live },
      ...webItems(s, "view", a),
      { type: "separator" },
      { label: tr("Actual Size"), accelerator: K.zoomReset, click: () => a.zoom("reset"), enabled: s.hasWindow },
      { label: tr("Zoom In"), accelerator: K.zoomIn, click: () => a.zoom("in"), enabled: s.hasWindow },
      // "=" without Shift zooms in too, as in every browser (not shown as its own item).
      { label: tr("Zoom In"), accelerator: K.zoomInUnshifted, click: () => a.zoom("in"), enabled: s.hasWindow, visible: false, acceleratorWorksWhenHidden: true },
      { label: tr("Zoom Out"), accelerator: K.zoomOut, click: () => a.zoom("out"), enabled: s.hasWindow },
      { type: "separator" },
      { role: "togglefullscreen", label: tr("Toggle Full Screen") },
      // Reloading throws away what is on screen, so it exists for development only (and never on ⌘R: that is Reply).
      ...(state.dev || process.env.POSTERN_DEVTOOLS === "1"
        ? [{ type: "separator" } as Item, { role: "reload", label: tr("Reload"), accelerator: K.reload } as Item, { role: "toggleDevTools", label: tr("Toggle Developer Tools") } as Item]
        : []),
    ],
  });
  template.push({
    label: tr("Go"),
    submenu: [
      { label: tr("Back"), accelerator: K.back, click: () => a.history(-1), enabled: s.live },
      { label: tr("Forward"), accelerator: K.forward, click: () => a.history(1), enabled: s.live },
      { type: "separator" },
      { label: tr("Inbox"), accelerator: K.goInbox, click: cmd("goInbox"), enabled: s.live },
      { type: "separator" },
      { label: tr("Next Conversation"), ...(K.nextThread ? { accelerator: K.nextThread } : {}), click: cmd("nextThread"), enabled: s.live },
      { label: tr("Previous Conversation"), ...(K.previousThread ? { accelerator: K.previousThread } : {}), click: cmd("previousThread"), enabled: s.live },
      ...webItems(s, "go", a),
    ],
  });
  template.push({
    label: tr("Message"),
    submenu: [
      { label: tr("Reply"), accelerator: K.reply, click: cmd("reply"), enabled: s.live },
      { label: tr("Reply All"), accelerator: K.replyAll, click: cmd("replyAll"), enabled: s.live },
      { label: trc("message", "Forward"), accelerator: K.forwardMessage, click: cmd("forward"), enabled: s.live },
      ...webItems(s, "message", a),
    ],
  });
  template.push({
    role: "window",
    label: tr("Window"),
    submenu: [
      { role: "minimize", label: isMac ? tr("Minimize") : trc("window", "Minimize") },
      { role: "zoom", label: tr("Zoom") },
      { type: "separator" },
      // The main window is hidden, not closed, by its close button: this brings it back.
      { label: tr("Main Window"), click: a.showMain, enabled: s.appOpen },
      ...(isMac ? [{ type: "separator" } as Item, { role: "front", label: tr("Bring All to Front") } as Item] : [{ role: "close", label: tr("Close Window") } as Item]),
    ],
  });
  template.push({
    role: "help",
    label: tr("Help"),
    submenu: [
      { label: tr("Postern Documentation"), click: () => a.openLink(DOCS_HOME) },
      { label: tr("Setting Up a Hub"), click: () => a.openLink(DOCS_URL) },
      { label: tr("Report an Issue"), click: () => a.openLink(ISSUES_URL) },
      { type: "separator" },
      { label: tr("Open Log Folder"), click: a.openLogs },
      ...(!isMac ? [{ type: "separator" } as Item, ...updateItems, { role: "about", label: tr("About Postern") } as Item] : []),
    ],
  });
  Menu.setApplicationMenu(Menu.buildFromTemplate(template));

  if (isMac) {
    app.dock?.setMenu(
      Menu.buildFromTemplate([
        { label: tr("New Message"), click: cmd("compose"), enabled: s.live },
        { label: tr("New Window"), click: a.newWindow, enabled: s.live },
        { label: tr("Main Window"), click: a.showMain, enabled: s.appOpen },
      ]),
    );
  }
}
