import { Component, type ErrorInfo, type ReactNode } from "react";
import { isChunkLoadError } from "../lib/errors";
import { t } from "../lib/i18n";

interface Props {
  children: ReactNode;
  /** "page" fills the window (root), "pane" fits inside a panel (list, reading pane, composer, a settings page). */
  variant?: "page" | "pane";
  /** When this value changes (for example the current path), the boundary clears itself and tries again. */
  resetKey?: unknown;
}

interface State {
  error: unknown;
  key: unknown;
}

/**
 * Catches a crash while drawing part of the app and shows a way back instead of a blank
 * window. Wrap each independent pane so one broken message does not take the list and the
 * composer with it.
 */
export class ErrorBoundary extends Component<Props, State> {
  override state: State = { error: null, key: this.props.resetKey };

  static getDerivedStateFromError(error: unknown): Partial<State> {
    return { error };
  }

  static getDerivedStateFromProps(props: Props, state: State): Partial<State> | null {
    if (props.resetKey !== state.key) return { key: props.resetKey, error: null };
    return null;
  }

  override componentDidCatch(error: unknown, info: ErrorInfo): void {
    console.error("Postern: a part of the app crashed", error, info.componentStack);
  }

  override render(): ReactNode {
    const { error } = this.state;
    if (!error) return this.props.children;
    const updated = isChunkLoadError(error);
    return (
      <div className={this.props.variant === "page" ? "crash crash-page" : "crash"} role="alert">
        <p className="crash-title">{updated ? t("Postern was updated") : t("Something went wrong here")}</p>
        <p className="crash-body">
          {updated ? t("Reload to get the new version. Your mail and drafts are safe.") : t("Your mail and drafts are safe. Try again, or reload the app if it keeps happening.")}
        </p>
        <div className="crash-actions">
          {!updated && (
            <button type="button" className="btn" onClick={() => this.setState({ error: null })}>
              {t("Try again")}
            </button>
          )}
          <button type="button" className="btn btn-primary" onClick={() => window.location.reload()}>
            {t("Reload")}
          </button>
        </div>
      </div>
    );
  }
}
