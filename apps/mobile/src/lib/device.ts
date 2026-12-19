import type { ClientKind } from "@postern/protocol";
import * as Device from "expo-device";
import { Platform } from "react-native";

import { t, tc } from "@/lib/i18n";

export const CLIENT_KIND: ClientKind = Platform.OS === "android" ? "android" : "ios";

/** "Alex's iPhone" when the OS shares it, otherwise "iPhone 17 Pro" / "Pixel 9". */
export function deviceName(): string {
  const name = Device.deviceName?.trim();
  if (name) return name;
  const model = Device.modelName?.trim();
  if (model) return model;
  return Platform.OS === "android" ? "Android phone" : "iPhone";
}

/** What to call this device in a sentence: "iPhone", "iPad", "phone" or "tablet". */
export function deviceNoun(): string {
  const tablet = Device.deviceType === Device.DeviceType.TABLET;
  if (Platform.OS === "ios") return tablet ? "iPad" : "iPhone";
  return tablet ? tc("device noun", "tablet") : tc("device noun", "phone");
}

/** A kind of client in words ("ios" → "iPhone or iPad"), for device lists and sign-in requests. */
export function clientLabel(kind: ClientKind | string | undefined): string {
  switch (kind) {
    case "ios":
      return t("iPhone or iPad");
    case "android":
      return t("Android device");
    case "web":
      return t("Web browser");
    case "desktop":
      return t("Desktop app");
    case "watchos":
      return "Apple Watch";
    default:
      return t("Device");
  }
}
