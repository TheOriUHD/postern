import type { NavigateFunction } from "react-router";
import { isServerPath, safeNext, withNext } from "../lib/next";
import type { Session } from "../lib/types";

/** Goes to a portal path, or leaves the single-page app for paths the service answers (OIDC). */
export function go(navigate: NavigateFunction, target: string, replace = true): void {
  if (isServerPath(target)) window.location.assign(target);
  else navigate(target, { replace });
}

/**
 * After signing in: back to `next`. An account that hasn't finished setting up (plan, Hub,
 * encryption password) finishes first when it was headed to the overview or a Hub's sign-in.
 */
export function afterSignIn(navigate: NavigateFunction, session: Session, next: string | null): void {
  const target = safeNext(next, "/");
  if (session.needs.length > 0 && (target === "/" || isServerPath(target))) {
    navigate(withNext("/signup", target === "/" ? null : target), { replace: true });
    return;
  }
  go(navigate, target);
}
