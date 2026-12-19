import type { QuickStepIcon } from "@postern/protocol";
import { N_ } from "../../lib/i18n";
import { Archive, Check, Clock, Flag, Folder, Forward, Mail, MailOpen, Reply, Star, Tag, Trash2, User, Zap, type LucideIcon } from "lucide-react";

/** The web app's picture for each Quick Step icon name (QUICK_STEP_ICONS). */
export const QUICK_STEP_ICON: Record<QuickStepIcon, LucideIcon> = {
  bolt: Zap,
  archive: Archive,
  folder: Folder,
  tag: Tag,
  flag: Flag,
  read: MailOpen,
  unread: Mail,
  trash: Trash2,
  forward: Forward,
  reply: Reply,
  check: Check,
  star: Star,
  person: User,
  clock: Clock,
};

/** What a screen reader says for each icon in the picker. */
export const QUICK_STEP_ICON_LABEL: Record<QuickStepIcon, string> = {
  bolt: N_("Lightning"),
  archive: N_("Archive"),
  folder: N_("Folder"),
  tag: N_("Tag"),
  flag: N_("Flag"),
  read: N_("Open envelope"),
  unread: N_("Envelope"),
  trash: N_("Trash"),
  forward: N_("Forward"),
  reply: N_("Reply"),
  check: N_("Check mark"),
  star: N_("Star"),
  person: N_("Person"),
  clock: N_("Clock"),
};

export function QuickStepGlyph({ icon }: { icon?: QuickStepIcon }) {
  const Icon = QUICK_STEP_ICON[icon ?? "bolt"] ?? Zap;
  return <Icon aria-hidden />;
}
