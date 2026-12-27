// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "MagicPad",
    platforms: [.macOS(.v13)],
    products: [
        .library(name: "MagicPadCore", targets: ["MagicPadCore"]),
        .executable(name: "MagicPad", targets: ["MagicPad"])
    ],
    dependencies: [],
    targets: [
        .target(name: "MagicPadCore", resources: [.copy("Resources/Web")]),
        .executableTarget(name: "MagicPad", dependencies: ["MagicPadCore"]),
        .testTarget(name: "MagicPadTests", dependencies: ["MagicPadCore"])
    ]
)
