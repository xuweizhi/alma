#if DEBUG
import SwiftUI

/// The Bots & Rooms list with no pairing (ALMA_DEV_SCREEN=bots): the
/// default bot and one of the user's own, to swipe, long-press and delete.
/// ALMA_DEV_BOT=<id> opens that bot's page instead (its bound chats);
/// ALMA_DEV_ROOM=1 a room's banner, over a stand-in computer that takes new
/// bots and members; ALMA_DEV_ROOM=list that computer's bots, and
/// ALMA_DEV_ROOM=<id> one bot's page, each with what it runs on.
/// ALMA_DEV_BOTS_APPLY=1: two bots apply there, and there are bots to start
/// from; ALMA_DEV_APPLICANT=<id> opens an applicant's sheet, ALMA_DEV_BOT_NEW
/// the form of a new bot (Personal/BotCreateSheet.swift).
struct DevBotsSurface: View {
    @AppEnvironment private var app

    private static let seed: [BotProfile] = ([
        ["id": "alma", "slug": "alma", "name": "Alma", "isDefault": true, "enabled": true],
        ["id": "writer", "slug": "writer", "name": "Writer", "description": "Drafts and edits", "color": "#ec4899", "enabled": true,
         "channels": [
            ["platform": "feishu", "chatId": "oc_1", "name": "Design review", "botId": "writer"],
            ["platform": "weixin", "chatId": "wx_yin", "name": "Yin", "botId": "writer"],
         ]],
    ] as [JSONValue]).compactMap(BotProfile.init)

    private static let room = ProcessInfo.processInfo.environment["ALMA_DEV_ROOM"]
    private static let inRoom = room != nil
    private static let newBot = ProcessInfo.processInfo.environment["ALMA_DEV_BOT_NEW"] != nil
    @State private var applicant: BotProposal?
    @State private var creating = false

    var body: some View {
        NavigationStack {
            if Self.room == "list" {
                BotsDirectoryView()
            } else if let bot = app.bots.bots.first(where: { $0.id == Self.room }) {
                BotDetailView(bot: bot)
            } else if Self.inRoom {
                VStack {
                    if let room = app.bots.rooms.first { BotRoomBannerView(room: room) }
                    Spacer()
                }
            } else if let id = ProcessInfo.processInfo.environment["ALMA_DEV_BOT"],
               let bot = Self.seed.first(where: { $0.id == id }) {
                BotDetailView(bot: bot)
            } else {
                BotsDirectoryView()
            }
        }
        .onAppear { if !Self.inRoom { app.bots.devSeed(Self.seed) } }
        .task {
            guard Self.inRoom else { return }
            app.useBackendForTesting(DevRoomBackend())
            await app.refreshSettings()
            await app.refreshModels()
            await app.bots.refresh(app.api)
            applicant = app.bots.proposals.first { $0.id == ProcessInfo.processInfo.environment["ALMA_DEV_APPLICANT"] }
            creating = Self.newBot
        }
        .sheet(item: $applicant) { BotApplicantSheet(proposal: $0) }
        .sheet(isPresented: $creating) { CreateBotSheet() }
    }

    /// Two that apply, and what the computer's look found last.
    nonisolated static let applicants: [JSONValue] = [
        ["id": "p1", "slug": "mira", "name": "Mira", "status": "pending", "avatar": "f:cloud:happy", "color": "#8b5cf6",
         "description": "Designs Magpie's screens, icons and motion",
         "reason": "In the last two weeks eleven of your Magpie chats were about spacing, icons and how the settings window should feel. I would take those on, so you can hand me a screenshot and get a finished screen back.",
         "application": ["project": "Magpie", "role": "designer", "title": "Designer",
                         "duties": ["Draw new screens and fix the ones that feel off", "Keep colours, spacing and icons the same everywhere", "Check every release on a small and a large window"]]],
        ["id": "p2", "slug": "otto", "name": "Otto", "status": "pending", "avatar": "f:hex:focus", "color": "#0ea5e9",
         "description": "Ships releases and watches the servers",
         "reason": "You ran Magpie's release steps by hand nine times this month.",
         "application": ["project": "Magpie", "role": "devops", "title": "DevOps engineer",
                         "duties": ["Run each release and check what went out", "Watch the servers and tell you when one is down"]]],
    ]
    nonisolated static let recruiting: JSONValue = ["enabled": true, "looking": false, "outcome": "applied"]
}

/// A computer with one room of three bots, one with a model of its own.
private final class DevRoomBackend: Backend, @unchecked Sendable {
    private let lock = NSLock()
    private var bots: [JSONValue] = [
        ["id": "ann", "slug": "ann", "name": "Ann", "color": "#3b82f6", "enabled": true, "model": "p2:gpt-5.6"],
        ["id": "ben", "slug": "ben", "name": "Ben", "color": "#10b981", "enabled": true, "model": "cc:opus"],
        ["id": "cleo", "slug": "cleo", "name": "Cleo", "color": "#ec4899", "enabled": true, "model": "a-very-long-local-model-name-instruct-q4_K_M"],
        ["id": "dan", "slug": "dan", "name": "Dan", "color": "#f59e0b", "enabled": true],
    ]
    private var proposals = applies ? DevBotsSurface.applicants : []
    private var recruiting = DevBotsSurface.recruiting
    private static let applies = ProcessInfo.processInfo.environment["ALMA_DEV_BOTS_APPLY"] == "1"
    private let templates: [JSONValue] = applies ? [
        ["id": "t1", "name": "Developer", "summary": "Writes, fixes and reviews code", "avatar": "f:hex:focus", "color": "#3b82f6"],
        ["id": "t2", "name": "Designer", "summary": "Designs screens, icons and motion", "avatar": "f:cloud:happy", "color": "#8b5cf6"],
        ["id": "t3", "name": "Product manager", "summary": "Turns wishes into plans and checks they are met", "avatar": "f:orb:keen", "color": "#f59e0b"],
        ["id": "t4", "name": "Writer", "summary": "Drafts, edits and translates", "avatar": "f:egg:calm", "color": "#ec4899"],
        ["id": "t5", "name": "Researcher", "summary": "Finds sources and sums them up", "avatar": "f:shield:curio", "color": "#10b981"],
    ] : []
    private var members: [JSONValue] = [
        ["botId": "ann", "slug": "ann", "name": "Ann", "color": "#3b82f6", "role": "lead"],
        ["botId": "ben", "slug": "ben", "name": "Ben", "color": "#10b981", "role": "member"],
        ["botId": "cleo", "slug": "cleo", "name": "Cleo", "color": "#ec4899", "role": "member"],
    ]
    var displayName: String { "Dev" }
    var isEncrypted: Bool { false }

    /// The role files a GitHub link brought in.
    private var roles: [JSONValue] = []
    private func roleFiles() -> JSONValue {
        ["templates": [], "roles": .array(roles), "collections": roles.isEmpty ? [] : [["from": "me/team", "count": .number(Double(roles.count))]]]
    }

    private var room: JSONValue { ["threadId": "r", "title": "Design room", "mode": "group", "members": .array(members)] }

    func request(_ method: String, _ path: String, headers: [String: String], body: Data?) async throws -> HTTPResponse {
        let sent = body.flatMap { JSONValue.parse($0) }
        let answer: JSONValue? = lock.withLock {
            switch (method, path.split(separator: "?")[0]) {
            case ("GET", "/api/bots"):
                return ["bots": .array(bots), "templates": .array(templates), "proposals": .array(proposals), "recruiting": recruiting]
            case ("POST", "/api/bot-recruiting/look"):
                return ["enabled": true, "looking": false, "outcome": "none"]
            case ("PUT", "/api/settings"): return sent
            case let ("POST", p) where p.hasPrefix("/api/bots/proposals/"):
                let id = String(p.split(separator: "/").last ?? "")
                if sent?["decision"]?.string == "reopen" {
                    proposals = DevBotsSurface.applicants
                    return ["proposal": [:]]
                }
                guard let was = proposals.first(where: { $0["id"]?.string == id }) else { return nil }
                proposals.removeAll { $0["id"]?.string == id }
                guard sent?["decision"]?.string == "approve" else { return ["proposal": was] }
                let bot: JSONValue = ["id": was["slug"] ?? .null, "slug": was["slug"] ?? .null, "name": sent?["overrides"]?["name"] ?? was["name"] ?? .null,
                                      "avatar": was["avatar"] ?? .null, "color": was["color"] ?? .null, "description": was["description"] ?? .null,
                                      "enabled": true, "dmThreadId": "dm-new"]
                bots.append(bot)
                return ["proposal": was, "bot": bot]
            case ("GET", "/api/rooms"): return ["rooms": [room]]
            case ("GET", "/api/bots/templates"): return roleFiles()
            case ("POST", "/api/bots/roles/import"):
                guard sent?["url"]?.string?.contains("me/team") == true else { return nil }
                roles = [
                    ["name": "Backend Architect", "description": "Designs APIs, databases and the services between them", "source": "user"],
                    ["name": "Frontend Developer", "description": "Builds what people see and touch", "source": "user"],
                    ["name": "Reality Checker", "description": "Asks for proof before anything is called done", "source": "user"],
                ]
                return roleFiles()
            case ("POST", "/api/bots/roles/remove"):
                roles = []
                return roleFiles()
            case ("GET", "/api/groups/targets"): return ["targets": [], "memberships": [], "bindings": []]
            case ("GET", "/api/settings"): return ["chat": ["defaultModel": "p1:claude-opus-5-6"]]
            case ("GET", "/api/models"):
                return ["data": [["providerId": "p1", "id": "claude-opus-5-6", "name": "Claude Opus 5.6"], ["providerId": "p2", "id": "gpt-5.6", "name": "GPT-5.6"],
                                 ["providerId": "cc", "providerType": "acp", "providerName": "Claude Code (ACP)", "id": "opus", "name": "Opus 5.6"]]]
            case ("POST", "/api/bots"):
                let name = sent?["name"]?.string ?? "Bot"
                let bot: JSONValue = ["id": "new", "slug": .string(name.lowercased()), "name": .string(name), "enabled": true]
                bots.append(bot)
                return bot
            case ("POST", "/api/rooms/r/members"):
                guard let bot = bots.first(where: { $0["id"]?.string == sent?["botId"]?.string }) else { return nil }
                members.append(["botId": bot["id"] ?? .null, "slug": bot["slug"] ?? .null, "name": bot["name"] ?? .null, "role": sent?["role"] ?? "member"])
                return room
            case let ("GET", p) where bots.contains { "/api/bots/\($0["id"]?.string ?? "")" == p }:
                let bot = bots.first { "/api/bots/\($0["id"]?.string ?? "")" == p }
                return ["bot": bot ?? .null, "soul": "# Who you are\n\nYou design screens. Calm ones.", "user": "", "groups": []]
            case let ("PUT", p) where p.hasPrefix("/api/bots/"):
                guard let i = bots.firstIndex(where: { "/api/bots/\($0["id"]?.string ?? "")" == p }) else { return ["ok": true] }
                bots[i] = .object((bots[i].object ?? [:]).merging(sent?.object ?? [:]) { $1 })
                return bots[i]
            default: return nil
            }
        }
        guard let answer else { return HTTPResponse(status: 404, headers: [:], body: Data()) }
        return HTTPResponse(status: 200, headers: ["content-type": "application/json"], body: answer.encoded())
    }

    func stream(_ method: String, _ path: String, headers: [String: String], body: Data?) async throws -> (RelayResponseHead, AsyncThrowingStream<Data, Error>) {
        throw URLError(.timedOut)
    }
    func socket(path: String) async throws -> any BackendSocket { throw URLError(.timedOut) }
    func shutdown() async {}
}
#endif
