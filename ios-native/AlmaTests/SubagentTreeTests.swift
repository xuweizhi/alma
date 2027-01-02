import XCTest
@testable import Alma

/// The subagents at work as a tree: the chat's own and those the computer
/// found under them (postmortem/906). The same cases as the desktop's
/// subagents_test.go and Android's SubagentTreeTest.
@MainActor
final class SubagentTreeTests: XCTestCase {
    private static let t0 = Date(timeIntervalSince1970: 1_798_880_400) // 2027-01-02T09:00:00Z

    private static func iso(_ s: Double) -> JSONValue { .string(t0.addingTimeInterval(s).ISO8601Format()) }

    private static func js(_ id: String, _ started: Double, parent: String? = nil, ended: Double? = nil, name: String = "Agent", done: Bool? = nil) -> JSONValue {
        var o: [String: JSONValue] = [
            "id": .string("m-" + id), "kind": "tool", "time": iso(started),
            "tool": ["id": .string(id), "name": .string(name), "done": .bool(done ?? (ended != nil)), "input": ["description": .string("job " + id)]],
        ]
        if let parent { o["parent"] = .string(parent) }
        if let ended { o["ended"] = iso(ended) }
        return .object(o)
    }

    private func own(_ id: String, _ started: Double) -> HerdrChatItem { HerdrChatItem(Self.js(id, started))! }

    /// The rows as "depth id[*]", * for waiting, then $ last and the
    /// steps running past.
    private func shape(_ own: [HerdrChatItem], _ nested: [JSONValue]) -> [String] {
        SubagentNode.rows(own: own, nested: NestedSubagent.list(.array(nested))).map { r in
            "\(r.depth) \(r.id)" + (r.waiting ? "*" : "") + (r.last ? "$" : "") + r.past.sorted().map { "|\($0)" }.joined()
        }
    }

    func testTheChatsOwnAlone() {
        XCTAssertEqual(shape([], []), [])
        XCTAssertEqual(shape([own("a", 0), own("b", 5), own("a", 9)], []), ["0 a", "0 b$"])
    }

    func testOneWaitsForTheTwoItStarted() {
        // The chat has p as returned already: only the tree still has it.
        let tree = [Self.js("p", 0, ended: 60), Self.js("i", 20, parent: "p"), Self.js("d", 22, parent: "p")]
        XCTAssertEqual(shape([own("q", 100)], tree), ["0 p*", "1 i", "1 d$", "0 q$"])
        // And among the chat's own by when it started.
        XCTAssertEqual(shape([own("o", -10), own("q", 100)], tree), ["0 o", "0 p*", "1 i", "1 d$", "0 q$"])
        // The chat still has it running: one row, and it waits.
        XCTAssertEqual(shape([own("p", 0), own("q", 100)], tree), ["0 p*", "1 i", "1 d$", "0 q$"])
    }

    func testStepsFurtherIn() {
        let tree = [
            Self.js("p", 0, ended: 60), Self.js("a", 1, parent: "p", ended: 50), Self.js("a1", 2, parent: "a"), Self.js("a2", 3, parent: "a"),
            Self.js("b", 4, parent: "p"),
        ]
        XCTAssertEqual(shape([], tree), ["0 p*$", "1 a*", "2 a1|1", "2 a2$|1", "1 b$"])
        // Past the third step they stand beside the one that started them.
        let deep = [
            Self.js("p", 0, ended: 1), Self.js("a", 1, parent: "p", ended: 2), Self.js("b", 2, parent: "a", ended: 3),
            Self.js("c", 3, parent: "b", ended: 4), Self.js("d", 4, parent: "c"),
        ]
        XCTAssertEqual(shape([], deep), ["0 p*$", "1 a*$", "2 b*$", "3 c*", "3 d$"])
    }

    func testOddTrees() {
        // A parent that isn't there, one told twice, one naming itself.
        XCTAssertEqual(shape([], [Self.js("x", 0, parent: "gone"), Self.js("x", 0), Self.js("y", 1, parent: "y")]), ["0 x", "0 y$"])
        XCTAssertEqual(NestedSubagent.list(nil), [])
        XCTAssertEqual(NestedSubagent.list(.array([["id": "m", "kind": "assistant", "text": "hi"], "no"])), [])
    }

    func testOneWaitingStopsItsClock() {
        let rows = SubagentNode.rows(own: [own("p", 0)], nested: NestedSubagent.list(.array([Self.js("p", 2, ended: 62), Self.js("a", 3, parent: "p")])))
        // The chat's own time stands.
        XCTAssertEqual(rows[0].started, Self.t0)
        XCTAssertEqual(rows[0].ended, Self.t0.addingTimeInterval(62))
        XCTAssertNil(rows[1].ended)
    }

    // MARK: the chat's page and its live events

    private final class Socket: BackendSocket, @unchecked Sendable {
        let messages: AsyncStream<SocketMessage>
        let continuation: AsyncStream<SocketMessage>.Continuation
        init() { (messages, continuation) = AsyncStream.makeStream() }
        func send(text: String) async throws {}
        func close() async { continuation.finish() }
    }

    private final class Server: Backend, @unchecked Sendable {
        @MainActor var tree: [JSONValue]?
        @MainActor var sockets: [Socket] = []
        var displayName: String { "scripted" }
        var isEncrypted: Bool { true }

        func request(_ method: String, _ path: String, headers: [String: String], body: Data?) async throws -> HTTPResponse {
            if path.hasPrefix("/api/herdr/chat/turns") {
                return HTTPResponse(status: 200, headers: [:], body: JSONValue.object(["turns": .array([])]).encoded())
            }
            let tree = await MainActor.run { self.tree }
            var o: [String: JSONValue] = ["session_id": "s1", "page": ["start": 0, "end": 10, "items": [["id": "m1", "kind": "assistant", "text": "on it"]]]]
            if let tree { o["subagents"] = .array(tree) }
            return HTTPResponse(status: 200, headers: [:], body: JSONValue.object(o).encoded())
        }

        func stream(_ method: String, _ path: String, headers: [String: String], body: Data?) async throws -> (RelayResponseHead, AsyncThrowingStream<Data, Error>) {
            throw RelayError.notConnected
        }

        func socket(path: String) async throws -> any BackendSocket {
            await MainActor.run {
                let s = Socket()
                sockets.append(s)
                return s
            }
        }

        func shutdown() async {}
    }

    private func wait(_ timeout: TimeInterval = 5, until done: () -> Bool) async {
        let limit = Date().addingTimeInterval(timeout)
        while !done(), Date() < limit { try? await Task.sleep(for: .milliseconds(20)) }
    }

    func testThePageAndItsEvents() async {
        let server = Server()
        let tree = [Self.js("p", 0, ended: 60), Self.js("a", 1, parent: "p")]
        server.tree = tree
        let model = AgentChatModel(paneID: "p1")
        let run = Task { await model.run(server) }
        defer { run.cancel() }
        func ids() -> [String] { model.nestedSubagents.map(\.tool.id) }
        func say(_ rows: [JSONValue]) {
            server.sockets.last?.continuation.yield(.text(String(decoding: JSONValue.object(["type": "subagents", "subagents": .array(rows)]).encoded(), as: UTF8.self)))
        }
        await wait { ids() == ["p", "a"] && !server.sockets.isEmpty }
        XCTAssertEqual(ids(), ["p", "a"], "from the page")
        say(tree + [Self.js("b", 2, parent: "p")])
        await wait { ids() == ["p", "a", "b"] }
        XCTAssertEqual(ids(), ["p", "a", "b"], "one more, live")
        say([])
        await wait { ids().isEmpty }
        XCTAssertEqual(ids(), [], "all done")
        say(tree)
        await wait { ids() == ["p", "a"] }
        // Back after a dropped link, and the page has none any more.
        server.tree = nil
        let had = server.sockets.count
        server.sockets.last?.continuation.finish()
        await wait { server.sockets.count > had && ids().isEmpty }
        XCTAssertEqual(ids(), [], "a page without any")
    }
}
