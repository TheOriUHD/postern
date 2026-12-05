/**
 * Hands the time picked in the schedule sheet (the `/snooze` route) back to the
 * screen that opened it. Route params can only carry text, so the opener leaves a
 * handler here and passes its token along.
 *
 * The handler says what the sheet should do next:
 * - "back": close the sheet (the opener stays as it is).
 * - "handled": the opener has already navigated (it closed itself and the sheet in one go).
 * While the handler works (sending takes a moment) the sheet stays open and shows that it is busy,
 * so nothing is presented or dismissed while another transition is still running.
 */
export type PickResult = "back" | "handled";
type Handler = (date: Date) => PickResult | Promise<PickResult>;

const handlers = new Map<string, Handler>();
let counter = 0;

export function registerPick(handler: Handler): { token: string; release: () => void } {
  counter += 1;
  const token = `pick${counter}`;
  handlers.set(token, handler);
  return { token, release: () => void handlers.delete(token) };
}

/** Delivers the picked time. "back" when nobody is waiting for it any more. */
export async function deliverPick(token: string | undefined, date: Date): Promise<PickResult> {
  const handler = token ? handlers.get(token) : undefined;
  if (!handler) return "back";
  try {
    return await handler(date);
  } catch {
    return "back";
  }
}
