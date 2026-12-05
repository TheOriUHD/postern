/**
 * Where people get the Postern apps. One place to change when the store listings go live.
 *
 * Until then every entry points at the project's download page (the latest release), which
 * lists the desktop installers and the TestFlight / Play links. Replace an entry with its store
 * address (App Store, Google Play) once the listing exists.
 */
export const DOWNLOADS_PAGE = "https://github.com/TheOriUHD/postern/releases/latest";

export interface AppLink {
  id: "ios" | "android" | "mac" | "windows" | "linux";
  label: string;
  url: string;
}

export const APP_LINKS: readonly AppLink[] = [
  { id: "ios", label: "iPhone", url: DOWNLOADS_PAGE },
  { id: "android", label: "Android", url: DOWNLOADS_PAGE },
  { id: "mac", label: "Mac", url: DOWNLOADS_PAGE },
  { id: "windows", label: "Windows", url: DOWNLOADS_PAGE },
  { id: "linux", label: "Linux", url: DOWNLOADS_PAGE },
];
