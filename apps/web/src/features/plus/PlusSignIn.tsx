import { t } from "../../lib/i18n";
import { withWordmark } from "./PlusWordmark";

/**
 * "Continue with Postern+" and the line under it. What it does is up to the page (the sign-in
 * page of a Postern+ Hub starts its single sign-on through the portal, see plusLoginAction).
 */
export function PlusSignInButton({ onClick, disabled }: { onClick: () => void; disabled?: boolean }) {
  return (
    <div className="plus-signin">
      <button type="button" className="btn btn-lg btn-block" onClick={onClick} disabled={disabled} aria-describedby="plus-signin-sub">
        {withWordmark(t("Continue with Postern+"))}
      </button>
      <p className="plus-signin-sub" id="plus-signin-sub">
        {t("We host your Hub. Sign in with your browser.")}
      </p>
    </div>
  );
}
