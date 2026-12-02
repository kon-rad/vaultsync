import CryptoKit
import FileProvider
import UniformTypeIdentifiers

private func providerError(_ code: NSFileProviderError.Code) -> NSError {
    NSError(domain: NSFileProviderErrorDomain, code: code.rawValue)
}
private func denied() -> NSError { NSError(domain: NSCocoaErrorDomain, code: NSFileWriteNoPermissionError) }

private final class Item: NSObject, NSFileProviderItem {
    let itemIdentifier: NSFileProviderItemIdentifier
    let parentItemIdentifier: NSFileProviderItemIdentifier
    let filename: String
    let contentType: UTType
    let itemVersion: NSFileProviderItemVersion
    let documentSize: NSNumber?
    let contentPolicy: NSFileProviderContentPolicy = .downloadLazily
    let capabilities: NSFileProviderItemCapabilities

    init(_ entry: Entry?, catalog: Catalog) throws {
        if let entry {
            itemIdentifier = .init("id:" + entry.id)
            if entry.parent.isEmpty { parentItemIdentifier = .rootContainer }
            else if let parent = catalog.byPath[entry.parent], parent.isDir { parentItemIdentifier = .init("id:" + parent.id) }
            else { throw providerError(.noSuchItem) }
            filename = entry.name
            contentType = entry.isDir ? .folder : (UTType(filenameExtension: (entry.name as NSString).pathExtension) ?? .data)
            documentSize = entry.isDir ? nil : NSNumber(value: entry.size)
            capabilities = entry.isDir ? [.allowsContentEnumerating, .allowsReading] : [.allowsReading]
            itemVersion = .init(contentVersion: Data(entry.revision.utf8), metadataVersion: Data((entry.modified + "|" + entry.path).utf8))
        } else {
            itemIdentifier = .rootContainer
            parentItemIdentifier = .rootContainer
            filename = "VaultSync"
            contentType = .folder
            capabilities = [.allowsReading, .allowsContentEnumerating]
            documentSize = nil
            itemVersion = .init(contentVersion: Data([1]), metadataVersion: Data([1]))
        }
    }
}

private extension Catalog {
    func find(_ identifier: NSFileProviderItemIdentifier) throws -> Entry {
        guard identifier.rawValue.hasPrefix("id:"), let item = byID[String(identifier.rawValue.dropFirst(3))] else {
            throw providerError(.noSuchItem)
        }
        return item
    }
}

private final class Enumerator: NSObject, NSFileProviderEnumerator {
    let container: NSFileProviderItemIdentifier
    let queue = DispatchQueue(label: "VaultSync.enumeration")
    let bridge: Bridge
    private var snapshots = [(NSFileProviderSyncAnchor, [String: Entry])]()
    init(_ container: NSFileProviderItemIdentifier, collection: String) {
        self.container = container
        self.bridge = Bridge(expectedCollection: collection)
    }
    func invalidate() { bridge.cancel() }

    private func snapshot() throws -> (Catalog, [String: Entry], NSFileProviderSyncAnchor) {
        let catalog = try bridge.catalog()
        let entries: [Entry]
        if container == .workingSet { entries = catalog.entries }
        else if container == .trashContainer { entries = [] }
        else {
            let path = container == .rootContainer ? "" : try catalog.find(container).path
            entries = catalog.entries.filter { $0.parent == path }
        }
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys]
        let digest = SHA256.hash(data: try encoder.encode(entries.sorted { $0.id < $1.id }))
        let anchor = NSFileProviderSyncAnchor(Data(digest))
        let items = Dictionary(uniqueKeysWithValues: entries.map { ($0.id, $0) })
        if snapshots.last?.0 != anchor {
            snapshots.append((anchor,items))
            if snapshots.count > 3 { snapshots.removeFirst() }
        }
        return (catalog, items, anchor)
    }

    func enumerateItems(for observer: NSFileProviderEnumerationObserver, startingAt page: NSFileProviderPage) {
        queue.async {
            do {
                let (catalog, items, _) = try self.snapshot()
                observer.didEnumerate(try items.values.map { try Item($0, catalog: catalog) })
                observer.finishEnumerating(upTo: nil)
            } catch { observer.finishEnumeratingWithError(error) }
        }
    }

    func currentSyncAnchor(completionHandler: @escaping (NSFileProviderSyncAnchor?) -> Void) {
        queue.async { completionHandler(try? self.snapshot().2) }
    }

    func enumerateChanges(for observer: NSFileProviderChangeObserver, from anchor: NSFileProviderSyncAnchor) {
        queue.async {
            do {
                let (catalog, current, next) = try self.snapshot()
                if next != anchor {
                    guard let old = self.snapshots.first(where: { $0.0 == anchor })?.1 else { throw providerError(.syncAnchorExpired) }
                    observer.didDeleteItems(withIdentifiers: old.keys.filter { current[$0] == nil }.map { .init("id:" + $0) })
                    observer.didUpdate(try current.values.filter { old[$0.id] != $0 }.map { try Item($0, catalog: catalog) })
                }
                observer.finishEnumeratingChanges(upTo: next, moreComing: false)
            } catch { observer.finishEnumeratingWithError(error) }
        }
    }
}

final class Provider: NSObject, NSFileProviderReplicatedExtension {
    let domain: NSFileProviderDomain
    required init(domain: NSFileProviderDomain) { self.domain = domain }
    func invalidate() {}
    func enumerator(for containerItemIdentifier: NSFileProviderItemIdentifier, request: NSFileProviderRequest) throws -> NSFileProviderEnumerator {
        Enumerator(containerItemIdentifier, collection: domain.identifier.rawValue)
    }

    func item(for identifier: NSFileProviderItemIdentifier, request: NSFileProviderRequest, completionHandler: @escaping (NSFileProviderItem?, Error?) -> Void) -> Progress {
        let progress = Progress(totalUnitCount: 1)
        let bridge = Bridge(expectedCollection: domain.identifier.rawValue)
        progress.cancellationHandler = { bridge.cancel() }
        DispatchQueue.global().async {
            do {
                let catalog = try bridge.catalog()
                let entry = identifier == .rootContainer ? nil : try catalog.find(identifier)
                let item = try Item(entry, catalog: catalog)
                progress.completedUnitCount = 1
                completionHandler(item, nil)
            } catch { completionHandler(nil, error) }
        }
        return progress
    }

    func fetchContents(for itemIdentifier: NSFileProviderItemIdentifier, version requestedVersion: NSFileProviderItemVersion?, request: NSFileProviderRequest, completionHandler: @escaping (URL?, NSFileProviderItem?, Error?) -> Void) -> Progress {
        let progress = Progress(totalUnitCount: -1)
        let bridge = Bridge(expectedCollection: domain.identifier.rawValue)
        progress.cancellationHandler = { bridge.cancel() }
        DispatchQueue.global().async {
            var temporary: URL?
            do {
                let catalog = try bridge.catalog()
                let entry = try catalog.find(itemIdentifier)
                let item = try Item(entry, catalog: catalog)
                guard !entry.isDir else { throw providerError(.noSuchItem) }
                if let requestedVersion, requestedVersion.contentVersion != item.itemVersion.contentVersion {
                    throw providerError(.versionNoLongerAvailable)
                }
                guard let manager = NSFileProviderManager(for: self.domain) else { throw providerError(.providerNotFound) }
                let url = try manager.temporaryDirectoryURL().appendingPathComponent(UUID().uuidString)
                temporary = url
                progress.totalUnitCount = entry.size
                try bridge.fetch(entry, to: url, progress: progress)
                completionHandler(url, item, nil)
            } catch {
                if let temporary { try? FileManager.default.removeItem(at: temporary) }
                completionHandler(nil, nil, error)
            }
        }
        return progress
    }

    func createItem(basedOn itemTemplate: NSFileProviderItem, fields: NSFileProviderItemFields, contents url: URL?, options: NSFileProviderCreateItemOptions, request: NSFileProviderRequest, completionHandler: @escaping (NSFileProviderItem?, NSFileProviderItemFields, Bool, Error?) -> Void) -> Progress {
        completionHandler(nil, [], false, denied())
        return Progress(totalUnitCount: 0)
    }
    func modifyItem(_ item: NSFileProviderItem, baseVersion version: NSFileProviderItemVersion, changedFields: NSFileProviderItemFields, contents newContents: URL?, options: NSFileProviderModifyItemOptions, request: NSFileProviderRequest, completionHandler: @escaping (NSFileProviderItem?, NSFileProviderItemFields, Bool, Error?) -> Void) -> Progress {
        completionHandler(nil, [], false, denied())
        return Progress(totalUnitCount: 0)
    }
    func deleteItem(identifier: NSFileProviderItemIdentifier, baseVersion version: NSFileProviderItemVersion, options: NSFileProviderDeleteItemOptions, request: NSFileProviderRequest, completionHandler: @escaping (Error?) -> Void) -> Progress {
        completionHandler(denied())
        return Progress(totalUnitCount: 0)
    }
}
