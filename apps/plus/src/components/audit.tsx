import { dateTime } from "../lib/format";
import { t } from "../lib/i18n";
import type { AuditEntry } from "../lib/types";

export function auditLabel(action: string): string {
  switch (action) {
    case "signup":
      return t("Account created");
    case "signin":
      return t("Signed in");
    case "signin_failed":
      return t("Failed sign-in");
    case "signout":
      return t("Signed out");
    case "password_changed":
      return t("Password changed");
    case "password_reset":
      return t("Password reset");
    case "email_changed":
      return t("Email address changed");
    case "totp_enabled":
      return t("Two-factor authentication turned on");
    case "totp_disabled":
      return t("Two-factor authentication turned off");
    case "recovery_codes":
      return t("New recovery codes");
    case "passkey_added":
      return t("Passkey added");
    case "passkey_removed":
      return t("Passkey removed");
    case "sessions_revoked":
      return t("Signed out everywhere");
    case "plan_changed":
      return t("Plan changed");
    case "subscription_canceled":
      return t("Plan cancelled");
    case "subscription_resumed":
      return t("Plan resumed");
    case "payment_method_updated":
      return t("Payment method updated");
    case "family_invited":
      return t("Family invite sent");
    case "family_joined":
      return t("Joined a family plan");
    case "family_left":
      return t("Left a family plan");
    case "family_removed":
      return t("Removed from a family plan");
    case "export_requested":
      return t("Data export requested");
    case "deletion_requested":
      return t("Account deletion requested");
    case "encryption_set":
      return t("Encryption password set");
    case "encryption_password_changed":
      return t("Encryption password changed");
    case "encryption_recovered":
      return t("Encryption password reset with the recovery key");
    case "suspended":
      return t("Account suspended");
    case "resumed":
      return t("Account resumed");
    default:
      return action.replace(/_/g, " ");
  }
}

export function AuditList({ entries, showAccount }: { entries: AuditEntry[]; showAccount?: boolean }) {
  if (!entries.length) return <p className="muted">{t("Nothing yet.")}</p>;
  return (
    <ul className="list audit">
      {entries.map((e, i) => (
        <li key={`${e.at}-${i}`} className={e.action === "signin_failed" ? "list-row is-warn" : "list-row"}>
          <div className="list-main">
            <span className="list-title">{auditLabel(e.action)}</span>
            <span className="list-sub">
              <time dateTime={e.at}>{dateTime(e.at)}</time>
              {showAccount && e.accountEmail ? ` · ${e.accountEmail}` : ""}
              {e.ip ? ` · ${e.ip}` : ""}
              {e.actor && e.actor !== "self" ? ` · ${t("by {actor}", { actor: e.actor })}` : ""}
              {e.detail ? ` · ${e.detail}` : ""}
            </span>
          </div>
        </li>
      ))}
    </ul>
  );
}
