import { Fragment, type ReactNode } from "react";

/**
 * The Postern+ wordmark: "Postern" in the surrounding title font, the "+" in yellow (#F5C518 on
 * the dark theme, #B38600 on the light one: tokens.css --plus-yellow). Read as "Postern+".
 */
export function PlusWordmark({ size }: { size?: number }) {
  return (
    <span className="plus-wordmark" role="img" aria-label="Postern+" style={size ? { fontSize: size } : undefined}>
      <span aria-hidden>Postern</span>
      <span className="plus-wordmark-plus" aria-hidden>
        +
      </span>
    </span>
  );
}

/** A translated sentence with every "Postern+" in it drawn as the wordmark ("Continue with Postern+"). */
export function withWordmark(text: string, size?: number): ReactNode {
  const parts = text.split("Postern+");
  if (parts.length === 1) return text;
  return parts.map((p, i) => (
    <Fragment key={i}>
      {p}
      {i < parts.length - 1 && <PlusWordmark size={size} />}
    </Fragment>
  ));
}
