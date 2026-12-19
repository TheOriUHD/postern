import { ActionSheetIOS, Platform } from "react-native";

import { t } from "@/lib/i18n";

export interface SheetOption {
  label: string;
  onPress: () => void;
  destructive?: boolean;
  disabled?: boolean;
}

/**
 * A system action sheet: the native way to choose between a few actions or to
 * confirm a destructive one (instead of a centre-screen alert with a row of
 * buttons). Android has no equivalent in React Native core (and an alert shows
 * at most three buttons): there the app's own bottom sheet (ActionSheetHost,
 * mounted at the root) shows every option.
 */
export function actionSheet(opts: { title?: string; message?: string; options: SheetOption[]; cancelLabel?: string; tintColor?: string }): void {
  const options = opts.options;
  const cancel = opts.cancelLabel ?? t("Cancel");
  if (Platform.OS === "ios") {
    const destructive: number[] = [];
    const disabled: number[] = [];
    options.forEach((o, i) => {
      if (o.destructive) destructive.push(i);
      if (o.disabled) disabled.push(i);
    });
    ActionSheetIOS.showActionSheetWithOptions(
      {
        title: opts.title,
        message: opts.message,
        options: [...options.map((o) => o.label), cancel],
        cancelButtonIndex: options.length,
        destructiveButtonIndex: destructive,
        disabledButtonIndices: disabled,
        tintColor: opts.tintColor,
      },
      (index) => {
        options[index]?.onPress();
      },
    );
    return;
  }
  androidSheet = { title: opts.title, message: opts.message, options, cancelLabel: cancel };
  emit();
}

// ───────────────────────────────────── Android: the sheet on screen (ActionSheetHost) ──

export interface AndroidSheet {
  title?: string;
  message?: string;
  options: SheetOption[];
  cancelLabel: string;
}

let androidSheet: AndroidSheet | null = null;
const listeners = new Set<() => void>();
const emit = () => {
  for (const l of [...listeners]) l();
};

export function subscribeAndroidSheet(cb: () => void): () => void {
  listeners.add(cb);
  return () => {
    listeners.delete(cb);
  };
}

export const getAndroidSheet = (): AndroidSheet | null => androidSheet;

export function closeAndroidSheet(): void {
  if (!androidSheet) return;
  androidSheet = null;
  emit();
}

/** Confirm one destructive action. */
export function confirmDestructive(opts: { title: string; message?: string; confirmLabel: string; onConfirm: () => void }): void {
  actionSheet({ title: opts.title, message: opts.message, options: [{ label: opts.confirmLabel, destructive: true, onPress: opts.onConfirm }] });
}
