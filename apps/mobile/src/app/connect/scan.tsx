import { CameraView, useCameraPermissions, type BarcodeScanningResult } from "expo-camera";
import { useRouter } from "expo-router";
import { useRef, useState } from "react";
import { Linking, Pressable, StyleSheet, View } from "react-native";
import { KeyboardAwareScrollView } from "react-native-keyboard-controller";
import { useSafeAreaInsets } from "react-native-safe-area-context";

import { Icon } from "@/components/Icon";
import { Button, Field, Text } from "@/components/ui";
import { CONNECT_DEVICE_PATH } from "@/lib/copy";
import { haptic } from "@/lib/haptics";
import { t } from "@/lib/i18n";
import { keyboardScroll } from "@/lib/keyboardScroll";
import { normalizeHubUrl, noteTypedPairing, parsePairingUrl } from "@/lib/session";
import { usePalette } from "@/theme/ThemeProvider";
import { MIN_TOUCH, space } from "@/theme/tokens";

const WHITE = "#FFFFFF";
const HINT = t("On a device that is already signed in, or in your Hub's web app, open {path}.", { path: CONNECT_DEVICE_PATH });

export default function ScanPairingCode() {
  const router = useRouter();
  const insets = useSafeAreaInsets();
  const p = usePalette();
  const [permission, requestPermission] = useCameraPermissions();
  const [hint, setHint] = useState<string | null>(null);
  const [torch, setTorch] = useState(false);
  // No camera, a dark room, a cracked lens: the code next to the QR code can be typed instead.
  const [typing, setTyping] = useState(false);
  const [hubInput, setHubInput] = useState("");
  const [codeInput, setCodeInput] = useState("");
  const [formError, setFormError] = useState<string | null>(null);
  const handled = useRef(false);

  const onScanned = (result: BarcodeScanningResult) => {
    if (handled.current) return;
    const pairing = parsePairingUrl(result.data);
    if (!pairing) {
      setHint(t("That QR code isn't from Postern. Scan the one shown under Connect a device."));
      return;
    }
    handled.current = true;
    haptic.success();
    router.replace({ pathname: "/connect/pairing", params: { hub: pairing.hub, code: pairing.code, ...(pairing.edge ? { edge: pairing.edge } : {}) } });
  };

  const submitTyped = () => {
    // The other device also shows a link that can be pasted whole.
    const pasted = parsePairingUrl(hubInput.trim());
    const hub = pasted?.hub ?? normalizeHubUrl(hubInput);
    const code = pasted?.code ?? codeInput.trim();
    if (!hub) {
      setFormError(t("Enter your Hub's address, for example mail.example.com."));
      return;
    }
    if (!code) {
      setFormError(t("Enter the code shown next to the QR code."));
      return;
    }
    haptic.success();
    // Typed here by the user: the pairing screen doesn't ask again which Hub this is. A pasted
    // link came from somewhere else and is confirmed there like a scanned code.
    if (!pasted) noteTypedPairing(hub, code);
    router.replace({ pathname: "/connect/pairing", params: { hub, code, ...(pasted?.edge ? { edge: pasted.edge } : {}) } });
  };

  const close = (
    <Pressable
      onPress={() => router.back()}
      accessibilityRole="button"
      accessibilityLabel={t("Close")}
      style={({ pressed }) => [styles.round, styles.close, { top: insets.top + space.sm }, pressed && styles.pressed]}
    >
      <Icon name="close" size={18} color={WHITE} weight="semibold" fixed />
    </Pressable>
  );

  if (typing) {
    return (
      <View style={[styles.fill, { backgroundColor: p.groupedBackground }]}>
        <KeyboardAwareScrollView
          {...keyboardScroll}
          contentContainerStyle={[styles.form, { paddingTop: insets.top + 64, paddingBottom: insets.bottom + space.xxl }]}
          keyboardShouldPersistTaps="handled"
          keyboardDismissMode="interactive"
          bottomOffset={24}
        >
          <Text variant="title2" accessibilityRole="header">
            {t("Enter the code")}
          </Text>
          <Text variant="body" tone="secondary">
            {t("On a device that is already signed in, or in your Hub's web app, open {path}. The code is shown next to the QR code.", { path: CONNECT_DEVICE_PATH })}
          </Text>
          <Field
            label={t("Hub address")}
            value={hubInput}
            onChangeText={(text) => {
              setHubInput(text);
              setFormError(null);
            }}
            placeholder="mail.example.com"
            autoCapitalize="none"
            autoCorrect={false}
            keyboardType="url"
            textContentType="URL"
            returnKeyType="next"
            autoFocus
          />
          <Field
            label={t("Code")}
            value={codeInput}
            onChangeText={(text) => {
              setCodeInput(text);
              setFormError(null);
            }}
            autoCapitalize="characters"
            autoCorrect={false}
            returnKeyType="go"
            onSubmitEditing={submitTyped}
            error={formError}
          />
          <Button title={t("Continue")} onPress={submitTyped} disabled={!hubInput.trim()} />
          <Button title={t("Scan the QR code instead")} kind="plain" icon="qr" onPress={() => setTyping(false)} />
        </KeyboardAwareScrollView>
        <Pressable
          onPress={() => router.back()}
          accessibilityRole="button"
          accessibilityLabel={t("Close")}
          style={({ pressed }) => [styles.round, styles.close, { top: insets.top + space.sm, backgroundColor: p.fill }, pressed && styles.pressed]}
        >
          <Icon name="close" size={18} color={p.text} weight="semibold" fixed />
        </Pressable>
      </View>
    );
  }

  const typeInstead = <Button title={t("Enter the code instead")} kind="plain" icon="keyboard" onPress={() => setTyping(true)} />;

  if (!permission) return <View style={styles.fill}>{close}</View>;

  if (!permission.granted) {
    return (
      <View style={[styles.fill, styles.permission]}>
        {close}
        <Icon name="qr" size={56} color={WHITE} />
        <Text variant="title2" style={styles.white} accessibilityRole="header">
          {t("Camera access")}
        </Text>
        <Text variant="body" style={[styles.white, styles.center, styles.soft]}>
          {t("Postern uses the camera only to read the QR code that connects this device.")}
        </Text>
        {permission.canAskAgain ? (
          <Button title={t("Allow camera")} onPress={requestPermission} style={styles.wide} />
        ) : (
          <Button title={t("Open Settings")} onPress={() => Linking.openSettings()} style={styles.wide} />
        )}
        {typeInstead}
      </View>
    );
  }

  return (
    <View style={styles.fill}>
      <CameraView
        style={StyleSheet.absoluteFill}
        facing="back"
        enableTorch={torch}
        barcodeScannerSettings={{ barcodeTypes: ["qr"] }}
        onBarcodeScanned={onScanned}
        accessibilityLabel={t("Camera viewfinder")}
      />
      <View style={styles.overlay} pointerEvents="none">
        <View style={styles.frame} />
      </View>
      {close}
      <Pressable
        onPress={() => {
          haptic.selection();
          setTorch((on) => !on);
        }}
        accessibilityRole="switch"
        accessibilityLabel={t("Flashlight")}
        accessibilityState={{ checked: torch }}
        style={({ pressed }) => [styles.round, styles.torch, { top: insets.top + space.sm }, torch && styles.torchOn, pressed && styles.pressed]}
      >
        <Icon name={torch ? "torch" : "torchOff"} size={18} color={torch ? "#111111" : WHITE} fixed />
      </Pressable>
      <View style={[styles.caption, { paddingBottom: insets.bottom + space.xl }]}>
        <Text variant="headline" style={[styles.white, styles.center]}>
          {t("Scan the QR code")}
        </Text>
        <Text variant="subhead" style={[styles.white, styles.center, styles.soft]} accessibilityLiveRegion="polite">
          {hint ?? HINT}
        </Text>
        {typeInstead}
      </View>
    </View>
  );
}

const styles = StyleSheet.create({
  fill: { flex: 1, backgroundColor: "#000" },
  permission: { alignItems: "center", justifyContent: "center", padding: 32, gap: 14 },
  form: { paddingHorizontal: space.xl, gap: space.lg, maxWidth: 560, width: "100%", alignSelf: "center" },
  white: { color: WHITE },
  soft: { opacity: 0.85 },
  center: { textAlign: "center" },
  wide: { alignSelf: "stretch", marginTop: space.md },
  overlay: { position: "absolute", top: 0, left: 0, right: 0, bottom: 0, alignItems: "center", justifyContent: "center" },
  frame: { width: 250, height: 250, borderRadius: 28, borderWidth: 3, borderColor: "rgba(255,255,255,0.9)" },
  round: { position: "absolute", width: MIN_TOUCH, height: MIN_TOUCH, borderRadius: MIN_TOUCH / 2, backgroundColor: "rgba(0,0,0,0.5)", alignItems: "center", justifyContent: "center" },
  close: { right: space.lg },
  torch: { left: space.lg },
  torchOn: { backgroundColor: WHITE },
  pressed: { opacity: 0.6 },
  caption: { position: "absolute", left: 0, right: 0, bottom: 0, paddingHorizontal: 32, gap: 6 },
});
