// Zero-access pushes on Android (docs/dev/ZERO-ACCESS.md): modules/device-keys declares its own
// FCM service (PosternMessagingService), which opens sealed previews and handles "unlock"
// wake-ups before handing each message on to expo-notifications. Two services for
// com.google.firebase.MESSAGING_EVENT would leave the choice to Android, so expo-notifications'
// own service is taken out of the app's manifest.
const { AndroidConfig, withAndroidManifest } = require("expo/config-plugins");

const EXPO_SERVICE = "expo.modules.notifications.service.ExpoFirebaseMessagingService";

function withDeviceKeys(config) {
  return withAndroidManifest(config, (cfg) => {
    const manifest = AndroidConfig.Manifest.ensureToolsAvailable(cfg.modResults);
    const app = AndroidConfig.Manifest.getMainApplicationOrThrow(manifest);
    app.service = (app.service ?? []).filter((s) => s.$["android:name"] !== EXPO_SERVICE);
    app.service.push({ $: { "android:name": EXPO_SERVICE, "tools:node": "remove" } });
    return cfg;
  });
}

module.exports = withDeviceKeys;
