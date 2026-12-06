// swift-tools-version: 6.0
// The watch app's model layer: API types, the Hub client, commands, the phone hand-over and the
// text helpers. Foundation only, so `swift test` runs it on the Mac without a watch simulator.
//
// The watch targets (project.yml, and the Expo plugin apps/mobile/plugins/withWatchApp.js) compile
// these sources straight into the app and the widget extension; this package exists for the tests.
import PackageDescription

let package = Package(
    name: "PosternWatchKit",
    platforms: [.watchOS(.v11), .iOS(.v17), .macOS(.v14)],
    products: [
        .library(name: "PosternWatchKit", targets: ["PosternWatchKit"]),
    ],
    targets: [
        .target(name: "PosternWatchKit", path: "Sources/PosternWatchKit"),
        .testTarget(name: "PosternWatchKitTests", dependencies: ["PosternWatchKit"], path: "Tests/PosternWatchKitTests"),
    ]
)
