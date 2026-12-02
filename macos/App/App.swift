import FileProvider
import SwiftUI

@main
struct FinderApp: App {
    var body: some Scene {
        WindowGroup { SetupView().frame(width: 530).padding(24) }
    }
}

struct SetupView: View {
    @State private var message = ""
    @State private var busy = false
    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text("VaultSync Finder").font(.title)
            Text("Start the VaultSync bridge using this App Group container, then connect your collection.")
            Text(Bridge.group?.path ?? "App Group unavailable. Check signing and capabilities.")
                .font(.system(.body, design: .monospaced)).textSelection(.enabled)
            Button("Connect or refresh") {
                busy = true
                Task {
                    do {
                        let catalog = try await Task.detached { try Bridge().catalog() }.value
                        let domain = NSFileProviderDomain(identifier: .init(catalog.collectionID), displayName: "VaultSync")
                        let domains = try await NSFileProviderManager.domains()
                        if !domains.contains(where: { $0.identifier == domain.identifier }) {
                            try await NSFileProviderManager.add(domain)
                        }
                        guard let manager = NSFileProviderManager(for: domain) else {
                            throw BridgeFailure("macOS could not open the domain.")
                        }
                        try await manager.signalEnumerator(for: .workingSet)
                        try await manager.signalEnumerator(for: .rootContainer)
                        message = "Connected. Open VaultSync in Finder. \(catalog.entries.count) entries."
                    } catch {
                        message = error.localizedDescription
                    }
                    busy = false
                }
            }.disabled(busy || Bridge.group == nil)
            if !message.isEmpty { Text(message).textSelection(.enabled) }
        }
    }
}
