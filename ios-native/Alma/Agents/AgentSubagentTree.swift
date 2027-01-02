// The subagents at work as a tree. The chat's transcript holds only the ones
// the agent itself started; those started by a subagent come beside it
// (`subagents`, from a computer new enough to read them), each with the one
// it hangs under (postmortem/906). The desktop's herdr/subagents.go and
// Android's AgentSubagentTree.kt put them together the same way.

import SwiftUI

/// A row of the computer's `subagents`: the call that started it, as a chat
/// item, and where it hangs. One that has finished but whose own are still at
/// work is in it too, done, with when it stopped.
struct NestedSubagent: Hashable, Sendable {
    var item: HerdrChatItem
    var tool: HerdrToolCall
    /// The tool call id of the one that started it; nil for the agent's own.
    var parent: String?
    var ended: Date?

    init?(_ j: JSONValue) {
        guard let item = HerdrChatItem(j), let tool = item.tool else { return nil }
        self.item = item
        self.tool = tool
        parent = j["parent"]?.string
        ended = j["ended"]?.string.flatMap {
            (try? Date.ISO8601FormatStyle(includingFractionalSeconds: true).parse($0)) ?? (try? Date.ISO8601FormatStyle().parse($0))
        }
    }

    /// Empty from an older computer.
    static func list(_ j: JSONValue?) -> [NestedSubagent] { (j?.array ?? []).compactMap(NestedSubagent.init) }
}

/// A row of the list over the working bar.
struct SubagentNode: Identifiable, Hashable, Sendable {
    /// How many steps in one is shown at most: one further down stands beside
    /// the one that started it.
    static let maxDepth = 3

    var tool: HerdrToolCall
    var started: Date?
    /// When it stopped, waiting on its own; nil while at work.
    var ended: Date?
    /// Steps in, up to `maxDepth`.
    var depth = 0
    /// The last under it.
    var last = false
    /// The steps whose line runs on past this row.
    var past: Set<Int> = []

    var id: String { tool.id }
    /// It has finished, its own subagents still at work.
    var waiting: Bool { tool.done }

    /// The chat's own running subagents and the computer's tree together:
    /// each followed by those it started, in the order they started.
    static func rows(own: [HerdrChatItem], nested: [NestedSubagent]) -> [SubagentNode] {
        if own.isEmpty && nested.isEmpty { return [] }
        let told = Dictionary(nested.map { ($0.tool.id, $0) }, uniquingKeysWith: { _, new in new })
        var seen: Set<String> = []
        var tops: [SubagentNode] = []
        for item in own {
            guard let tool = item.tool, seen.insert(tool.id).inserted else { continue }
            var row = SubagentNode(tool: tool, started: item.time)
            if let t = told[tool.id], t.tool.done { row.tool = t.tool; row.ended = t.ended }
            tops.append(row)
        }
        // The computer gives one that started others before them: what hangs
        // on none seen yet stands at the top, among the chat's own by its
        // start.
        var kids: [String: [SubagentNode]] = [:]
        for n in nested {
            let under = n.parent.flatMap { seen.contains($0) ? $0 : nil }
            guard seen.insert(n.tool.id).inserted else { continue }
            let row = SubagentNode(tool: n.tool, started: n.item.time, ended: n.ended)
            if let under {
                kids[under, default: []].append(row)
            } else {
                let at = tops.firstIndex { ($0.started ?? .distantPast) > (row.started ?? .distantPast) } ?? tops.endIndex
                tops.insert(row, at: at)
            }
        }
        var rows: [SubagentNode] = []
        rows.reserveCapacity(seen.count)
        func walk(_ list: [SubagentNode], _ depth: Int) {
            for var row in list {
                row.depth = min(depth, maxDepth)
                rows.append(row)
                walk(kids[row.id] ?? [], depth + 1)
            }
        }
        walk(tops, 0)
        // The steps with a row further down.
        var later: Set<Int> = []
        for i in rows.indices.reversed() {
            let d = rows[i].depth
            rows[i].last = !later.contains(d)
            later = later.filter { $0 < d }
            rows[i].past = later.subtracting([0]) // the topmost hang on nothing
            later.insert(d)
        }
        return rows
    }
}

/// The lines beside a row: down from the one it hangs on and across to its
/// face, and those of the outer steps running on past it.
struct SubagentBranch: Shape {
    /// From one step's face to the next one's.
    static let step: CGFloat = 28
    /// The middle of a topmost row's face: the row's padding, half its place.
    static let trunk: CGFloat = 8 + 19
    /// Between two rows of the list.
    static let gap: CGFloat = 2

    let depth: Int
    let last: Bool
    let past: Set<Int>

    func path(in rect: CGRect) -> Path {
        var p = Path()
        func x(_ d: Int) -> CGFloat { rect.minX + Self.trunk + CGFloat(d - 1) * Self.step }
        for d in past where d < depth {
            p.move(to: CGPoint(x: x(d), y: rect.minY - Self.gap))
            p.addLine(to: CGPoint(x: x(d), y: rect.maxY))
        }
        guard depth > 0 else { return p }
        let x = x(depth), turn: CGFloat = 7
        // From the foot of the row above: none of it in that row's ground.
        p.move(to: CGPoint(x: x, y: rect.minY - Self.gap))
        if !last {
            p.addLine(to: CGPoint(x: x, y: rect.maxY))
            p.move(to: CGPoint(x: x, y: rect.midY - turn))
        } else {
            p.addLine(to: CGPoint(x: x, y: rect.midY - turn))
        }
        p.addQuadCurve(to: CGPoint(x: x + turn, y: rect.midY), control: CGPoint(x: x, y: rect.midY))
        p.addLine(to: CGPoint(x: x + 9, y: rect.midY))
        return p
    }
}
