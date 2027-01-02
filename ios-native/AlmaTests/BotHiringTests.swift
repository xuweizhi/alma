import XCTest
@testable import Alma

/// Bots that ask for a job, the form of a new one, and a page that saves by
/// itself.
@MainActor
final class BotHiringTests: XCTestCase {
    private let mira: JSONValue = [
        "id": "p1", "slug": "mira", "name": "Mira", "status": "pending", "avatar": "f:cloud:happy", "color": "#8b5cf6",
        "description": "Designs Magpie's screens", "reason": "Eleven chats about spacing.",
        "application": ["project": "Magpie", "role": "designer", "title": "Designer", "duties": ["Draw new screens", " ", "Check releases"]],
    ]

    private func until(_ what: String, _ ok: () -> Bool) async throws {
        for _ in 0..<500 {
            if ok() { return }
            try await Task.sleep(for: .milliseconds(10))
        }
        XCTFail(what)
    }

    // MARK: Applicants

    func testAnApplicationIsRead() throws {
        let p = try XCTUnwrap(BotProposal(mira))
        XCTAssertEqual(p.position, "Designer")
        XCTAssertEqual(p.application?.project, "Magpie")
        XCTAssertEqual(p.application?.duties, ["Draw new screens", "Check releases"])
        for line in [p.applyingAs, p.forWhat] {
            XCTAssertTrue(line.contains("Magpie") && line.contains("Designer"), line)
            XCTAssertFalse(line.contains("%"), line)
        }
        // One a bot proposed by itself, and one for no project.
        let plain = try XCTUnwrap(BotProposal(["id": "p2", "status": "pending", "input": ["name": "SecBot", "slug": "sec"]]))
        XCTAssertNil(plain.application)
        XCTAssertEqual(plain.forWhat, "SecBot")
        XCTAssertFalse(plain.applyingAs.contains("%"))
    }

    func testHiringSendsOnlyWhatWasChanged() throws {
        let p = try XCTUnwrap(BotProposal(mira))
        var d = BotDraft()
        d.name = p.name
        d.avatar = p.avatar ?? ""
        d.color = p.color ?? ""
        d.description = p.description
        XCTAssertEqual(p.overrides(d), [:])
        d.name = " Mia "
        d.model = "p1:m"
        XCTAssertEqual(p.overrides(d), ["name": "Mia", "model": "p1:m"])
        // An emptied name is the one it applied with.
        d.name = "  "
        XCTAssertNil(p.overrides(d)["name"])
    }

    func testHiredItIsABotWithItsChatAtOnce() async throws {
        let mac = HiringMac(mira), api = AlmaAPI(backend: mac), m = BotsModel()
        await m.refresh(api)
        let p = try XCTUnwrap(m.pendingProposals.first)
        let chat = try await m.hire(p, overrides: ["name": "Mia"], api: api)
        XCTAssertEqual(chat, "dm-mira")
        XCTAssertEqual(m.pendingProposals, [])
        XCTAssertEqual(m.bots.map(\.name), ["Alma", "Mia"])
        XCTAssertEqual(mac.decided, ["approve Mia"])
    }

    func testARefusedOneIsGoneAndCanBeTakenBack() async throws {
        let mac = HiringMac(mira), api = AlmaAPI(backend: mac), m = BotsModel()
        await m.refresh(api)
        let p = try XCTUnwrap(m.pendingProposals.first)
        var notes: [UndoNote] = []
        m.refuse(p, api: api) { notes.append($0) }
        XCTAssertEqual(m.pendingProposals, [], "gone before the computer answers")
        try await until("said") { notes.count == 1 }
        XCTAssertTrue(notes[0].text.contains("Mira"))
        XCTAssertEqual(m.bots.count, 1, "no bot is made")
        try XCTUnwrap(notes[0].undo)()
        XCTAssertEqual(m.pendingProposals.map(\.id), ["p1"])
        try await until("reopened") { mac.decided == ["deny", "reopen"] }
        await m.refresh(api)
        XCTAssertEqual(m.pendingProposals.map(\.id), ["p1"])
    }

    func testARefusalThatFailsBringsItBack() async throws {
        let mac = HiringMac(mira), api = AlmaAPI(backend: mac), m = BotsModel()
        await m.refresh(api)
        let p = try XCTUnwrap(m.pendingProposals.first)
        mac.down = true
        var notes: [UndoNote] = []
        m.refuse(p, api: api) { notes.append($0) }
        try await until("said") { notes.count == 1 }
        XCTAssertNil(notes[0].undo)
        XCTAssertEqual(m.pendingProposals.map(\.id), ["p1"])
    }

    // MARK: A new bot's form

    func testARoleFillsWhatNobodyTyped() throws {
        let dev = try XCTUnwrap(BotTemplate(["id": "t1", "name": "Developer", "description": "Writes code", "avatar": "f:hex:focus", "color": "#3b82f6"]))
        let art = try XCTUnwrap(BotTemplate(["id": "t2", "name": "Designer", "description": "Draws", "avatar": "f:orb:calm", "color": "#8b5cf6"]))
        var f = BotNewForm(avatar: "f:egg:wink", color: "#111111")
        XCTAssertFalse(f.ready)
        f.pick(dev)
        XCTAssertEqual(f.draft.name, "Developer")
        XCTAssertEqual(f.draft.avatar, "f:hex:focus")
        f.draft.name = "Otto"
        f.pick(art)
        XCTAssertEqual(f.draft.name, "Otto", "a typed name stays")
        XCTAssertEqual(f.draft.description, "Draws")
        // Tapped again it is let go, and the face it opened with is back.
        f.pick(art)
        XCTAssertNil(f.template)
        XCTAssertEqual(f.draft.name, "Otto")
        XCTAssertEqual(f.draft.description, "")
        XCTAssertEqual(f.draft.avatar, "f:egg:wink")
    }

    func testARoleFileAndATemplateExcludeEachOther() throws {
        let dev = try XCTUnwrap(BotTemplate(["id": "t1", "name": "Developer"]))
        let role = try XCTUnwrap(BotRole(["name": "Reality Checker", "description": "Asks for proof", "source": "user"]))
        var f = BotNewForm(avatar: "", color: "")
        f.pick(dev)
        f.pick(role)
        XCTAssertNil(f.template)
        XCTAssertEqual(f.draft.name, "Reality Checker")
        XCTAssertNotNil(f.body["role"])
        f.pick(dev)
        XCTAssertNil(f.role)
        XCTAssertNil(f.body["role"])
    }

    // MARK: A page that saves by itself

    private func bot(_ more: [String: JSONValue] = [:]) throws -> BotProfile {
        try XCTUnwrap(BotProfile(.object(["id": "mia", "slug": "mia", "name": "Mia", "enabled": true].merging(more) { $1 })))
    }

    private func page(_ b: BotProfile) -> AutoSave<BotDraft> {
        let d = BotDraft(b)
        return AutoSave(d, saved: d, tidy: { $0.over($1) }, merge: { $0.rebased(from: $1, onto: $2) })
    }

    func testOnlyWhatChangedIsSentAndOnlyOnce() async throws {
        let p = page(try bot())
        var sent: [[String: JSONValue]] = []
        p.send = { v, was in sent.append(v.patch(from: was)); return v }
        p.flush()
        await p.finished()
        XCTAssertEqual(sent.count, 0)
        p.now.description = " Draws "
        p.flush()
        await p.finished()
        p.flush()
        await p.finished()
        XCTAssertEqual(sent, [["description": "Draws"]])
        p.settle()
        XCTAssertEqual(p.now.description, "Draws")
    }

    func testAnEmptiedNameIsNotSentAndComesBack() async throws {
        let p = page(try bot())
        var sent = 0
        p.send = { v, _ in sent += 1; return v }
        p.now.name = " "
        p.flush()
        await p.finished()
        XCTAssertEqual(sent, 0)
        p.settle()
        XCTAssertEqual(p.now.name, "Mia")
    }

    /// Postmortem 475: what the computer says never takes back what is typed.
    func testAnOlderReadTakesNothingBack() async throws {
        let p = page(try bot())
        p.send = { v, _ in v }
        let asked = Date.now
        p.now.name = "Mina"
        p.read(BotDraft(try bot()), asked: asked)
        XCTAssertEqual(p.now.name, "Mina")
        p.flush()
        await p.finished()
        p.read(BotDraft(try bot()), asked: asked)
        XCTAssertEqual(p.now.name, "Mina", "asked for before the save")
        XCTAssertEqual(p.saved?.name, "Mina")
    }

    /// Changed on the computer while a field is being typed in here: the typed
    /// one stays, the other follows, and the next save leaves it alone.
    func testWhatNobodyTouchedFollowsTheComputer() async throws {
        let p = page(try bot())
        var sent: [[String: JSONValue]] = []
        p.send = { v, was in sent.append(v.patch(from: was)); return v }
        p.now.name = "Mina"
        p.read(BotDraft(try bot(["description": "Draws", "model": "p1:m"])))
        XCTAssertEqual(p.now.name, "Mina")
        XCTAssertEqual(p.now.description, "Draws")
        p.flush()
        await p.finished()
        XCTAssertEqual(sent, [["name": "Mina"]])
    }

    func testARefusedValueStaysAndIsNotSentAgain() async throws {
        let p = page(try bot())
        var sent = 0
        p.send = { _, _ in sent += 1; throw APIError(status: 409, message: "taken") }
        p.now.slug = "alma"
        p.flush()
        await p.finished()
        p.flush()
        await p.finished()
        XCTAssertEqual(sent, 1)
        XCTAssertEqual(p.now.slug, "alma")
        XCTAssertNotNil(p.error)
        p.now.slug = "mina"
        p.flush()
        await p.finished()
        XCTAssertEqual(sent, 2)
    }

    func testAnUnreadFileIsNeverWritten() async {
        let t = AutoSave("")
        var sent = 0
        t.send = { v, _ in sent += 1; return v }
        t.now = "x"
        t.flush()
        await t.finished()
        XCTAssertEqual(sent, 0)
    }

    /// Typed on while it was being sent: the rest goes too.
    func testTypingDuringASaveIsSentAfterIt() async {
        let t = AutoSave("", saved: "")
        var sent: [String] = []
        t.send = { v, _ in
            sent.append(v)
            if sent.count == 1 { t.now = "ab" }
            return nil
        }
        t.now = "a"
        t.flush()
        await t.finished()
        XCTAssertEqual(sent, ["a", "ab"])
        XCTAssertEqual(t.saved, "ab")
        XCTAssertEqual(t.now, "ab")
    }
}

/// A computer with Alma and one applicant.
private final class HiringMac: Backend, @unchecked Sendable {
    private let lock = NSLock()
    private let applicant: JSONValue
    private var waiting = true
    private var hired: JSONValue?
    private var log: [String] = []
    private var broken = false
    var decided: [String] { lock.withLock { log } }
    var down: Bool {
        get { lock.withLock { broken } }
        set { lock.withLock { broken = newValue } }
    }
    var displayName: String { "Test" }
    var isEncrypted: Bool { false }

    init(_ applicant: JSONValue) { self.applicant = applicant }

    func request(_ method: String, _ path: String, headers: [String: String], body: Data?) async throws -> HTTPResponse {
        let sent = body.flatMap { JSONValue.parse($0) }
        let answer: JSONValue? = lock.withLock {
            if broken, method == "POST" { return nil }
            switch (method, String(path.split(separator: "?")[0])) {
            case ("GET", "/api/bots"):
                let alma: JSONValue = ["id": "alma", "slug": "alma", "name": "Alma", "isDefault": true, "enabled": true]
                return ["bots": .array([alma] + (hired.map { [$0] } ?? [])), "templates": [["id": "t", "name": "T"]],
                        "proposals": waiting ? [applicant] : [], "recruiting": ["enabled": true, "looking": false, "outcome": "applied"]]
            case ("GET", "/api/rooms"): return ["rooms": []]
            case ("GET", "/api/groups/targets"): return ["targets": [], "memberships": [], "bindings": []]
            case ("POST", "/api/bots/proposals/p1"):
                let decision = sent?["decision"]?.string ?? ""
                let name = sent?["overrides"]?["name"]?.string
                log.append([decision, name].compactMap { $0 }.joined(separator: " "))
                waiting = decision == "reopen"
                guard decision == "approve" else { return ["proposal": applicant] }
                let bot: JSONValue = ["id": "mira", "slug": "mira", "name": .string(name ?? "Mira"), "enabled": true, "dmThreadId": "dm-mira"]
                hired = bot
                return ["proposal": applicant, "bot": bot]
            default: return nil
            }
        }
        guard let answer else { return HTTPResponse(status: 500, headers: [:], body: Data()) }
        return HTTPResponse(status: 200, headers: ["content-type": "application/json"], body: answer.encoded())
    }

    func stream(_ method: String, _ path: String, headers: [String: String], body: Data?) async throws -> (RelayResponseHead, AsyncThrowingStream<Data, Error>) {
        throw URLError(.timedOut)
    }

    func socket(path: String) async throws -> any BackendSocket { throw URLError(.timedOut) }
    func shutdown() async {}
}
