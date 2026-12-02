import Foundation

@main
struct BridgeSmoke {
    static func main() throws {
        let dir = URL(fileURLWithPath: CommandLine.arguments[1])
        let bridge = Bridge(pairingURL: dir.appendingPathComponent("pair.json"))
        let config = try Data(contentsOf: dir.appendingPathComponent("pair.json"))
        let pair = try Pairing.decode(config)
        let forged = Pairing(port: pair.port, fingerprint: String(repeating: "0", count: 64), token: pair.token)
        let unauthorized = Pairing(port: pair.port, fingerprint: pair.fingerprint, token: Data(repeating: 0, count: 32).base64EncodedString())
        for invalid in [forged, unauthorized] {
            do { _ = try Bridge(pairing: invalid).catalog() }
            catch { continue }
            throw BridgeFailure("Accepted an invalid certificate or credential.")
        }
        let catalog = try bridge.catalog()
        for path in ["clips/original.bin", "empty"] {
            guard let entry = catalog.byPath[path] else { throw BridgeFailure("Missing test entry.") }
            let output = dir.appendingPathComponent(entry.name)
            try bridge.fetch(entry, to: output, progress: Progress(totalUnitCount: entry.size))
            let expected = try Data(contentsOf: dir.appendingPathComponent("collection/" + path))
            let actual = try Data(contentsOf: output)
            guard actual == expected else { throw BridgeFailure("Retrieved bytes differ.") }
        }
        guard let stale = catalog.byPath["clips/original.bin"], let empty = catalog.byPath["empty"] else {
            throw BridgeFailure("Missing stale entries.")
        }
        try Data("changed".utf8).write(to: dir.appendingPathComponent("collection/clips/original.bin"))
        try FileManager.default.removeItem(at: dir.appendingPathComponent("collection/empty"))
        for entry in [stale,empty] {
            do {
                try bridge.fetch(entry, to: dir.appendingPathComponent(UUID().uuidString), progress: Progress(totalUnitCount: entry.size))
            } catch { continue }
            throw BridgeFailure("Stale or unavailable content reported as successful.")
        }
        print("PASS TLS pin and token enforcement, Swift bridge catalog, multi-frame fetch, empty file, changed content and deleted empty file")
    }
}
