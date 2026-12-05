import { useSession } from "@/data/ClientProvider";

import { localOwner } from "./localDrafts";

/**
 * Who the copies of unsent messages on this iPhone belong to: the signed-in person, on
 * the copy of the mail the app is showing (draft ids differ between the copy on this
 * device and the Hub's). Another person signing in on this phone never sees them.
 */
export function useDraftOwner(): { owner: string; userId: string } {
  const { state } = useSession();
  if (state.status !== "signedIn") return { owner: localOwner("signedOut", "none"), userId: "signedOut" };
  const userId = state.session.mode === "hub" ? state.session.userId : "demo";
  return { owner: localOwner(userId, state.route?.mode ?? "demo"), userId };
}
