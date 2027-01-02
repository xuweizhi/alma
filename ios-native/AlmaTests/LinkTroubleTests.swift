import XCTest
@testable import Alma

/// What the phone says when it can't reach the computer (GitHub: #1798).
@MainActor
final class LinkTroubleTests: XCTestCase {
    func testThePhonesOwnNetworkIsNeverTheComputerBeingAway() {
        for presence in [PairingPresence.online, .offline, nil] {
            for blocks in [true, false] {
                XCTAssertEqual(LinkTrouble.settle(phoneOnline: false, presence: presence, signInBlocks: blocks), .phoneOffline)
            }
        }
    }

    func testOnlyTheRelaysAnswerSaysTheComputerIsAway() {
        XCTAssertEqual(LinkTrouble.settle(phoneOnline: true, presence: .offline, signInBlocks: false), .computerAway)
        XCTAssertEqual(LinkTrouble.settle(phoneOnline: nil, presence: .offline, signInBlocks: false), .computerAway)
        XCTAssertNil(LinkTrouble.settle(phoneOnline: true, presence: nil, signInBlocks: false))
        XCTAssertNil(LinkTrouble.settle(phoneOnline: true, presence: .online, signInBlocks: false))
        // Its sign-in ran out: that has words of its own.
        XCTAssertNil(LinkTrouble.settle(phoneOnline: true, presence: .offline, signInBlocks: true))
    }

    func testItIsOverOnlyWhenThatIsKnown() {
        XCTAssertTrue(LinkTrouble.over(.phoneOffline, phoneOnline: true, presence: nil))
        XCTAssertFalse(LinkTrouble.over(.phoneOffline, phoneOnline: nil, presence: nil))
        XCTAssertFalse(LinkTrouble.over(.phoneOffline, phoneOnline: false, presence: nil))
        XCTAssertTrue(LinkTrouble.over(.computerAway, phoneOnline: true, presence: .online))
        XCTAssertFalse(LinkTrouble.over(.computerAway, phoneOnline: true, presence: .offline))
        XCTAssertFalse(LinkTrouble.over(.computerAway, phoneOnline: true, presence: nil))
        XCTAssertFalse(LinkTrouble.over(nil, phoneOnline: true, presence: .online))
    }

    func testOneUnansweredProbeTakesNothingBack() {
        let app = AppModel()
        app.takeTrouble(phoneOnline: true, presence: .offline)
        XCTAssertEqual(app.trouble, .computerAway)
        app.takeTrouble(phoneOnline: true, presence: nil)
        XCTAssertEqual(app.trouble, .computerAway)
        app.takeTrouble(phoneOnline: false, presence: nil)
        XCTAssertEqual(app.trouble, .phoneOffline)
        app.takeTrouble(phoneOnline: true, presence: nil)
        XCTAssertNil(app.trouble)
        app.takeTrouble(phoneOnline: true, presence: .offline)
        app.takeTrouble(phoneOnline: true, presence: .online)
        XCTAssertNil(app.trouble)
    }

    func testLastOnlineIsKeptPerComputer() {
        let a = "test-\(UUID().uuidString)", b = "test-\(UUID().uuidString)"
        defer { LastOnline.forget(a); LastOnline.forget(b) }
        XCTAssertNil(LastOnline.of(a))
        let then = Date(timeIntervalSince1970: 1_798_000_000)
        LastOnline.note(a, at: then)
        XCTAssertEqual(LastOnline.of(a), then)
        XCTAssertNil(LastOnline.of(b))
        LastOnline.forget(a)
        XCTAssertNil(LastOnline.of(a))
        // A clock set back never says "in 5 minutes".
        XCTAssertEqual(LastOnline.ago(then.addingTimeInterval(300), now: then), LastOnline.ago(then, now: then))
    }

    func testTheWords() {
        XCTAssertNil(LinkTrouble.phoneOffline.caption(lastOnline: .now))
        let c = LinkTrouble.computerAway
        XCTAssertTrue(c.title(computer: "Studio").contains("Studio"))
        XCTAssertFalse(c.caption(lastOnline: nil)!.contains("\n"))
        XCTAssertTrue(c.caption(lastOnline: .now.addingTimeInterval(-7200))!.contains("\n"))
        for lang in ["zh-Hans", "zh-Hant", "ko"] {
            let bundle = Bundle(path: Bundle.main.path(forResource: lang, ofType: "lproj")!)!
            for key in ["No internet on this phone", " · Reconnects by itself", "The computer is offline", "%@ is offline",
                        "Check that it's on and awake, connected to the internet, and running Alma.", "Last online %@",
                        "Offline · last online %@", "Loads once this phone is online again", "Loads once the computer is back online"] {
                XCTAssertNotEqual(bundle.localizedString(forKey: key, value: "-", table: nil), "-", "\(lang): \(key)")
            }
        }
    }
}
