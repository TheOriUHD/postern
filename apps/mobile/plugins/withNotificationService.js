// iOS: a notification service extension that shows new mail as a message from its sender, with
// the sender's picture as the main image and the app icon as the badge (communication
// notifications). The extension's source is the native iOS app's,
// apps/ios/NotificationService/NotificationService.swift; its Info.plist is in plugins/notification-service.
//
// The plugin
//   - copies the extension's files into ios/PosternNotificationService,
//   - adds the extension target to the Xcode project and embeds it in the app,
//   - gives the app the communication-notifications entitlement and declares the intent it uses.
const fs = require("fs");
const path = require("path");
const { withDangerousMod, withEntitlementsPlist, withInfoPlist, withXcodeProject } = require("expo/config-plugins");

const NAME = "PosternNotificationService";
const SOURCES = ["NotificationService.swift"];
const FILES = [...SOURCES, "Info.plist"];

const withFiles = (config) =>
  withDangerousMod(config, [
    "ios",
    (cfg) => {
      const from = path.join(__dirname, "notification-service");
      const swift = path.join(__dirname, "..", "..", "ios", "NotificationService");
      const to = path.join(cfg.modRequest.platformProjectRoot, NAME);
      fs.mkdirSync(to, { recursive: true });
      for (const f of FILES) fs.copyFileSync(path.join(SOURCES.includes(f) ? swift : from, f), path.join(to, f));
      return cfg;
    },
  ]);

const withTarget = (config) =>
  withXcodeProject(config, (cfg) => {
    const proj = cfg.modResults;
    if (proj.pbxTargetByName(NAME)) return cfg;
    const bundleId = `${cfg.ios?.bundleIdentifier ?? "app.postern"}.${NAME}`;

    const group = proj.addPbxGroup(FILES, NAME, NAME);
    const groups = proj.hash.project.objects.PBXGroup;
    for (const key of Object.keys(groups)) {
      const g = groups[key];
      // The project's main group is the one without a name and without a path.
      if (typeof g === "object" && g.name === undefined && g.path === undefined) proj.addToPbxGroup(group.uuid, key);
    }

    // xcode's addTarget expects these sections to exist.
    const objects = proj.hash.project.objects;
    objects.PBXTargetDependency = objects.PBXTargetDependency || {};
    objects.PBXContainerItemProxy = objects.PBXContainerItemProxy || {};

    const target = proj.addTarget(NAME, "app_extension", NAME, bundleId);
    proj.addBuildPhase(SOURCES, "PBXSourcesBuildPhase", "Sources", target.uuid);
    proj.addBuildPhase([], "PBXResourcesBuildPhase", "Resources", target.uuid);
    proj.addBuildPhase([], "PBXFrameworksBuildPhase", "Frameworks", target.uuid);

    const version = cfg.version ?? "1.0.0";
    const build = cfg.ios?.buildNumber ?? "1";
    const configs = proj.pbxXCBuildConfigurationSection();
    for (const key of Object.keys(configs)) {
      const s = configs[key].buildSettings;
      if (!s || s.PRODUCT_NAME !== `"${NAME}"`) continue;
      s.INFOPLIST_FILE = `${NAME}/Info.plist`;
      s.PRODUCT_BUNDLE_IDENTIFIER = `"${bundleId}"`;
      s.IPHONEOS_DEPLOYMENT_TARGET = "16.4";
      s.TARGETED_DEVICE_FAMILY = `"1,2"`;
      s.SWIFT_VERSION = "5.0";
      s.CODE_SIGN_STYLE = "Automatic";
      s.MARKETING_VERSION = version;
      s.CURRENT_PROJECT_VERSION = build;
      s.GENERATE_INFOPLIST_FILE = "NO";
      s.SKIP_INSTALL = "YES";
      if (cfg.ios?.appleTeamId) s.DEVELOPMENT_TEAM = cfg.ios.appleTeamId;
    }
    return cfg;
  });

const withAppSettings = (config) => {
  config = withEntitlementsPlist(config, (cfg) => {
    cfg.modResults["com.apple.developer.usernotifications.communication"] = true;
    return cfg;
  });
  return withInfoPlist(config, (cfg) => {
    const types = new Set(cfg.modResults.NSUserActivityTypes ?? []);
    types.add("INSendMessageIntent");
    cfg.modResults.NSUserActivityTypes = [...types];
    return cfg;
  });
};

module.exports = (config) => withAppSettings(withTarget(withFiles(config)));
