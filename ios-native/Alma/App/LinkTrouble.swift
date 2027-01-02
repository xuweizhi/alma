// Why the phone can't reach the computer, once somebody can tell. A computer
// that was shut down used to look like a slow connection: "Reconnecting ·
// 90s", for as long as the reader cared to wait (GitHub: #1798). The relay
// knows whether the computer is there, and the phone knows whether it has a
// network itself: neither may be taken for the other.

import Foundation

enum LinkTrouble: Equatable, Sendable {
    /// The phone has no network: nothing is known about the computer.
    case phoneOffline
    /// The relay was reached and has no such computer.
    case computerAway

    /// `phoneOnline` nil: not known. `presence` nil: the relay wasn't asked or
    /// didn't answer. `signInBlocks`: the relay turned the computer away, which
    /// has words of its own (RelaySignIn).
    static func settle(phoneOnline: Bool?, presence: PairingPresence?, signInBlocks: Bool) -> LinkTrouble? {
        if phoneOnline == false { return .phoneOffline }
        if signInBlocks { return nil }
        return presence == .offline ? .computerAway : nil
    }

    /// Whether what stood in the way is known to be gone.
    static func over(_ was: LinkTrouble?, phoneOnline: Bool?, presence: PairingPresence?) -> Bool {
        switch was {
        case .phoneOffline: return phoneOnline == true
        case .computerAway: return presence == .online
        case nil: return false
        }
    }

    func title(computer: String?) -> String {
        switch self {
        case .phoneOffline: return String(localized: "No internet on this phone")
        case .computerAway:
            guard let computer else { return String(localized: "The computer is offline") }
            return String(localized: "\(computer) is offline")
        }
    }

    /// What to look at, at the computer; nil where the title says it all.
    func caption(lastOnline: Date?, now: Date = .now) -> String? {
        guard self == .computerAway else { return nil }
        let check = String(localized: "Check that it's on and awake, connected to the internet, and running Alma.")
        guard let lastOnline else { return check }
        return check + "\n" + String(localized: "Last online \(LastOnline.ago(lastOnline, now: now))")
    }

    /// Whether the phone has a network at all.
    static func phoneOnline() async -> Bool? {
        await NetworkWatch().current(waitingUpTo: .milliseconds(500))?.online
    }
}

/// When this phone last knew each paired computer to be online.
enum LastOnline {
    private static let key = "alma.lastOnline"

    static func note(_ id: String, at date: Date = .now) {
        var all = UserDefaults.standard.dictionary(forKey: key) as? [String: Double] ?? [:]
        all[id] = date.timeIntervalSince1970
        UserDefaults.standard.set(all, forKey: key)
    }

    static func of(_ id: String) -> Date? {
        (UserDefaults.standard.dictionary(forKey: key)?[id] as? Double).map { Date(timeIntervalSince1970: $0) }
    }

    static func forget(_ id: String) {
        guard var all = UserDefaults.standard.dictionary(forKey: key), all.removeValue(forKey: id) != nil else { return }
        UserDefaults.standard.set(all, forKey: key)
    }

    static func ago(_ date: Date, now: Date = .now) -> String {
        let f = RelativeDateTimeFormatter()
        f.dateTimeStyle = .named
        return f.localizedString(for: min(date, now), relativeTo: now)
    }
}
