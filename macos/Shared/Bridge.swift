import CryptoKit
import Darwin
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

    private let socketURL: URL?
    private let expectedCollection: String?
    init(socketURL: URL? = Bridge.group?.appendingPathComponent("Bridge/vault.sock"), expectedCollection: String? = nil) {
        self.expectedCollection = expectedCollection
        self.socketURL = socketURL
    }

    private let lock = NSLock()
    private var active: FileHandle?
    private var cancelled = false

    func cancel() {
        lock.lock()
        defer { lock.unlock() }
        cancelled = true
        if let active { Darwin.shutdown(active.fileDescriptor, SHUT_RDWR) }
    }

    private func connect() throws -> FileHandle {
        guard let url = socketURL else {
            throw BridgeFailure("Check your App Group and signing settings.")
        }
        let path = Array(url.path.utf8CString)
        var address = sockaddr_un()
        let capacity = MemoryLayout.size(ofValue: address.sun_path)
        guard path.count <= capacity else { throw BridgeFailure("The App Group socket path exceeds the macOS Unix socket limit.") }
        address.sun_family = sa_family_t(AF_UNIX)
        address.sun_len = UInt8(MemoryLayout<sockaddr_un>.size)
        withUnsafeMutableBytes(of: &address.sun_path) { raw in
            raw.copyBytes(from: path.map { UInt8(bitPattern: $0) })
        }
        let fd = socket(AF_UNIX, SOCK_STREAM, 0)
        guard fd >= 0 else { throw POSIXError(.EIO) }
        let handle = FileHandle(fileDescriptor: fd, closeOnDealloc: true)
        var enabled: Int32 = 1
        setsockopt(fd, SOL_SOCKET, SO_NOSIGPIPE, &enabled, socklen_t(MemoryLayout.size(ofValue: enabled)))
        let result = withUnsafePointer(to: &address) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) {
                Darwin.connect(fd, $0, socklen_t(MemoryLayout<sockaddr_un>.size))
            }
        }
        guard result == 0 else { throw BridgeFailure("Finder bridge unavailable. Start vaultsync-finder-bridge for this collection.") }
        return handle
    }

    private func request<T>(_ op: String, path: String = "", read: (FileHandle, String) throws -> T) throws -> T {
        let socket = try connect()
        lock.lock()
        if cancelled { lock.unlock(); throw CancellationError() }
        active = socket
        lock.unlock()
        defer {
            lock.lock()
            active = nil
            lock.unlock()
            try? socket.close()
        }
        var data = try JSONEncoder().encode(["op": op, "path": path])
        data.append(10)
        try socket.write(contentsOf: data)
        guard let collection = try readHeader(socket).collection, !collection.isEmpty,
              expectedCollection == nil || collection == expectedCollection else {
            throw BridgeFailure("This bridge belongs to a different collection. Connect using the matching remote.")
        }
        return try read(socket, collection)
    }

    private func readHeader(_ socket: FileHandle) throws -> Reply {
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

    private func readExactly(_ count: Int, from socket: FileHandle) throws -> Data {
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
        try request("list") { try Catalog(data: $0.readToEnd() ?? Data(), collection: $1) }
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
