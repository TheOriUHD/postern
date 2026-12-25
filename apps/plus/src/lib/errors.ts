import { WrongKeyError } from "@postern/core";
import { ApiError, NetworkError } from "./api";
import { inSeconds } from "./format";
import { t } from "./i18n";

/** What an error code means, in words for a person. Unknown codes fall back to the service's message. */
export function codeText(code: string): string | null {
  switch (code) {
    case "unauthorized":
      return t("Incorrect email or password.");
    case "forbidden":
      return t("You can't do that with this account.");
    case "not_found":
      return t("This page or item doesn't exist anymore.");
    case "conflict":
      return t("This was already done. Reload the page to see the current state.");
    case "gone":
      return t("This link or code has expired. Start again.");
    case "rate_limited":
      return t("Too many tries. Wait a moment and try again.");
    case "csrf":
      return t("The request was blocked for your safety. Reload the page and try again.");
    case "invalid_request":
      return t("Some of the details aren't valid. Check them and try again.");
    case "reauth_required":
      return t("Enter your password to confirm.");
    case "code_invalid":
      return t("That code isn't right.");
    case "beta_code_invalid":
      return t("That access code isn't valid.");
    case "access_code_required":
      return t("Your account came from a family invite. To get your own Hub, delete it and sign up with an access code.");
    case "password_weak":
      return t("Choose a stronger password: at least 10 characters and not a common one.");
    case "email_taken":
      return t("Another account already uses this email address.");
    case "card_declined":
      return t("The card was declined. Try another card.");
    case "insufficient_funds":
      return t("The card has insufficient funds. Try another card.");
    case "card_invalid":
      return t("Check the card number, expiry date and security code.");
    case "too_many_members":
      return t("Postern+ is for one person. Remove the other family members first.");
    case "no_seats_left":
      return t("There's no free place on this Hub. Remove someone or cancel an invite first.");
    case "hub_unavailable":
      return t("Your Hub isn't reachable right now. Try again in a minute.");
    case "locked":
      return t("Your Hub is locked. Unlock it with your encryption password first.");
    case "operator_2fa_required":
      return t("Turn on two-factor authentication to use the operator console.");
    case "turnstile_failed":
      return t("The security check failed. Try again.");
    case "suspended":
      return t("This account is suspended. Write to support@posternmail.app.");
    case "internal":
      return t("Something went wrong on our side. Try again in a minute.");
    default:
      return null;
  }
}

/** Any error, in words for a person (never "Failed to fetch"). */
export function errorText(e: unknown): string {
  if (e instanceof NetworkError) return t("Can't reach Postern+. Check your connection and try again.");
  if (e instanceof WrongKeyError) return t("Incorrect encryption password.");
  if (e instanceof ApiError) {
    if (e.code === "rate_limited" && e.retryAfter !== undefined) return t("Too many tries. Try again {when}.", { when: inSeconds(e.retryAfter) });
    if (e.code === "code_invalid" && typeof e.details?.attemptsLeft === "number") {
      const left = e.details.attemptsLeft;
      return left === 1 ? t("That code isn't right. 1 try left.") : t("That code isn't right. {n} tries left.", { n: left });
    }
    if (e.code === "reauth_required" && e.details?.password) return t("Incorrect password.");
    // Sign-in answers 401 with this; elsewhere a 401 means the session ended.
    if (e.code === "unauthorized" && e.status === 401 && !/passwor[dt]/i.test(e.message)) return t("You're signed out. Sign in again.");
    return codeText(e.code) ?? e.message;
  }
  if (e instanceof Error && e.message) return e.message;
  return t("Something went wrong. Try again.");
}
