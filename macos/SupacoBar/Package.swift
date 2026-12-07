// swift-tools-version:6.2
import PackageDescription

let package = Package(
    name: "SupacoBar",
    platforms: [.macOS(.v26)],
    targets: [
        .executableTarget(
            name: "SupacoBar",
            path: "Sources/SupacoBar",
            swiftSettings: [.swiftLanguageMode(.v5)]
        )
    ]
)
