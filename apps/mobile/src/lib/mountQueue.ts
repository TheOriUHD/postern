import { useCallback, useEffect, useRef, useState } from "react";

/**
 * Lets expensive native views (a web view per HTML message) come up one after
 * the other instead of all in the frame a screen opens: each waits for its turn,
 * and hands the turn on when it has drawn (or after a short while, whichever
 * comes first). Turns go in mount order, so the message at the top of a
 * conversation is first.
 */

interface Turn {
  grant: () => void;
  timer?: ReturnType<typeof setTimeout>;
}

/** A view that has not reported back after this long no longer holds up the next one. */
const TURN_TIMEOUT_MS = 350;

const queue: Turn[] = [];
let active: Turn | null = null;

function pump(): void {
  if (active) return;
  const next = queue.shift();
  if (!next) return;
  active = next;
  next.timer = setTimeout(() => finish(next), TURN_TIMEOUT_MS);
  next.grant();
}

function finish(turn: Turn): void {
  if (turn.timer) clearTimeout(turn.timer);
  turn.timer = undefined;
  const at = queue.indexOf(turn);
  if (at >= 0) queue.splice(at, 1);
  if (active === turn) {
    active = null;
    pump();
  }
}

/**
 * `[mayMount, done]`: mount the heavy view once `mayMount` is true and call
 * `done` when it has drawn. The first view in line gets its turn in the same
 * effect pass it mounts in.
 */
export function useMountTurn(): [boolean, () => void] {
  const [granted, setGranted] = useState(false);
  const turn = useRef<Turn | null>(null);

  useEffect(() => {
    const mine: Turn = { grant: () => setGranted(true) };
    turn.current = mine;
    queue.push(mine);
    pump();
    return () => {
      turn.current = null;
      finish(mine);
    };
  }, []);

  const done = useCallback(() => {
    if (turn.current) finish(turn.current);
  }, []);

  return [granted, done];
}
