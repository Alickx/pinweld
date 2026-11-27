// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "Contentnative",
    platforms: [.macOS(.v13)],
    products: [.library(name: "Contentnative", type: .dynamic, targets: ["Contentnative"])],
    dependencies: [],
    targets: [
        .target(name: "Contentnative"),
    ],
    swiftLanguageModes: [.v5]
)
