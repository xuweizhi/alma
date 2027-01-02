import XCTest
@testable import Alma

/// One agents list over every paired computer (X: @Orz_C): each computer's
/// herdr numbers its own tabs and panes, so the same id on two computers
/// must stay two agents, and every action must reach the right computer.
@MainActor
final class HerdrFleetTests: XCTestCase {
    private static func raw(_ chats: [(tab: String, status: String, kind: String?)], space: String) -> JSONValue {
        var tabs: [JSONValue] = [], panes: [JSONValue] = []
        for c in chats {
            tabs.append(.object(["tab_id": .string(c.tab), "workspace_id": "w1", "label": .string(c.tab), "agent_status": .string(c.status)]))
            var pane: [String: JSONValue] = ["pane_id": .string("p" + c.tab.dropFirst()), "workspace_id": "w1", "tab_id": .string(c.tab),
                                             "agent": "claude", "agent_status": .string(c.status)]
            if let k = c.kind { pane["blocked_kind"] = .string(k) }
            panes.append(.object(pane))
        }
        return .object([
            "workspaces": .array([.object(["workspace_id": "w1", "label": .string(space)])]),
            "tabs": .array(tabs), "panes": .array(panes),
        ])
    }

    private static func model(_ raw: JSONValue) -> AgentsModel {
        let m = AgentsModel(backend: FakeHerdrBackend(reachable: false))
        m.devShow(raw)
        return m
    }

    /// The Mac on screen and a second one, both with t1/p1/w1.
    private static func fleet() -> (AgentFleet, here: AgentsModel, studio: AgentsModel) {
        let here = model(raw([("t1", "blocked", "approve"), ("t2", "working", nil)], space: "alma"))
        let studio = model(raw([("t1", "blocked", "ask"), ("t3", "done", nil)], space: "ml-lab"))
        let fleet = AgentFleet([
            .init(id: "mac", title: "Mac mini", model: here, scope: nil),
            .init(id: "studio-id", title: "Studio", model: studio, scope: "studio-id"),
        ])
        return (fleet, here, studio)
    }

    func testScopedIdsRoundTrip() {
        XCTAssertEqual(HerdrScope.scoped("p1", nil), "p1", "the computer on screen keeps herdr's own ids")
        let id = HerdrScope.scoped("p1", "studio-id")
        XCTAssertNotEqual(id, "p1")
        XCTAssertEqual(HerdrScope.split(id).scope, "studio-id")
        XCTAssertEqual(HerdrScope.local(id), "p1")
        XCTAssertNil(HerdrScope.split("p1").scope)
        XCTAssertEqual(HerdrScope.local("p1"), "p1")
    }

    func testCollidingIdsStayDistinct() {
        let (fleet, _, _) = Self.fleet()
        let snap = fleet.snapshot
        XCTAssertEqual(snap.workspaces.count, 2)
        XCTAssertEqual(Set(snap.workspaces.map(\.id)).count, 2, "w1 twice is two workspaces")
        XCTAssertEqual(Set(snap.tabs.map(\.id)).count, 4)
        XCTAssertEqual(Set(snap.panes.map(\.id)).count, 4)
        let studioP1 = HerdrScope.scoped("p1", "studio-id")
        XCTAssertEqual(snap.pane("p1")?.blockedKind, "approve")
        XCTAssertEqual(snap.pane(studioP1)?.blockedKind, "ask")
        // A scoped pane points at its own computer's tab and workspace.
        XCTAssertEqual(snap.pane(studioP1)?.tabID, HerdrScope.scoped("t1", "studio-id"))
        XCTAssertEqual(snap.pane(studioP1)?.workspaceID, HerdrScope.scoped("w1", "studio-id"))
        XCTAssertEqual(snap.workspace(HerdrScope.scoped("w1", "studio-id"))?.label, "ml-lab")
    }

    func testEachIdFindsItsOwnComputer() {
        let (fleet, here, studio) = Self.fleet()
        XCTAssertTrue(fleet.member(for: "p1")?.model === here)
        XCTAssertTrue(fleet.member(for: HerdrScope.scoped("p1", "studio-id"))?.model === studio)
        XCTAssertEqual(fleet.computer(of: HerdrScope.scoped("t1", "studio-id")), "Studio")
        XCTAssertEqual(fleet.computer(of: "t1"), "Mac mini")
        // One computer listed: no name on the rows.
        let one = AgentFleet([.init(id: "mac", title: "Mac mini", model: here, scope: nil)])
        XCTAssertNil(one.computer(of: "t1"))
        XCTAssertTrue(one.snapshot == here.snapshot)
    }

    func testNeedsYouMergesEveryComputer() {
        let (fleet, _, _) = Self.fleet()
        let ids = fleet.needsYou.map(\.id)
        XCTAssertEqual(Set(ids), ["p1", HerdrScope.scoped("p1", "studio-id")])
    }

    func testHandledIsPerComputer() {
        let (fleet, here, studio) = Self.fleet()
        let studioP1 = HerdrScope.scoped("p1", "studio-id")
        guard let pane = fleet.snapshot.pane(studioP1) else { return XCTFail("no studio p1") }
        let key = fleet.markHandled(pane)
        XCTAssertNotNil(key)
        XCTAssertEqual(key.map { HerdrScope.split($0).scope }, "studio-id")
        XCTAssertTrue(here.handled.isEmpty, "Studio's p1 handled leaves this Mac's p1 waiting")
        XCTAssertFalse(studio.handled.isEmpty)
        XCTAssertEqual(fleet.needsYou.map(\.id), ["p1"])
        fleet.unmarkHandled(key!)
        XCTAssertTrue(studio.handled.isEmpty)
        XCTAssertEqual(fleet.needsYou.count, 2)
    }

    func testOfflineComputerKeepsItsLastState() {
        let (fleet, _, _) = Self.fleet()
        // Neither model ever connected: each is offline, its snapshot kept.
        XCTAssertTrue(fleet.isOffline(HerdrScope.scoped("t3", "studio-id")))
        XCTAssertEqual(fleet.snapshot.tab(HerdrScope.scoped("t3", "studio-id"))?.agentStatus, .done)
    }

    // MARK: One hc mesh over several computers (X: @Orz_C)

    /// A computer's Herdr Core list: each terminal with the core it lives on.
    private static func mesh(_ space: String, _ terms: [(address: String, core: String, title: String)]) -> JSONValue {
        var tabs: [JSONValue] = [], panes: [JSONValue] = []
        for t in terms {
            let tab = "hc:tab-" + t.address
            tabs.append(.object(["tab_id": .string(tab), "workspace_id": .string("hc:" + space), "label": "", "agent_status": "working"]))
            panes.append(.object(["pane_id": .string("hc:" + t.address), "workspace_id": .string("hc:" + space), "tab_id": .string(tab),
                                  "terminal_id": .string(t.address), "machine_id": .string(t.core), "terminal_title_stripped": .string(t.title),
                                  "agent": "claude", "agent_status": "working"]))
        }
        return .object([
            "workspaces": .array([.object(["workspace_id": .string("hc:" + space), "label": .string(space), "tab_count": .number(Double(terms.count))])]),
            "tabs": .array(tabs), "panes": .array(panes),
        ])
    }

    private static func meshModel(_ raw: JSONValue, live: Bool) -> AgentsModel {
        let m = AgentsModel(backend: FakeHerdrBackend(reachable: false))
        m.devShow(raw, live: live)
        return m
    }

    /// The Mac on screen (core A, with B's t7 as box/t7 in a workspace of
    /// its own and B's t9 beside its own t3) and the Studio (core B).
    private static func meshFleet(studioLive: Bool = true) -> AgentFleet {
        let here = meshModel(.object([
            "workspaces": .array([
                .object(["workspace_id": "hc:alma", "label": "alma", "tab_count": 2]),
                .object(["workspace_id": "hc:box", "label": "ml-lab", "tab_count": 1]),
            ]),
            "tabs": .array([
                .object(["tab_id": "hc:ta3", "workspace_id": "hc:alma", "label": "", "agent_status": "working"]),
                .object(["tab_id": "hc:ta9", "workspace_id": "hc:alma", "label": "", "agent_status": "blocked"]),
                .object(["tab_id": "hc:tb7", "workspace_id": "hc:box", "label": "", "agent_status": "done"]),
            ]),
            "panes": .array([
                .object(["pane_id": "hc:t3", "workspace_id": "hc:alma", "tab_id": "hc:ta3", "terminal_id": "t3", "machine_id": "A",
                         "agent": "claude", "agent_status": "working"]),
                .object(["pane_id": "hc:box/t9", "workspace_id": "hc:alma", "tab_id": "hc:ta9", "terminal_id": "box/t9", "machine_id": "B",
                         "agent": "claude", "agent_status": "blocked", "blocked_kind": "ask"]),
                .object(["pane_id": "hc:box/t7", "workspace_id": "hc:box", "tab_id": "hc:tb7", "terminal_id": "box/t7", "machine_id": "B",
                         "agent": "codex", "agent_status": "done", "terminal_title_stripped": "Fix the build"]),
            ]),
        ]), live: true)
        let studio = meshModel(.object([
            "workspaces": .array([.object(["workspace_id": "hc:ml", "label": "ml-lab", "tab_count": 2])]),
            "tabs": .array([
                .object(["tab_id": "hc:t7tab", "workspace_id": "hc:ml", "label": "", "agent_status": "done"]),
                .object(["tab_id": "hc:t9tab", "workspace_id": "hc:ml", "label": "", "agent_status": "blocked"]),
            ]),
            "panes": .array([
                .object(["pane_id": "hc:t7", "workspace_id": "hc:ml", "tab_id": "hc:t7tab", "terminal_id": "t7", "machine_id": "B",
                         "agent": "codex", "agent_status": "done", "terminal_title_stripped": "Build fixed"]),
                .object(["pane_id": "hc:t9", "workspace_id": "hc:ml", "tab_id": "hc:t9tab", "terminal_id": "t9", "machine_id": "B",
                         "agent": "claude", "agent_status": "blocked", "blocked_kind": "ask"]),
            ]),
        ]), live: studioLive)
        return AgentFleet([
            .init(id: "mac", title: "Mac mini", model: here, scope: nil),
            .init(id: "studio-id", title: "Studio", model: studio, scope: "studio-id"),
        ])
    }

    func testMeshTerminalListedOnceByItsOwnComputer() {
        let fleet = Self.meshFleet()
        let snap = fleet.snapshot
        let ids = Set(snap.panes.map(\.id))
        XCTAssertEqual(ids, ["hc:t3", HerdrScope.scoped("hc:t7", "studio-id"), HerdrScope.scoped("hc:t9", "studio-id")])
        // The Mac's copy of B's workspace held nothing else: it goes; its
        // workspace with its own t3 stays, one tab fewer.
        XCTAssertNil(snap.workspace("hc:box"))
        XCTAssertNil(snap.tab("hc:tb7"))
        XCTAssertNil(snap.tab("hc:ta9"))
        XCTAssertEqual(snap.workspace("hc:alma")?.tabCount, 1)
        XCTAssertEqual(snap.tabs(in: snap.workspace("hc:alma")!).map(\.id), ["hc:ta3"])
        // The question waits once, on the Studio, and the finished chat is read once.
        XCTAssertEqual(fleet.needsYou.map(\.id), [HerdrScope.scoped("hc:t9", "studio-id")])
        XCTAssertEqual(fleet.doneUnread.map(\.id), [HerdrScope.scoped("hc:t7", "studio-id")])
    }

    func testMeshCopyStaysWhileItsComputerIsAway() {
        let fleet = Self.meshFleet(studioLive: false)
        XCTAssertTrue(fleet.mirrored.isEmpty)
        XCTAssertNotNil(fleet.snapshot.pane("hc:box/t7"), "the Studio isn't answering: the Mac's copy is all there is")
        XCTAssertEqual(fleet.snapshot.panes.count, 5)
    }

    func testMeshNeedsTheCoreNotTheTitle() {
        // An older Mac sends no machine_id: nothing is taken for the same.
        let here = Self.meshModel(Self.mesh("alma", [("box/t7", "", "Fix the build")]), live: true)
        let studio = Self.meshModel(Self.mesh("ml-lab", [("t7", "B", "Fix the build")]), live: true)
        let fleet = AgentFleet([
            .init(id: "mac", title: "Mac mini", model: here, scope: nil),
            .init(id: "studio-id", title: "Studio", model: studio, scope: "studio-id"),
        ])
        XCTAssertEqual(fleet.snapshot.panes.count, 2)
        // Another machine's t7 (core C) is another terminal.
        let other = Self.meshModel(Self.mesh("alma", [("pc/t7", "C", "Fix the build")]), live: true)
        let fleet2 = AgentFleet([
            .init(id: "mac", title: "Mac mini", model: other, scope: nil),
            .init(id: "studio-id", title: "Studio", model: studio, scope: "studio-id"),
        ])
        XCTAssertEqual(fleet2.snapshot.panes.count, 2)
        // One computer listed alone keeps every terminal.
        XCTAssertEqual(AgentFleet([.init(id: "mac", title: "Mac mini", model: here, scope: nil)]).snapshot.panes.count, 1)
    }

    // MARK: One computer picked in the list's filter

    /// The Mac alone, as picked: the Studio is paired but not listed.
    private static func alone(_ raw: JSONValue, without cores: Set<String>, scope: String? = nil) -> AgentFleet {
        var fleet = AgentFleet([.init(id: "mac", title: "Mac mini", model: meshModel(raw, live: true), scope: scope)])
        fleet.elsewhere = cores
        return fleet
    }

    func testOneComputerPickedListsItsOwnChats() {
        let many = Self.meshFleet()
        XCTAssertEqual(many.members.map(\.model.core), ["A", "B"])
        for scope in [nil, "mac-id"] as [String?] {
            var fleet = AgentFleet([.init(id: "mac", title: "Mac mini", model: many.members[0].model, scope: scope)])
            XCTAssertEqual(fleet.snapshot.panes.count, 3, "nothing else is paired")
            fleet.elsewhere = ["B"]
            let snap = fleet.snapshot
            let id = { HerdrScope.scoped($0, scope) }
            XCTAssertEqual(snap.panes.map(\.id), [id("hc:t3")])
            XCTAssertEqual(snap.tabs.map(\.id), [id("hc:ta3")])
            XCTAssertEqual(snap.workspaces.map(\.id), [id("hc:alma")], "the Studio's workspace goes with its last chat")
            XCTAssertEqual(snap.workspaces.first?.tabCount, 1)
            XCTAssertTrue(fleet.needsYou.isEmpty, "the Studio's question waits on the Studio")
            XCTAssertTrue(fleet.doneUnread.isEmpty)
        }
        // The Studio picked: its own two, which carry no machine's name.
        var studio = AgentFleet([.init(id: "studio-id", title: "Studio", model: many.members[1].model, scope: "studio-id")])
        studio.elsewhere = ["A"]
        XCTAssertEqual(studio.snapshot.panes.count, 2)
        XCTAssertEqual(studio.needsYou.map(\.id), [HerdrScope.scoped("hc:t9", "studio-id")])
    }

    func testTheOtherComputerAwayIsStillLeftOut() {
        let many = Self.meshFleet(studioLive: false)
        XCTAssertEqual(many.members[1].model.core, "B", "as its last list said")
        // Its herdr stopped: the list is empty, the core is remembered.
        many.members[1].model.devShow(.object(["workspaces": .array([]), "tabs": .array([]), "panes": .array([])]), live: true)
        XCTAssertEqual(many.members[1].model.core, "B")
    }

    func testOneComputerPickedKeepsWhatIsOnlyThere() {
        func pane(_ id: String, _ tab: String, _ terminal: String, _ core: String, parent: String? = nil) -> JSONValue {
            var p: [String: JSONValue] = ["pane_id": .string(id), "workspace_id": "hc:w", "tab_id": .string(tab), "terminal_id": .string(terminal),
                                          "machine_id": .string(core), "agent": "claude", "agent_status": "working"]
            if let parent { p["parent_pane_id"] = .string(parent) }
            return .object(p)
        }
        func tab(_ id: String, _ ws: String = "hc:w") -> JSONValue { .object(["tab_id": .string(id), "workspace_id": .string(ws), "label": "", "agent_status": "working"]) }
        let raw = JSONValue.object([
            "workspaces": .array([
                .object(["workspace_id": "hc:w", "label": "alma", "tab_count": 7]),
                .object(["workspace_id": "hc:empty", "label": "notes", "machine": "box", "tab_count": 0]),
                .object(["workspace_id": "hc:mine", "label": "notes", "tab_count": 0]),
            ]),
            "tabs": .array(["own", "theirs", "mixed", "kid", "grandkid", "pc", "old"].map { tab($0) }),
            "panes": .array([
                pane("hc:t1", "own", "t1", "A"),
                pane("hc:box/t1", "theirs", "box/t1", "B"),
                // Split: this Mac's own beside the Studio's.
                pane("hc:t2", "mixed", "t2", "A"), pane("hc:box/t2", "mixed", "box/t2", "B"),
                // Started there by this Mac's own chat, and one more by that.
                pane("hc:box/t3", "kid", "box/t3", "B", parent: "hc:t1"),
                pane("hc:box/t4", "grandkid", "box/t4", "B", parent: "hc:box/t3"),
                // A computer that isn't paired, and an Alma that doesn't say.
                pane("hc:pc/t1", "pc", "pc/t1", "C"),
                pane("hc:box/t5", "old", "box/t5", ""),
            ]),
        ])
        let fleet = Self.alone(raw, without: ["B"])
        let snap = fleet.snapshot
        XCTAssertEqual(snap.tabs.map(\.id), ["own", "mixed", "kid", "grandkid", "pc", "old"])
        XCTAssertEqual(snap.panes.count, 7, "only the Studio's own chat went")
        XCTAssertEqual(fleet.mirrored, ["hc:box/t1"])
        XCTAssertEqual(snap.workspaces.map(\.id), ["hc:w", "hc:mine"], "an empty one on the Studio goes too, this Mac's stays")
        XCTAssertEqual(fleet.swarmUnder(in: snap), ["kid": "own", "grandkid": "own"])
        // No other computer's core known: as it came.
        XCTAssertEqual(Self.alone(raw, without: []).snapshot.panes.count, 8)
    }
}
