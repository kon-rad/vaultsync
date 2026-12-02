import FileProvider
import SwiftUI
import UniformTypeIdentifiers

private func savePairing(_ data: Data) async throws {
    let pair = try Pairing.decode(data)
    _ = try await Task.detached { try Bridge(pairing: pair).catalog() }.value
    guard let dest = Bridge.savedPair else { throw BridgeFailure("App Group unavailable. Check signing.") }
    let temporary = dest.deletingLastPathComponent().appendingPathComponent(UUID().uuidString)
    guard FileManager.default.createFile(atPath: temporary.path, contents: data, attributes: [.posixPermissions: 0o600]) else {
        throw BridgeFailure("Could not save the pairing in the application group.")
    }
    defer { try? FileManager.default.removeItem(at: temporary) }
    guard rename(temporary.path, dest.path) == 0 else { throw BridgeFailure("Could not activate the pairing.") }
}

private func connection(action: String = "--connect", path: String? = nil) async throws -> String {
    let catalog = try await Task.detached { try Bridge().catalog() }.value
    let domain = NSFileProviderDomain(identifier: .init(catalog.collectionID), displayName: "VaultSync")
    let domains = try await NSFileProviderManager.domains()
    let exists = domains.contains { $0.identifier == domain.identifier }
    if action == "--disconnect" {
        if exists { try await NSFileProviderManager.remove(domain) }
        if let url = Bridge.savedPair { try FileManager.default.removeItem(at: url) }
        return "Disconnected."
    }
    if !exists {
        guard action == "--connect" else { throw BridgeFailure("Connect the collection first.") }
        try await NSFileProviderManager.add(domain)
    }
    guard let manager = NSFileProviderManager(for: domain) else {
        throw BridgeFailure("macOS could not open the domain.")
    }
    if action == "--location" { return try await manager.getUserVisibleURL(for: .rootContainer).path }
    if action == "--evict", let path {
        guard let entry = catalog.byPath[path], !entry.isDir else { throw BridgeFailure("Unknown file.") }
        try await manager.evictItem(identifier: .init("id:" + entry.id))
        return "Evicted local contents."
    }
    try await manager.signalEnumerator(for: .workingSet)
    try await manager.signalEnumerator(for: .rootContainer)
    let registered = try await NSFileProviderManager.domains().first { $0.identifier == domain.identifier }
    if registered?.userEnabled == false {
        return "Registered. Enable VaultSync’s File Provider in System Settings, then refresh."
    }
    return "Registered. Open VaultSync in Finder. \(catalog.entries.count) entries."
}

@main
struct FinderApp: App {
    init() {
        let args = CommandLine.arguments.dropFirst()
        if args.elementsEqual(["--group-container"]) {
            guard let path = Bridge.group?.path else { exit(1) }
            print(path)
            exit(0)
        }
        if (args.count == 1 && ["--pair", "--connect", "--disconnect", "--location"].contains(args.first ?? "")) ||
            (args.count == 2 && args.first == "--evict") {
            Task.detached {
                do {
                    if args.first == "--pair" {
                        let data = try FileHandle.standardInput.read(upToCount: 4096) ?? Data()
                        try await savePairing(data)
                        print("Paired.")
                    } else { print(try await connection(action: args.first!, path: args.count == 2 ? args.last : nil)) }
                    exit(0)
                } catch {
                    FileHandle.standardError.write(Data((error.localizedDescription + "\n").utf8))
                    exit(1)
                }
            }
            dispatchMain()
        }
    }
    var body: some Scene {
        WindowGroup { SetupView().frame(width: 530).padding(24) }
    }
}

struct SetupView: View {
    @State private var message = ""
    @State private var busy = false
    @State private var choosePair = false
    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text("VaultSync Finder").font(.title)
            Text("Start a Finder bridge, choose its pairing file, then connect your collection.")
            Button("Choose pairing file") { choosePair = true }
                .disabled(busy)
                .fileImporter(isPresented: $choosePair, allowedContentTypes: [.json, .data]) { result in
                    busy = true
                    Task {
                        do {
                            let url = try result.get()
                            let granted = url.startAccessingSecurityScopedResource()
                            defer { if granted { url.stopAccessingSecurityScopedResource() } }
                            let handle = try FileHandle(forReadingFrom: url)
                            defer { try? handle.close() }
                            try await savePairing(handle.read(upToCount: 4096) ?? Data())
                            message = "Paired."
                        } catch { message = error.localizedDescription }
                        busy = false
                    }
                }
            Button("Connect or refresh") {
                busy = true
                Task {
                    do {
                        message = try await connection()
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
