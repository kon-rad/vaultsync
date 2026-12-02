import CryptoKit
import Foundation

struct BridgeFailure: LocalizedError {
    let message: String
    init(_ message: String) { self.message = message }
    var errorDescription: String? { message }
}

struct Entry: Codable, Equatable {
    let path: String
    let size: Int64
    let modified: String
    let isDir: Bool
    let id: String
    let md5: String?

    var parent: String { path.split(separator: "/").dropLast().joined(separator: "/") }
    var name: String { String(path.split(separator: "/").last ?? "") }
    var revision: String { "\(md5 ?? modified)|\(size)" }
}

struct Catalog {
    let collectionID: String
    let entries: [Entry]
    let byID: [String: Entry]
    let byPath: [String: Entry]

    init(data: Data, collection: String) throws {
        self.collectionID = collection
        let entries = try JSONDecoder().decode([Entry].self, from: data)
        var byID: [String: Entry] = [:]
        var byPath: [String: Entry] = [:]
        for entry in entries {
            let parts = entry.path.components(separatedBy: "/")
            guard !entry.id.isEmpty, !parts.contains(""), !parts.contains("."), !parts.contains(".."),
                  byID[entry.id] == nil, byPath[entry.path] == nil else {
                throw BridgeFailure("The remote catalog contains an ambiguous file identifier or path.")
            }
            byID[entry.id] = entry
            byPath[entry.path] = entry
        }
        self.entries = entries
        self.byID = byID
        self.byPath = byPath
    }
}

final class Bridge {
    static var group: URL? {
        guard let id = Bundle.main.object(forInfoDictionaryKey: "VaultSyncGroup") as? String else { return nil }
        return FileManager.default.containerURL(forSecurityApplicationGroupIdentifier: id)
    }

    static var savedPair: URL? { group?.appendingPathComponent("FinderPairing.json") }
    private let pairingURL: URL?
    private let pairing: Pairing?
    private let expectedCollection: String?
    init(pairingURL: URL? = Bridge.savedPair, pairing: Pairing? = nil, expectedCollection: String? = nil) {
        self.pairing = pairing
        self.expectedCollection = expectedCollection
        self.pairingURL = pairingURL
    }

    private let lock = NSLock()
    private var active: Channel?
    private var cancelled = false

    func cancel() {
        lock.lock()
        defer { lock.unlock() }
        cancelled = true
        active?.close()
    }

    private func request<T>(_ op: String, path: String = "", read: (Channel, String) throws -> T) throws -> T {
        let selected: Pairing
        if let pairing { selected = pairing }
        else if let url = pairingURL, let data = try? Data(contentsOf: url) { selected = try Pairing.decode(data) }
        else { throw BridgeFailure("Pair the signed VaultSync app with a running Finder bridge.") }
        let socket = Channel(pair: selected)
        lock.lock()
        if cancelled { lock.unlock(); socket.close(); throw CancellationError() }
        active = socket
        lock.unlock()
        defer {
            lock.lock()
            active = nil
            lock.unlock()
            socket.close()
        }
        var request = try JSONEncoder().encode(["op": op, "path": path, "token": socket.token])
        request.append(10)
        try socket.write(contentsOf: request)
        guard let collection = try readHeader(socket).collection, !collection.isEmpty,
              expectedCollection == nil || collection == expectedCollection else {
            throw BridgeFailure("This bridge belongs to a different collection. Connect using the matching remote.")
        }
        return try read(socket, collection)
    }

    private func readHeader(_ socket: Channel) throws -> Reply {
        var line = Data()
        while line.count < 65536 {
            guard let byte = try socket.read(upToCount: 1), !byte.isEmpty else { throw BridgeFailure("The bridge closed unexpectedly.") }
            if byte.first == 10 { break }
            line.append(byte)
        }
        let response = try JSONDecoder().decode(Reply.self, from: line)
        guard response.ok else { throw BridgeFailure(response.error ?? "Bridge request failed.") }
        return response
    }

    private func readExactly(_ count: Int, from socket: Channel) throws -> Data {
        var data = Data()
        while data.count < count {
            guard let part = try socket.read(upToCount: count - data.count), !part.isEmpty else {
                throw BridgeFailure("Transfer interrupted.")
            }
            data.append(part)
        }
        return data
    }

    private struct Reply: Decodable { let ok: Bool; let error: String?; let collection: String? }

    func catalog() throws -> Catalog {
        try request("list") { try Catalog(data: $0.readToEnd(), collection: $1) }
    }

    func fetch(_ entry: Entry, to output: URL, progress: Progress) throws {
        guard let digest = entry.md5, digest.count == 32 else {
            throw BridgeFailure("Finder requires a remote MD5 checksum to verify this version.")
        }
        try request("fetch", path: entry.path) { socket, _ in
            guard FileManager.default.createFile(atPath: output.path, contents: nil) else {
                throw BridgeFailure("Unable to create temporary download.")
            }
            let file = try FileHandle(forWritingTo: output)
            defer { try? file.close() }
            var hash = Insecure.MD5()
            var size: Int64 = 0
            while true {
                let length = try readExactly(4, from: socket).reduce(0) { $0 * 256 + Int($1) }
                if length == 0 { _ = try readHeader(socket); break }
                guard length <= 262144 else { throw BridgeFailure("Invalid transfer frame.") }
                let data = try readExactly(length, from: socket)
                try file.write(contentsOf: data)
                size += Int64(data.count)
                guard size <= entry.size else { throw BridgeFailure("Remote file grew during download.") }
                hash.update(data: data)
                progress.completedUnitCount = size
            }
            let actual = hash.finalize().map { String(format: "%02x", $0) }.joined()
            guard size == entry.size, actual == digest.lowercased() else { throw BridgeFailure("Remote file changed or download was incomplete. Refresh and retry.") }
        }
    }
}
