import { userMessage } from "@postern/core";
import type { MessageBody } from "@postern/protocol";
import { Stack, useLocalSearchParams } from "expo-router";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { PixelRatio, StyleSheet, View } from "react-native";
import { WebView, type WebViewMessageEvent } from "react-native-webview";

import { useHeld, useOpenLink } from "@/components/MessageBodyView";
import { Button, EmptyState, Spinner } from "@/components/ui";
import { useApiBase, useClient } from "@/data/ClientProvider";
import { useEntity } from "@/data/hooks";
import { absolutizeApiUrls, emailDocument, emailScript, mailAppearance, originOf, textAsHtml } from "@/lib/emailDocument";
import { t } from "@/lib/i18n";
import { fetchImageDataUri, imageReply } from "@/lib/inlineImages";
import { usePalette } from "@/theme/ThemeProvider";

/**
 * One message at full size: the mail keeps its own width (a 600 px newsletter is
 * not shrunk into the conversation) and the page scrolls and pinch-zooms like
 * any web page. Opened from a message's menu or from "Shrunk to fit · View full
 * size" under a message.
 */
export default function MessageViewer() {
  const { id, remote: remoteParam } = useLocalSearchParams<{ id: string; remote?: string }>();
    const client = useClient();
  const apiBase = useApiBase();
  const p = usePalette();
  const message = useEntity("message", id);
  const held = useHeld(message);
  const openLink = useOpenLink(held);
  const remote = held ? "block" : remoteParam === "load" || remoteParam === "block" ? remoteParam : undefined;
  const [body, setBody] = useState<MessageBody | null>(() => client.peekBody(id, remote) ?? null);
  const [error, setError] = useState<unknown>(null);
  const [attempt, setAttempt] = useState(0);
  // `WebView<object>`: the class's default type parameter would turn its props into `never`.
  const web = useRef<WebView<object>>(null);
  const fallbacks = useRef(0);

  useEffect(() => {
    const ctrl = new AbortController();
    client
      .getBody(id, remote, ctrl.signal)
      .then((b) => {
        if (ctrl.signal.aborted) return;
        setError(null);
        setBody(b);
      })
      .catch((err: unknown) => {
        if (!ctrl.signal.aborted) setError(err);
      });
    return () => ctrl.abort();
  }, [client, id, remote, attempt]);

  const dark = p.scheme === "dark";
  const html = body ? (body.html ?? textAsHtml(body.text ?? "")) : null;
  const appearance = useMemo(() => (!html || !body?.html ? "themed" : mailAppearance(html)), [html, body?.html]);
  const themed = appearance === "themed";
  const fontScale = PixelRatio.getFontScale();
  const source = useMemo(() => {
    if (html === null) return null;
    return {
      html: emailDocument({
        html: apiBase ? absolutizeApiUrls(html, apiBase) : html,
        appearance,
        dark,
        textColor: p.text,
        linkColor: p.accent,
        imageOrigin: apiBase ? originOf(apiBase) : null,
        fontScale,
        mode: "full",
      }),
      baseUrl: "about:blank",
    };
  }, [html, apiBase, appearance, dark, p.text, p.accent, fontScale]);
  const script = useMemo(() => emailScript("full", { relight: themed && dark }), [themed, dark]);
  const background = themed ? p.background : "#FFFFFF";

  const onMessage = useCallback(
    (e: WebViewMessageEvent) => {
      let msg: { type?: string; index?: number; src?: string };
      try {
        msg = JSON.parse(e.nativeEvent.data) as typeof msg;
      } catch {
        return;
      }
      if (msg.type !== "image" || typeof msg.index !== "number" || typeof msg.src !== "string") return;
      // Not to be had through the app either: the picture becomes a quiet box.
      const index = msg.index;
      const reply = (uri: string | null) => web.current?.injectJavaScript(imageReply(index, uri));
      if (!apiBase || fallbacks.current >= 40) return reply(null);
      fallbacks.current++;
      void fetchImageDataUri(client, apiBase, msg.src).then(reply);
    },
    [apiBase, client],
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

  return (
    <View style={[styles.fill, { backgroundColor: background }]}>
      <Stack.Screen options={{ title: message?.subject || t("Message"), headerBackButtonDisplayMode: "minimal" }} />
      {source ? (
        <WebView
          ref={web}
          source={source}
          originWhitelist={ORIGINS}
          style={[styles.fill, { backgroundColor: background }]}
          // The injected script needs it on iOS too (see MessageBodyView); the page's own scripts stay
          // off through the server's sanitizer and the CSP (script-src 'none').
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
          allowsLinkPreview
          dataDetectorTypes={DETECT}
          mediaPlaybackRequiresUserAction
          allowsInlineMediaPlayback={false}
          contentInsetAdjustmentBehavior="automatic"
          textInteractionEnabled
          // Android: start zoomed out to the mail's width and allow pinching.
          scalesPageToFit
          setBuiltInZoomControls
          setDisplayZoomControls={false}
          thirdPartyCookiesEnabled={false}
          sharedCookiesEnabled={false}
          cacheEnabled
          accessibilityLabel={t("Message")}
        />
      ) : error ? (
        <View style={styles.center}>
          <EmptyState icon="warning" title={t("Couldn't load this message")} message={userMessage(error, t("Try again."))} action={<Button title={t("Try again")} kind="tinted" onPress={() => setAttempt((a) => a + 1)} />} />
        </View>
      ) : (
        <View style={styles.center}>
          <Spinner />
        </View>
      )}
    </View>
  );
}

const ORIGINS = ["about:blank", "about:srcdoc"];
const DETECT: ("phoneNumber" | "link" | "address" | "calendarEvent" | "trackingNumber" | "flightNumber")[] = ["phoneNumber", "link", "address", "calendarEvent", "trackingNumber", "flightNumber"];

const styles = StyleSheet.create({
  fill: { flex: 1 },
  center: { flex: 1, alignItems: "center", justifyContent: "center" },
});
