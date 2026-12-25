import { SymbolView, type SymbolViewProps, type SymbolWeight } from "expo-symbols";
import type { ColorValue, StyleProp, ViewStyle } from "react-native";

import { useFontScale } from "@/theme/fontScale";

type SymbolName = Exclude<SymbolViewProps["name"], string>;

/**
 * Semantic icon names → SF Symbols (iOS) and Material Symbols (Android).
 * Screens refer to icons by meaning, so both platforms stay idiomatic.
 */
const ICONS = {
  inbox: { ios: "tray", android: "inbox" },
  inboxFull: { ios: "tray.full", android: "inbox" },
  starred: { ios: "star", android: "star" },
  starFill: { ios: "star.fill", android: "star" },
  snoozed: { ios: "clock", android: "snooze" },
  followups: { ios: "bell.badge", android: "notifications_active" },
  screener: { ios: "person.crop.circle.badge.questionmark", android: "person_search" },
  sent: { ios: "paperplane", android: "send" },
  drafts: { ios: "doc.text", android: "draft" },
  scheduled: { ios: "clock.arrow.circlepath", android: "schedule_send" },
  all: { ios: "tray.2", android: "all_inbox" },
  archive: { ios: "archivebox", android: "archive" },
  spam: { ios: "xmark.bin", android: "report" },
  trash: { ios: "trash", android: "delete" },
  folder: { ios: "folder", android: "folder" },
  tag: { ios: "tag", android: "label" },
  compose: { ios: "square.and.pencil", android: "edit_square" },
  search: { ios: "magnifyingglass", android: "search" },
  settings: { ios: "gearshape", android: "settings" },
  reply: { ios: "arrowshape.turn.up.left", android: "reply" },
  replyAll: { ios: "arrowshape.turn.up.left.2", android: "reply_all" },
  forward: { ios: "arrowshape.turn.up.right", android: "forward" },
  more: { ios: "ellipsis", android: "more_horiz" },
  moreCircle: { ios: "ellipsis.circle", android: "more_vert" },
  attach: { ios: "paperclip", android: "attach_file" },
  close: { ios: "xmark", android: "close" },
  closeCircle: { ios: "xmark.circle.fill", android: "cancel" },
  check: { ios: "checkmark", android: "check" },
  checkCircle: { ios: "checkmark.circle.fill", android: "check_circle" },
  circle: { ios: "circle", android: "radio_button_unchecked" },
  qr: { ios: "qrcode.viewfinder", android: "qr_code_scanner" },
  qrCode: { ios: "qrcode", android: "qr_code_2" },
  server: { ios: "server.rack", android: "dns" },
  person: { ios: "person.crop.circle", android: "account_circle" },
  devices: { ios: "laptopcomputer.and.iphone", android: "devices" },
  security: { ios: "lock.shield", android: "security" },
  notifications: { ios: "bell", android: "notifications" },
  notificationsOff: { ios: "bell.slash", android: "notifications_off" },
  appearance: { ios: "paintbrush", android: "palette" },
  swipe: { ios: "hand.draw", android: "swipe" },
  lock: { ios: "lock", android: "lock" },
  faceId: { ios: "faceid", android: "fingerprint" },
  info: { ios: "info.circle", android: "info" },
  add: { ios: "plus", android: "add" },
  addCircle: { ios: "plus.circle.fill", android: "add_circle" },
  chevronRight: { ios: "chevron.right", android: "chevron_right" },
  chevronDown: { ios: "chevron.down", android: "expand_more" },
  chevronUp: { ios: "chevron.up", android: "expand_less" },
  warning: { ios: "exclamationmark.triangle.fill", android: "warning" },
  warningOutline: { ios: "exclamationmark.triangle", android: "warning" },
  error: { ios: "exclamationmark.circle.fill", android: "error" },
  shield: { ios: "checkmark.shield", android: "shield" },
  block: { ios: "hand.raised", android: "block" },
  image: { ios: "photo", android: "image" },
  calendar: { ios: "calendar", android: "calendar_month" },
  location: { ios: "mappin.and.ellipse", android: "location_on" },
  unsubscribe: { ios: "envelope.badge.shield.half.filled", android: "unsubscribe" },
  link: { ios: "link", android: "link" },
  logout: { ios: "rectangle.portrait.and.arrow.right", android: "logout" },
  refresh: { ios: "arrow.clockwise", android: "refresh" },
  offline: { ios: "wifi.slash", android: "cloud_off" },
  hubOffline: { ios: "icloud.slash", android: "cloud_off" },
  markRead: { ios: "envelope.open", android: "mark_email_read" },
  markUnread: { ios: "envelope.badge", android: "mark_email_unread" },
  mail: { ios: "envelope", android: "mail" },
  flag: { ios: "flag", android: "flag" },
  pin: { ios: "pin", android: "push_pin" },
  pinFill: { ios: "pin.fill", android: "push_pin" },
  mute: { ios: "bell.slash", android: "notifications_off" },
  move: { ios: "folder.badge.plus", android: "drive_file_move" },
  filter: { ios: "line.3.horizontal.decrease.circle", android: "filter_list" },
  undo: { ios: "arrow.uturn.backward", android: "undo" },
  vip: { ios: "star.circle", android: "stars" },
  sync: { ios: "arrow.triangle.2.circlepath", android: "sync" },
  syncProblem: { ios: "exclamationmark.arrow.triangle.2.circlepath", android: "sync_problem" },
  bold: { ios: "bold", android: "format_bold" },
  italic: { ios: "italic", android: "format_italic" },
  list: { ios: "list.bullet", android: "format_list_bulleted" },
  quote: { ios: "text.quote", android: "format_quote" },
  document: { ios: "doc", android: "description" },
  share: { ios: "square.and.arrow.up", android: "share" },
  openExternal: { ios: "arrow.up.right.square", android: "open_in_new" },
  download: { ios: "arrow.down.circle", android: "download" },
  template: { ios: "text.badge.plus", android: "post_add" },
  globe: { ios: "globe", android: "language" },
  phone: { ios: "iphone", android: "smartphone" },
  watch: { ios: "applewatch", android: "watch" },
  laptop: { ios: "laptopcomputer", android: "computer" },
  key: { ios: "key", android: "key" },
  history: { ios: "clock.arrow.circlepath", android: "history" },
  sidebar: { ios: "sidebar.left", android: "menu" },
  space: { ios: "square.stack.3d.up", android: "workspaces" },
  copy: { ios: "doc.on.doc", android: "content_copy" },
  bolt: { ios: "bolt", android: "bolt" },
  sparkles: { ios: "sparkles", android: "auto_awesome" },
  eye: { ios: "eye", android: "visibility" },
  alarm: { ios: "alarm", android: "alarm" },
  pause: { ios: "pause.circle", android: "pause_circle" },
  torch: { ios: "flashlight.on.fill", android: "flashlight_on" },
  torchOff: { ios: "flashlight.off.fill", android: "flashlight_off" },
  keyboard: { ios: "keyboard", android: "keyboard" },
  calendarClock: { ios: "calendar.badge.clock", android: "event_upcoming" },
  moon: { ios: "moon", android: "bedtime" },
  sunrise: { ios: "sunrise", android: "wb_twilight" },
  sun: { ios: "sun.max", android: "light_mode" },
  weekend: { ios: "sofa", android: "weekend" },
} as const satisfies Record<string, SymbolName>;

export type IconName = keyof typeof ICONS;

const OPTICAL_BOOST = 1.15;

/**
 * `size` is the size at the default text size. Like SF Symbols next to text, the
 * icon grows with the user's text size setting (up to 1.3×); pass `fixed` where
 * the surrounding layout cannot give it more room.
 */
export function Icon({
  name,
  size: baseSize = 22,
  color,
  weight,
  style,
  accessibilityLabel,
  fixed,
}: {
  name: IconName;
  size?: number;
  color: ColorValue;
  weight?: SymbolWeight;
  style?: StyleProp<ViewStyle>;
  accessibilityLabel?: string;
  fixed?: boolean;
}) {
  const scale = useFontScale();
  // SF Symbols draw well inside their box, so the sizes the screens ask for read small next to
  // text: every icon gets OPTICAL_BOOST more room (not the `fixed` ones, whose layout is tight)
  // and a medium stroke unless a screen asks for another weight.
  const size = fixed ? baseSize : Math.round(baseSize * scale * OPTICAL_BOOST);
  return (
    <SymbolView
      name={ICONS[name]}
      size={size}
      tintColor={color}
      weight={weight ?? "medium"}
      resizeMode="scaleAspectFit"
      style={[{ width: size, height: size }, style]}
      accessible={!!accessibilityLabel}
      accessibilityLabel={accessibilityLabel}
      importantForAccessibility={accessibilityLabel ? "yes" : "no-hide-descendants"}
    />
  );
}

/** The SF Symbol behind an icon name, for native iOS controls (toolbar items, menus). */
export function sfSymbol(name: IconName): (typeof ICONS)[IconName]["ios"] {
  return ICONS[name].ios;
}
