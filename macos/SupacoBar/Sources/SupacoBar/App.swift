import SwiftUI
import AppKit

@main
struct SupacoBarApp: App {
    @StateObject private var store = Store()

    init() {
        // só na barra de menus, sem ícone no Dock
        NSApplication.shared.setActivationPolicy(.accessory)
    }

    var body: some Scene {
        MenuBarExtra {
            PanelView()
                .environmentObject(store)
        } label: {
            MenuLabel().environmentObject(store)
        }
        .menuBarExtraStyle(.window)
    }
}

struct MenuLabel: View {
    @EnvironmentObject var store: Store
    var body: some View {
        let title = store.menuTitle
        HStack(spacing: 4) {
            Image(systemName: store.lateCount > 0 ? "graduationcap.circle.fill" : "graduationcap.fill")
            if !title.isEmpty { Text(title) }
        }
    }
}
