// A page whose fields save by themselves (desktop: bots_autosave.go). What is
// typed is never taken back by what the computer says: a value read later only
// replaces one nobody has touched (postmortem/475), and one the computer turned
// down stays in its field, with the reason, until it is changed.

import Foundation
import Observation

@MainActor @Observable
final class AutoSave<Value: Equatable & Sendable> {
    /// What the fields show.
    var now: Value
    /// What the computer has; nil until it was read, and nothing goes before.
    private(set) var saved: Value?
    private(set) var saving = false
    /// Why the last one didn't go.
    private(set) var error: String?

    /// What is sent of what is typed: trimmed, an emptied name as it was.
    @ObservationIgnored private let tidy: (_ now: Value, _ saved: Value) -> Value
    /// A newer value from the computer under what is typed: what nobody has
    /// touched follows it, or the next save would put the old one back.
    @ObservationIgnored private let merge: (_ now: Value, _ was: Value, _ new: Value) -> Value
    /// Sends it, and answers with what the computer made of it (nil: just that).
    @ObservationIgnored var send: ((_ value: Value, _ saved: Value) async throws -> Value?)?
    @ObservationIgnored private var refused: Value?
    /// What was sent and taken, as it was sent: the computer may have written
    /// it another way ("My Bot" → "my-bot"), which is no reason to send it again.
    @ObservationIgnored private var taken: Value?
    @ObservationIgnored private var takenAt = Date.distantPast
    @ObservationIgnored private var timer: Task<Void, Never>?
    @ObservationIgnored private var running: Task<Void, Never>?

    init(_ now: Value, saved: Value? = nil,
         tidy: @escaping (_ now: Value, _ saved: Value) -> Value = { now, _ in now },
         merge: @escaping (_ now: Value, _ was: Value, _ new: Value) -> Value = { now, was, new in now == was ? new : now }) {
        self.now = now
        self.saved = saved
        self.tidy = tidy
        self.merge = merge
    }

    /// What is still to go.
    private var due: Value? {
        guard let saved else { return nil }
        let v = tidy(now, saved)
        return v == saved || v == refused || v == taken ? nil : v
    }

    /// The computer's value, asked for at `asked`. One asked for before the
    /// last save went through is older than what is here.
    func read(_ value: Value, asked: Date = .now) {
        guard running == nil, asked >= takenAt else { return }
        show(value, over: saved)
        saved = value
    }

    private func show(_ value: Value, over was: Value?) {
        let next = was.map { merge(now, $0, value) } ?? value
        if next != now { now = next }
    }

    /// Something changed: a choice goes at once, typing once it rests.
    func touch(after wait: Duration = .milliseconds(800)) {
        timer?.cancel()
        timer = nil
        guard wait > .zero else { return flush() }
        timer = Task { [weak self] in
            try? await Task.sleep(for: wait)
            guard !Task.isCancelled else { return }
            self?.flush()
        }
    }

    /// Sends what is left now: the page is closing, or a field was left. Holds
    /// on to itself until it has gone, whatever becomes of the page.
    func flush() {
        timer?.cancel()
        timer = nil
        guard running == nil, send != nil, due != nil else { return }
        running = Task {
            saving = true
            // Typing that goes on is left to its own timer.
            while timer == nil, let send, let was = saved, let value = due {
                do {
                    let got = try await send(value, was) ?? value
                    show(got, over: was)
                    saved = got
                    taken = value
                    takenAt = .now
                    refused = nil
                    error = nil
                } catch {
                    refused = value
                    self.error = error.localizedDescription
                }
            }
            saving = false
            running = nil
        }
    }

    /// Nobody is typing: the field shows the value as the computer keeps it.
    func settle() {
        guard let saved, now != saved else { return }
        let v = tidy(now, saved)
        if v == saved || v == taken { now = saved }
    }

    /// Nothing more goes: what this is about is gone.
    func stop() {
        timer?.cancel()
        timer = nil
        send = nil
    }

    /// Done sending (tests, and a page that waits).
    func finished() async { await running?.value }
}
