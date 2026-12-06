// iOS: Postern on Apple Watch (apps/watch), built and shipped inside the iPhone app.
//
// The plugin
//   - copies the watch app's sources from apps/watch into ios/PosternWatch (App, Widgets and the
//     shared PosternWatchKit sources, compiled straight into both watch targets),
//   - adds two watchOS targets to the Xcode project: the watch app (a single-target watchOS app,
//     bundle id <ios.bundleIdentifier>.watchkitapp) and its Smart Stack / complication widget
//     extension (…watchkitapp.widgets), embedded in the watch app,
//   - embeds the watch app in the iPhone app ("Embed Watch Content", …/Watch),
//   - declares the Handoff activity the watch hands to the phone ("Open on iPhone").
//
// The Xcode objects are written into the project hash directly rather than through the `xcode`
// package's file helpers: those find files by path, and several targets here have an "Info.plist"
// (as does the notification service extension), which they would mix up.
//
// apps/watch/project.yml builds the same sources on their own (simulator work, screenshots); keep
// the build settings below in step with it.
const fs = require("fs");
const path = require("path");
const { withDangerousMod, withInfoPlist, withXcodeProject } = require("expo/config-plugins");

const DIR = "PosternWatch";
const APP = "PosternWatch";
const WIDGETS = "PosternWatchWidgets";
const SOURCE_ROOT = path.resolve(__dirname, "..", "..", "watch");
const HANDOFF_ACTIVITY = "app.postern.conversation";
const WATCHOS = "11.0";

/** Files under `dir` (relative to it), sorted; `.DS_Store` and build output left out. */
function walk(dir, rel = "") {
  const out = [];
  for (const name of fs.readdirSync(path.join(dir, rel)).sort()) {
    if (name.startsWith(".")) continue;
    const r = rel ? `${rel}/${name}` : name;
    if (fs.statSync(path.join(dir, r)).isDirectory()) {
      // An asset catalog is one item for Xcode.
      if (name.endsWith(".xcassets")) out.push(r);
      else out.push(...walk(dir, r));
    } else out.push(r);
  }
  return out;
}

/** What goes into ios/PosternWatch: [from (absolute), to (relative to ios/PosternWatch)]. */
function sourceFiles() {
  const pairs = [];
  for (const top of ["App", "Widgets"]) {
    const base = path.join(SOURCE_ROOT, top);
    for (const f of walk(base)) pairs.push([path.join(base, f), `${top}/${f}`]);
  }
  const kit = path.join(SOURCE_ROOT, "PosternWatchKit", "Sources", "PosternWatchKit");
  for (const f of walk(kit)) pairs.push([path.join(kit, f), `Kit/${f}`]);
  return pairs;
}

function copyTree(from, to) {
  if (fs.statSync(from).isDirectory()) {
    fs.mkdirSync(to, { recursive: true });
    for (const name of fs.readdirSync(from)) if (!name.startsWith(".")) copyTree(path.join(from, name), path.join(to, name));
  } else {
    fs.mkdirSync(path.dirname(to), { recursive: true });
    fs.copyFileSync(from, to);
  }
}

const withFiles = (config) =>
  withDangerousMod(config, [
    "ios",
    (cfg) => {
      if (!fs.existsSync(SOURCE_ROOT)) throw new Error(`withWatchApp: ${SOURCE_ROOT} not found (the watch app's sources).`);
      const to = path.join(cfg.modRequest.platformProjectRoot, DIR);
      fs.rmSync(to, { recursive: true, force: true });
      for (const [from, rel] of sourceFiles()) copyTree(from, path.join(to, rel));
      return cfg;
    },
  ]);

function fileType(p) {
  if (p.endsWith(".swift")) return "sourcecode.swift";
  if (p.endsWith(".xcassets")) return "folder.assetcatalog";
  if (p.endsWith(".entitlements")) return "text.plist.entitlements";
  if (p.endsWith(".plist")) return "text.plist.xml";
  return "file";
}

const q = (s) => (/^[A-Za-z0-9_./$]+$/.test(s) ? s : JSON.stringify(s));

const withTargets = (config) =>
  withXcodeProject(config, (cfg) => {
    const proj = cfg.modResults;
    const objects = proj.hash.project.objects;
    const section = (name) => (objects[name] = objects[name] || {});
    const add = (sec, obj, comment) => {
      const id = proj.generateUuid();
      section(sec)[id] = obj;
      section(sec)[`${id}_comment`] = comment;
      return id;
    };

    const nativeTargets = section("PBXNativeTarget");
    if (Object.values(nativeTargets).some((t) => typeof t === "object" && t.name === APP)) return cfg;

    const projectId = proj.hash.project.rootObject;
    const project = objects.PBXProject[projectId];
    const mainTargetId = project.targets.map((t) => t.value).find((id) => nativeTargets[id]?.productType === '"com.apple.product-type.application"');
    if (!mainTargetId) throw new Error("withWatchApp: the iPhone app target was not found.");
    const mainTarget = nativeTargets[mainTargetId];

    const bundleId = cfg.ios?.bundleIdentifier ?? "app.postern";
    const appBundleId = `${bundleId}.watchkitapp`;
    const version = cfg.version ?? "1.0.0";
    const build = cfg.ios?.buildNumber ?? "1";
    const team = cfg.ios?.appleTeamId;

    // Files: one group "PosternWatch" (path PosternWatch) holding every file by its path below it.
    const files = sourceFiles().map(([, rel]) => rel);
    const refs = {};
    for (const rel of files) {
      refs[rel] = add("PBXFileReference", { isa: "PBXFileReference", lastKnownFileType: fileType(rel), name: q(path.basename(rel)), path: q(rel), sourceTree: '"<group>"' }, path.basename(rel));
    }
    const group = add(
      "PBXGroup",
      { isa: "PBXGroup", children: files.map((rel) => ({ value: refs[rel], comment: path.basename(rel) })), path: DIR, sourceTree: '"<group>"' },
      DIR,
    );
    objects.PBXGroup[project.mainGroup].children.push({ value: group, comment: DIR });

    const product = (name, ext, type) =>
      add("PBXFileReference", { isa: "PBXFileReference", explicitFileType: type, includeInIndex: 0, path: `${name}.${ext}`, sourceTree: "BUILT_PRODUCTS_DIR" }, `${name}.${ext}`);
    const appProduct = product(APP, "app", "wrapper.application");
    const widgetsProduct = product(WIDGETS, "appex", '"wrapper.app-extension"');
    const productsGroup = project.productRefGroup;
    objects.PBXGroup[productsGroup].children.push({ value: appProduct, comment: `${APP}.app` }, { value: widgetsProduct, comment: `${WIDGETS}.appex` });

    const buildFile = (ref, name, phase, settings) =>
      add("PBXBuildFile", { isa: "PBXBuildFile", fileRef: ref, fileRef_comment: name, ...(settings ? { settings } : {}) }, `${name} in ${phase}`);
    const phase = (isa, name, items, extra = {}) =>
      add(isa, { isa, buildActionMask: 2147483647, files: items, runOnlyForDeploymentPostprocessing: 0, ...extra }, name);
    const sources = (rels) => rels.map((rel) => ({ value: buildFile(refs[rel], path.basename(rel), "Sources"), comment: `${path.basename(rel)} in Sources` }));
    const resources = (rels) => rels.map((rel) => ({ value: buildFile(refs[rel], path.basename(rel), "Resources"), comment: `${path.basename(rel)} in Resources` }));

    const swift = (prefix) => files.filter((f) => f.endsWith(".swift") && (f.startsWith(prefix) || f.startsWith("Kit/")));
    const assets = (prefix) => files.filter((f) => f.startsWith(prefix) && f.endsWith(".xcassets"));

    const settings = (extra) => ({
      CODE_SIGN_STYLE: "Automatic",
      CURRENT_PROJECT_VERSION: q(build),
      MARKETING_VERSION: q(version),
      GENERATE_INFOPLIST_FILE: "NO",
      SDKROOT: "watchos",
      SUPPORTED_PLATFORMS: '"watchos watchsimulator"',
      TARGETED_DEVICE_FAMILY: "4",
      WATCHOS_DEPLOYMENT_TARGET: WATCHOS,
      SWIFT_VERSION: "6.0",
      SWIFT_STRICT_CONCURRENCY: "complete",
      SWIFT_EMIT_LOC_STRINGS: "YES",
      SKIP_INSTALL: "YES",
      DEAD_CODE_STRIPPING: "YES",
      POSTERN_COMPANION_BUNDLE_ID: q(bundleId),
      ...(team ? { DEVELOPMENT_TEAM: team } : {}),
      ...extra,
    });
    const configList = (name, base) => {
      const debug = add(
        "XCBuildConfiguration",
        {
          isa: "XCBuildConfiguration",
          buildSettings: { ...base, SWIFT_ACTIVE_COMPILATION_CONDITIONS: '"DEBUG $(inherited)"', SWIFT_OPTIMIZATION_LEVEL: '"-Onone"', DEBUG_INFORMATION_FORMAT: "dwarf" },
          name: "Debug",
        },
        "Debug",
      );
      const release = add(
        "XCBuildConfiguration",
        {
          isa: "XCBuildConfiguration",
          buildSettings: { ...base, SWIFT_COMPILATION_MODE: "wholemodule", SWIFT_OPTIMIZATION_LEVEL: '"-O"', DEBUG_INFORMATION_FORMAT: '"dwarf-with-dsym"' },
          name: "Release",
        },
        "Release",
      );
      return add(
        "XCConfigurationList",
        {
          isa: "XCConfigurationList",
          buildConfigurations: [
            { value: debug, comment: "Debug" },
            { value: release, comment: "Release" },
          ],
          defaultConfigurationIsVisible: 0,
          defaultConfigurationName: "Release",
        },
        `Build configuration list for PBXNativeTarget "${name}"`,
      );
    };
    const dependency = (targetId, name) => {
      const proxy = add(
        "PBXContainerItemProxy",
        { isa: "PBXContainerItemProxy", containerPortal: projectId, containerPortal_comment: "Project object", proxyType: 1, remoteGlobalIDString: targetId, remoteInfo: name },
        "PBXContainerItemProxy",
      );
      return { value: add("PBXTargetDependency", { isa: "PBXTargetDependency", target: targetId, target_comment: name, targetProxy: proxy, targetProxy_comment: "PBXContainerItemProxy" }, "PBXTargetDependency"), comment: "PBXTargetDependency" };
    };
    const target = (name, productRef, productType, phases, deps, list) =>
      add(
        "PBXNativeTarget",
        {
          isa: "PBXNativeTarget",
          buildConfigurationList: list,
          buildConfigurationList_comment: `Build configuration list for PBXNativeTarget "${name}"`,
          buildPhases: phases,
          buildRules: [],
          dependencies: deps,
          name,
          productName: name,
          productReference: productRef,
          productReference_comment: name,
          productType,
        },
        name,
      );

    // The widget extension: Smart Stack widget and complications.
    const widgetsTarget = target(
      WIDGETS,
      widgetsProduct,
      '"com.apple.product-type.app-extension"',
      [
        { value: phase("PBXSourcesBuildPhase", "Sources", sources(swift("Widgets/"))), comment: "Sources" },
        { value: phase("PBXFrameworksBuildPhase", "Frameworks", []), comment: "Frameworks" },
        { value: phase("PBXResourcesBuildPhase", "Resources", resources(assets("Widgets/"))), comment: "Resources" },
      ],
      [],
      configList(
        WIDGETS,
        settings({
          PRODUCT_NAME: WIDGETS,
          PRODUCT_BUNDLE_IDENTIFIER: q(`${appBundleId}.widgets`),
          INFOPLIST_FILE: q(`${DIR}/Widgets/Info.plist`),
          CODE_SIGN_ENTITLEMENTS: q(`${DIR}/Widgets/PosternWatchWidgets.entitlements`),
          ASSETCATALOG_COMPILER_GLOBAL_ACCENT_COLOR_NAME: "AccentColor",
          APPLICATION_EXTENSION_API_ONLY: "YES",
          LD_RUNPATH_SEARCH_PATHS: '"$(inherited) @executable_path/Frameworks @executable_path/../../Frameworks"',
        }),
      ),
    );

    // The watch app, with the widget extension inside.
    const embedWidgets = phase(
      "PBXCopyFilesBuildPhase",
      "Embed Foundation Extensions",
      [{ value: buildFile(widgetsProduct, `${WIDGETS}.appex`, "Embed Foundation Extensions", { ATTRIBUTES: ["RemoveHeadersOnCopy"] }), comment: `${WIDGETS}.appex in Embed Foundation Extensions` }],
      { dstPath: '""', dstSubfolderSpec: 13, name: '"Embed Foundation Extensions"' },
    );
    const appTarget = target(
      APP,
      appProduct,
      '"com.apple.product-type.application"',
      [
        { value: phase("PBXSourcesBuildPhase", "Sources", sources(swift("App/"))), comment: "Sources" },
        { value: phase("PBXFrameworksBuildPhase", "Frameworks", []), comment: "Frameworks" },
        { value: phase("PBXResourcesBuildPhase", "Resources", resources(assets("App/"))), comment: "Resources" },
        { value: embedWidgets, comment: "Embed Foundation Extensions" },
      ],
      [dependency(widgetsTarget, WIDGETS)],
      configList(
        APP,
        settings({
          PRODUCT_NAME: APP,
          PRODUCT_BUNDLE_IDENTIFIER: q(appBundleId),
          INFOPLIST_FILE: q(`${DIR}/App/Resources/Info.plist`),
          CODE_SIGN_ENTITLEMENTS: q(`${DIR}/App/Resources/PosternWatch.entitlements`),
          ASSETCATALOG_COMPILER_APPICON_NAME: "AppIcon",
          ASSETCATALOG_COMPILER_GLOBAL_ACCENT_COLOR_NAME: "AccentColor",
          LD_RUNPATH_SEARCH_PATHS: '"$(inherited) @executable_path/Frameworks"',
        }),
      ),
    );

    // The iPhone app carries the watch app.
    const embedWatch = phase(
      "PBXCopyFilesBuildPhase",
      "Embed Watch Content",
      [{ value: buildFile(appProduct, `${APP}.app`, "Embed Watch Content", { ATTRIBUTES: ["RemoveHeadersOnCopy"] }), comment: `${APP}.app in Embed Watch Content` }],
      { dstPath: '"$(CONTENTS_FOLDER_PATH)/Watch"', dstSubfolderSpec: 16, name: '"Embed Watch Content"' },
    );
    mainTarget.buildPhases.push({ value: embedWatch, comment: "Embed Watch Content" });
    mainTarget.dependencies = mainTarget.dependencies || [];
    mainTarget.dependencies.push(dependency(appTarget, APP));

    project.targets.push({ value: appTarget, comment: APP }, { value: widgetsTarget, comment: WIDGETS });
    return cfg;
  });

const withHandoff = (config) =>
  withInfoPlist(config, (cfg) => {
    const types = new Set(cfg.modResults.NSUserActivityTypes ?? []);
    types.add(HANDOFF_ACTIVITY);
    cfg.modResults.NSUserActivityTypes = [...types];
    return cfg;
  });

module.exports = (config) => withHandoff(withTargets(withFiles(config)));
