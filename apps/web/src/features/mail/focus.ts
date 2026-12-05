/**
 * Keyboard focus must never be left hanging. When the control that had it disappears (the row
 * that was archived, the toolbar of a conversation that closed), focus falls to the page and
 * Tab starts from the top of the window. This puts it back in the mail screen: on the list when
 * it is on screen, else on the open conversation.
 */
export function refocusMail(): void {
  if (typeof document === "undefined") return;
  // After React has removed what was focused.
  setTimeout(() => {
    const active = document.activeElement;
    if (active && active !== document.body && active.isConnected) return;
    const visible = (el: HTMLElement | null) => !!el && el.getClientRects().length > 0;
    const list = document.querySelector<HTMLElement>(".mail-layer:not(.is-parked) .list-scroll") ?? document.querySelector<HTMLElement>(".list-scroll");
    const reading = document.querySelector<HTMLElement>(".reading-scroll");
    const target = visible(list) ? list : visible(reading) ? reading : null;
    target?.focus({ preventScroll: true });
  }, 0);
}
