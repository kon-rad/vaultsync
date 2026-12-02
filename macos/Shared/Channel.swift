import CryptoKit
import Foundation
import Network
import Security

struct Pairing: Codable {
    let port: UInt16
    let fingerprint: String
    let token: String

    static func decode(_ data: Data) throws -> Pairing {
        guard data.count < 4096 else { throw BridgeFailure("Invalid pairing file.") }
        let pair = try JSONDecoder().decode(Pairing.self, from: data)
        guard pair.port != 0, pair.fingerprint.count == 64,
              pair.fingerprint.allSatisfy({ $0.isHexDigit }), Data(base64Encoded: pair.token)?.count == 32 else {
            throw BridgeFailure("Invalid pairing file.")
        }
        return pair
    }
}

// Bridge calls run off the main thread. Network.framework performs TLS and
// invokes callbacks on its own queue. The request cannot leave the Mac.
final class Channel {
    private let connection: NWConnection
    let token: String

    init(pair: Pairing) {
        self.token = pair.token
        let tls = NWProtocolTLS.Options()
        let queue = DispatchQueue(label: "VaultSync.loopback")
        sec_protocol_options_set_min_tls_protocol_version(tls.securityProtocolOptions, .TLSv13)
        sec_protocol_options_set_verify_block(tls.securityProtocolOptions, { _, supplied, complete in
            let trust = sec_trust_copy_ref(supplied).takeRetainedValue()
            guard let chain = SecTrustCopyCertificateChain(trust) as? [SecCertificate], let leaf = chain.first else {
                complete(false)
                return
            }
            let digest = SHA256.hash(data: SecCertificateCopyData(leaf) as Data)
            let hex = digest.map { String(format: "%02x", $0) }.joined()
            complete(hex == pair.fingerprint.lowercased())
        }, queue)
        let tcp = NWProtocolTCP.Options()
        tcp.connectionTimeout = 10
        let parameters = NWParameters(tls: tls, tcp: tcp)
        connection = NWConnection(host: "127.0.0.1", port: NWEndpoint.Port(rawValue: pair.port)!, using: parameters)
        connection.start(queue: queue)
    }

    func close() { connection.cancel() }

    func write(contentsOf data: Data) throws {
        let wait = DispatchSemaphore(value: 0)
        var failure: NWError?
        connection.send(content: data, completion: .contentProcessed { error in failure = error; wait.signal() })
        if wait.wait(timeout: .now() + 12) == .timedOut { close(); throw BridgeFailure("Timed out connecting to the paired bridge.") }
        if let failure { throw failure }
    }

    func read(upToCount maximum: Int) throws -> Data? {
        let wait = DispatchSemaphore(value: 0)
        var result: Data?
        var failure: NWError?
        connection.receive(minimumIncompleteLength: 1, maximumLength: maximum) { data, _, _, error in
            result = data
            failure = error
            wait.signal()
        }
        wait.wait()
        if let data = result, !data.isEmpty { return data }
        if let failure { throw failure }
        return nil
    }

    func readToEnd() throws -> Data {
        var data = Data()
        while let part = try read(upToCount: 256 * 1024) { data.append(part) }
        return data
    }
}
