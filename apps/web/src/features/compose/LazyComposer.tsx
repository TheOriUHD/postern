import { Component, lazy, Suspense, type ComponentType, type ErrorInfo, type ReactNode } from "react";
import { Spinner } from "../../components/ui";
import { isChunkLoadError } from "../../lib/errors";
import { t } from "../../lib/i18n";
import { startComposeRecovery } from "./recovery";
import { flushAllCompose, type ComposeWindow } from "./store";

// Unsaved messages this browser kept (reload, crash, failed save) open again once someone is signed in.
startComposeRecovery();

type ComposerProps = { win: ComposeWindow; inline?: boolean };

// The rich-text editor (TipTap/ProseMirror) is the heaviest dependency; load it on first compose.
const load = () => import("./Composer").then((m) => ({ default: m.ComposerView as ComponentType<ComposerProps> }));
let Composer = lazy(load);

const shell = (props: ComposerProps, extra: string) => `composer ${props.inline ? "composer-inline" : props.win.full ? "composer-full" : "composer-float"} ${extra}`;

interface BoundaryState {
  error: unknown;
}

/**
 * A crash while drawing the composer, or its code failing to load, must not blank the app or
 * cost the text: the message lives in its session (see session.ts), so "Try again" simply draws
 * the window anew.
 */
class ComposerBoundary extends Component<ComposerProps & { children: ReactNode }, BoundaryState> {
  override state: BoundaryState = { error: null };

  static getDerivedStateFromError(error: unknown): BoundaryState {
    return { error };
  }

  override componentDidCatch(error: unknown, info: ErrorInfo): void {
    console.error("Postern: the composer crashed", error, info.componentStack);
    // Whatever is unsaved goes to the server and into this browser's copy right away.
    flushAllCompose();
  }

  private retry = () => {
    // A failed download stays failed inside React.lazy: ask for the code again.
    if (isChunkLoadError(this.state.error)) Composer = lazy(load);
    this.setState({ error: null });
  };

  override render(): ReactNode {
    const { error } = this.state;
    if (!error) return this.props.children;
    const updated = isChunkLoadError(error);
    return (
      <div className={shell(this.props, "composer-crash")} role="alert">
        <p className="composer-crash-title">{updated ? t("The editor could not be loaded") : t("This message window ran into a problem")}</p>
        <p className="composer-crash-body">{updated ? t("Postern may have been updated. Try again, or reload. What you wrote is safe.") : t("What you wrote is safe. Try again to carry on where you were.")}</p>
        <div className="composer-crash-actions">
          <button type="button" className="btn btn-primary" onClick={this.retry}>
            {t("Try again")}
          </button>
          <button type="button" className="btn" onClick={() => window.location.reload()}>
            {t("Reload")}
          </button>
        </div>
      </div>
    );
  }
}

export function ComposerView(props: ComposerProps) {
  const Lazy = Composer;
  return (
    <ComposerBoundary {...props}>
      <Suspense
        fallback={
          <div className={shell(props, "is-loading")}>
            <Spinner label={t("Opening the editor")} />
          </div>
        }
      >
        <Lazy {...props} />
      </Suspense>
    </ComposerBoundary>
  );
}

/** Warm the editor chunk (e.g. on idle) so the first compose opens instantly. */
export function preloadComposer(): void {
  void load().catch(() => undefined);
}
