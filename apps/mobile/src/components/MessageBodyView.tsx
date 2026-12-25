import { linkHost, parseMailto, userMessage } from "@postern/core";
import type { ID, Message, MessageBody } from "@postern/protocol";
import { useRouter, type Href } from "expo-router";
import * as WebBrowser from "expo-web-browser";
import { memo, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { ActivityIndicator, Linking, PixelRatio, Platform, Pressable, StyleSheet, View, useWindowDimensions } from "react-native";
import Animated from "react-native-reanimated";
import { WebView, type WebViewMessageEvent } from "react-native-webview";

import { useApiBase, useClient } from "@/data/ClientProvider";
import { useSingleton } from "@/data/hooks";
import { absolutizeApiUrls, emailDocument, emailScript, mailAppearance, originOf, textAsHtml } from "@/lib/emailDocument";
import { t } from "@/lib/i18n";
import { confirmDestructive } from "@/lib/sheet";
import { fetchImageDataUri, imageReply } from "@/lib/inlineImages";
import { mailtoParam } from "@/lib/mailtoParam";
import { useMountTurn } from "@/lib/mountQueue";
import { usePalette } from "@/theme/ThemeProvider";
import { MIN_TOUCH, motion, space } from "@/theme/tokens";

import { Icon } from "./Icon";
import { PlainTextBody } from "./PlainTextBody";
import { Button, Text } from "./ui";

/** Plain text up to this length is drawn natively; beyond it a web view lays it out faster. */
const MAX_NATIVE_TEXT = 60_000;
/** Images the app fetches itself per message when the web view could not (see lib/inlineImages). */
const MAX_FALLBACK_IMAGES = 40;
const MAX_HEIGHT = 30_000;

// Last measured height per message (and width / text size / theme): reopening a
// message takes its final size at once instead of growing into it.
const heights = new Map<string, number>();
function rememberHeight(key: string, h: number): void {
  heights.delete(key);
  heights.set(key, h);
  if (heights.size > 300) heights.delete(heights.keys().next().value!);
}

type Remote = "load" | "block" | undefined;

/** The route of the full-size viewer (newer than the generated route types). */
export function messageViewerHref(messageId: ID, remote: Remote): Href {
  return { pathname: "/message/[id]", params: remote ? { id: messageId, remote } : { id: messageId } } as unknown as Href;
}

/**
 * Opens a link from a message: mailto in the composer, web links in the in-app browser.
 * `held` (probably fake mail): a web link asks first and names where it really goes.
 */
export function useOpenLink(held = false): (url: string) => void {
  const router = useRouter();
  return useCallback(
    (url: string) => {
      if (url.startsWith("mailto:")) {
        if (parseMailto(url)) router.push({ pathname: "/compose", params: { mailto: mailtoParam(url) } });
        return;
      }
      if (/^https?:\/\//i.test(url)) {
        const open = () => void WebBrowser.openBrowserAsync(url, { dismissButtonStyle: "close", readerMode: false }).catch(() => Linking.openURL(url).catch(() => undefined));
        if (!held) open();
        else
          confirmDestructive({
            title: t("Check this link"),
            message: t("This link opens {host}. The message is probably not from who it says it is.", { host: linkHost(url) ?? url }),
            confirmLabel: t("Open"),
            onConfirm: open,
          });
        return;
      }
      if (/^(tel|sms|maps|geo|facetime):/i.test(url)) void Linking.openURL(url).catch(() => undefined);
    },
    [router, held],
  );
}

/** Whether links and pictures of this message stay off (marked dangerous, "scamCheck"). */
export function useHeld(message: Message | undefined): boolean {
  const scamCheck = useSingleton("hub")?.capabilities.includes("scamCheck") ?? false;
  return scamCheck && message?.risk === "dangerous";
}

/**
 * One message body.
 *
 * - Text first: whatever is known is shown at once — the body from memory or
 *   from this device's saved copy, otherwise the message's opening lines —
 *   and nothing ever waits for images.
 * - Plain text is drawn with a native text view.
 * - HTML is drawn in a sandboxed web view sized to its content (the server
 *   already sanitized it; the document adds a strict CSP; page JavaScript is
 *   off; every navigation is cancelled and links open in the browser or the
 *   composer). Web views share the default data store and come up one after
 *   the other, so a conversation with several open messages does not start
 *   them all in the frame it opens.
 * - Images are loaded by the web view itself from signed links, progressively.
 *
 * `onBody` and `onLoadFailed` must be stable (state setters, useCallback).
 */
export const MessageBodyView = memo(function MessageBodyView({
  message,
  remote: asked,
  onBody,
  onLoadFailed,
}: {
  message: Message;
  remote?: "load" | "block";
  /** The body that is shown (again whenever a newer copy replaces it). */
  onBody?: (body: MessageBody) => void;
  /** Loading the body for `remote` failed while an earlier body stays on screen. */
  onLoadFailed?: (remote: Remote) => void;
}) {
  const client = useClient();
  const p = usePalette();
  const held = useHeld(message);
  const remote = held ? "block" : asked;
  const openLink = useOpenLink(held);
  const router = useRouter();
  const id = message.id;
  const [body, setBody] = useState<MessageBody | null>(() => client.peekBody(id, remote) ?? null);
  const [error, setError] = useState<unknown>(null);
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    const ctrl = new AbortController();
    let alive = true;
    const show = (b: MessageBody) => {
      if (!alive) return;
      setError(null);
      setBody(b);
      onBody?.(b);
    };
    client
      .getBody(id, remote, ctrl.signal)
      .then(show)
      .catch((err: unknown) => {
        if (!alive || ctrl.signal.aborted) return;
        setError(err);
        onLoadFailed?.(remote);
      });
    // A saved copy was shown first, or the sender's images were just allowed: take the newer one.
    const off = client.subscribeBody(id, remote, show);
    return () => {
      alive = false;
      ctrl.abort();
      off();
    };
  }, [client, id, remote, attempt, onBody, onLoadFailed]);

  const openFull = useCallback(() => router.push(messageViewerHref(id, remote)), [router, id, remote]);

  if (!body) {
    if (error) {
      return (
        <View style={styles.state}>
          <Icon name="warning" size={20} color={p.textSecondary} />
          <Text variant="subhead" tone="secondary" style={styles.center}>
            {userMessage(error, t("This message couldn't be loaded."))}
          </Text>
          <Button title={t("Try again")} kind="plain" onPress={() => setAttempt((a) => a + 1)} />
        </View>
      );
    }
    return <Opening snippet={message.snippet} />;
  }

  if (body.html) return <HtmlBody cacheKey={`${id}:${remote ?? ""}`} html={body.html} text={false} snippet={message.snippet} openLink={openLink} onOpenFull={openFull} />;
  const text = body.text ?? "";
  if (!text.trim()) {
    return (
      <Text variant="subhead" tone="secondary">
        {t("This message has no text.")}
      </Text>
    );
  }
  if (text.length > MAX_NATIVE_TEXT) return <HtmlBody cacheKey={`${id}:text`} html={textAsHtml(text)} text snippet={message.snippet} openLink={openLink} onOpenFull={openFull} />;
  return <PlainTextBody text={text} onOpenLink={openLink} />;
});

/** The opening lines of a message while its body is on the way. */
function Opening({ snippet }: { snippet: string }) {
  const p = usePalette();
  return (
    <View style={styles.opening} accessible accessibilityLabel={snippet ? t("{snippet}. Loading the rest of the message", { snippet }) : t("Loading message")}>
      {snippet ? (
        <Text variant="body" tone="secondary" numberOfLines={4}>
          {snippet}
        </Text>
      ) : null}
      <ActivityIndicator size="small" color={p.textTertiary} style={styles.openingSpinner} />
    </View>
  );
}

const HtmlBody = memo(function HtmlBody({
  cacheKey,
  html,
  text,
  snippet,
  openLink,
  onOpenFull,
}: {
  cacheKey: string;
  html: string;
  /** The document is plain text wrapped for the web view: always themed. */
  text: boolean;
  snippet: string;
  openLink: (url: string) => void;
  onOpenFull: () => void;
}) {
  const client = useClient();
  // The API the client talks to (the mail service on this device, or the Hub): images are served there.
  const apiBase = useApiBase();
  const p = usePalette();
  const { width } = useWindowDimensions();
  const fontScale = PixelRatio.getFontScale();
  const dark = p.scheme === "dark";

  const appearance = useMemo(() => (text ? "themed" : mailAppearance(html)), [html, text]);
  const themed = appearance === "themed";
  const doc = useMemo(
    () =>
      emailDocument({
        html: apiBase ? absolutizeApiUrls(html, apiBase) : html,
        appearance,
        dark,
        textColor: p.text,
        linkColor: p.accent,
        imageOrigin: apiBase ? originOf(apiBase) : null,
        fontScale,
        mode: "inline",
      }),
    [html, apiBase, appearance, dark, p.text, p.accent, fontScale],
  );
  const script = useMemo(() => emailScript("inline", { relight: themed && dark }), [themed, dark]);
  const source = useMemo(() => ({ html: doc, baseUrl: "about:blank" }), [doc]);

  const sizeKey = `${cacheKey}:${Math.round(width)}:${fontScale}:${appearance}`;
  const [height, setHeight] = useState<number | null>(() => heights.get(sizeKey) ?? null);
  const [drawn, setDrawn] = useState(false);
  const [fit, setFit] = useState(1);
  const [mayMount, mounted] = useMountTurn();
  // `WebView<object>`: the class's default type parameter (`undefined`) would turn its props into `never`.
  const web = useRef<WebView<object>>(null);
  const fallbacks = useRef(0);

  const onMessage = useCallback(
    (e: WebViewMessageEvent) => {
      let msg: { type?: string; height?: number; scale?: number; index?: number; src?: string };
      try {
        msg = JSON.parse(e.nativeEvent.data) as typeof msg;
      } catch {
        return;
      }
      if (msg.type === "height" && typeof msg.height === "number" && msg.height > 0) {
        const h = Math.min(Math.max(Math.round(msg.height), 24), MAX_HEIGHT);
        rememberHeight(sizeKey, h);
        setHeight((prev) => (prev !== null && Math.abs(prev - h) <= 1 ? prev : h));
        if (typeof msg.scale === "number") setFit(msg.scale);
        setDrawn(true);
        mounted();
        return;
      }
      if (msg.type === "image" && typeof msg.index === "number" && typeof msg.src === "string") {
        // The web view could not load this image itself: fetch it with the app's own connection.
        // Without it the picture becomes a quiet box instead of a broken-image frame.
        const index = msg.index;
        const reply = (uri: string | null) => web.current?.injectJavaScript(imageReply(index, uri));
        if (!apiBase || fallbacks.current >= MAX_FALLBACK_IMAGES) return reply(null);
        fallbacks.current++;
        void fetchImageDataUri(client, apiBase, msg.src).then(reply);
      }
    },
    [sizeKey, mounted, apiBase, client],
  );

  const onNavigate = useCallback(
    (req: { url: string; isTopFrame?: boolean }) => {
      if (req.url === "about:blank" || req.url.startsWith("about:")) return true;
      if (req.isTopFrame === false) return false;
      openLink(req.url);
      return false;
    },
    [openLink],
  );

  // Themed (plain) mail sits directly on the screen, not on a grey slab; designed mail keeps its white sheet.
  const background = themed ? p.background : "#FFFFFF";

  return (
    <View>
      <View style={[styles.frame, themed ? null : styles.sheet, height !== null ? { height } : styles.unmeasured, { backgroundColor: background }]}>
        {/* Until the page has drawn, the message's opening lines stand in for it. */}
        {!drawn ? (
          <View style={themed ? styles.standIn : styles.standInSheet} importantForAccessibility="no-hide-descendants" accessibilityElementsHidden>
            <Text variant="body" numberOfLines={3} style={{ color: themed ? p.textSecondary : "#6B6F7B" }}>
              {snippet}
            </Text>
          </View>
        ) : null}
        {mayMount ? (
          <Animated.View style={[StyleSheet.absoluteFill, FADE, { opacity: drawn ? 1 : 0 }]}>
            <WebView
              ref={web}
              source={source}
              originWhitelist={ORIGINS}
              style={[styles.web, { backgroundColor: background }]}
              containerStyle={styles.webContainer}
              scrollEnabled={false}
              bounces={false}
              // On for both systems: iOS with JavaScript off still runs the injected script once,
              // but never its listeners or timers, so failed pictures were neither fetched by the
              // app nor replaced, and the height was measured before any picture had loaded. The
              // page's own scripts stay off: the server removes them and the CSP says script-src 'none'.
              javaScriptEnabled
              injectedJavaScript={script}
              injectedJavaScriptForMainFrameOnly
              onMessage={onMessage}
              onShouldStartLoadWithRequest={onNavigate}
              onContentProcessDidTerminate={() => web.current?.reload()}
              setSupportMultipleWindows={false}
              javaScriptCanOpenWindowsAutomatically={false}
              allowFileAccess={false}
              allowFileAccessFromFileURLs={false}
              allowUniversalAccessFromFileURLs={false}
              // Long-press on a link: the system's preview with Open / Copy / Share.
              allowsLinkPreview
              // Phone numbers, addresses, dates and bare links become tappable, like in Mail.
              dataDetectorTypes={DETECT}
              mediaPlaybackRequiresUserAction
              allowsInlineMediaPlayback={false}
              automaticallyAdjustContentInsets={false}
              contentInsetAdjustmentBehavior="never"
              textInteractionEnabled
              overScrollMode="never"
              showsVerticalScrollIndicator={false}
              showsHorizontalScrollIndicator={false}
              thirdPartyCookiesEnabled={false}
              sharedCookiesEnabled={false}
              // One shared data store and cache for all messages (the CSP allows nothing but the
              // app's own image links), instead of a private store per web view.
              cacheEnabled
              accessibilityLabel={t("Message")}
            />
          </Animated.View>
        ) : null}
      </View>
      {fit < 0.9 ? (
        <Pressable onPress={onOpenFull} accessibilityRole="button" accessibilityLabel={t("This message was shrunk to fit. View full size")} style={({ pressed }) => [styles.fitHint, pressed && styles.pressed]}>
          <Icon name="search" size={14} color={p.accent} />
          <Text variant="footnote" tone="accent" weight="600">
            {t("Shrunk to fit · View full size")}
          </Text>
        </Pressable>
      ) : null}
    </View>
  );
});

const ORIGINS = ["about:blank", "about:srcdoc"];
// The page fades in once it has drawn (a Reanimated CSS transition: UI thread, no shared value).
const FADE = { transitionProperty: "opacity", transitionDuration: 160, transitionTimingFunction: motion.easeOutCss } as const;
const DETECT: ("phoneNumber" | "link" | "address" | "calendarEvent" | "trackingNumber" | "flightNumber")[] = ["phoneNumber", "link", "address", "calendarEvent", "trackingNumber", "flightNumber"];

const styles = StyleSheet.create({
  state: { paddingVertical: space.xl, alignItems: "center", gap: space.sm },
  center: { textAlign: "center" },
  pressed: { opacity: 0.5 },
  opening: { gap: space.md, paddingBottom: space.sm },
  openingSpinner: { alignSelf: "flex-start" },
  frame: { overflow: "hidden" },
  // Designed mail on its own light sheet runs to the screen edges (the message has a 16 pt margin).
  sheet: { marginHorizontal: -space.lg },
  unmeasured: { minHeight: 72 },
  standIn: { paddingTop: 2 },
  standInSheet: { paddingVertical: space.md, paddingHorizontal: space.lg },
  // 0.99: an Android WebView inside a scroll view can crash at full opacity on some devices.
  web: { flex: 1, opacity: Platform.OS === "android" ? 0.99 : 1 },
  webContainer: { flex: 1 },
  fitHint: { flexDirection: "row", alignItems: "center", gap: 6, alignSelf: "flex-start", minHeight: MIN_TOUCH, paddingRight: space.md },
});
