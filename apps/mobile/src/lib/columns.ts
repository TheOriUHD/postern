import { useWindowDimensions } from "react-native";

/** The mailbox sidebar, when there is room for it beside the list and a conversation. */
export const SIDEBAR_WIDTH = 300;

/**
 * How many columns the window has room for. It follows the window, not the device: an iPad
 * in a narrow split behaves like a phone, and turning it adds or removes the sidebar.
 * Under 700 pt one screen at a time; from 700 the list and the conversation side by side;
 * from 1100 (an iPad on its side) the mailboxes as well.
 */
export function useColumns(): { split: boolean; sidebar: boolean; listWidth: number } {
  const { width } = useWindowDimensions();
  const split = width >= 700;
  const sidebar = width >= 1100;
  const listWidth = sidebar ? 360 : Math.round(Math.min(380, Math.max(300, width * 0.4)));
  return { split, sidebar, listWidth };
}
