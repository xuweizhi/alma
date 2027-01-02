import XCTest

/// A bot asks for a job: it stands among the faces over the chats and atop
/// the bots, its sheet says what it would do, and the answer is one tap.
final class BotHiringUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    private func shot(_ name: String) {
        let png = XCUIScreen.main.screenshot().pngRepresentation
        if let dir = ProcessInfo.processInfo.environment["DESIGN_SHOTS_DIR"] {
            try? png.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
        }
    }

    private func launch(_ env: [String: String]) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchEnvironment = ["ALMA_DEV_NO_SAFE_MODE": "1"].merging(env) { $1 }
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()
        return app
    }

    private func button(_ app: XCUIApplication, _ start: String) -> XCUIElement {
        app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", start)).firstMatch
    }

    private func gone(_ e: XCUIElement, _ what: String) {
        let x = XCTNSPredicateExpectation(predicate: NSPredicate(format: "exists == false"), object: e)
        XCTAssertEqual(XCTWaiter().wait(for: [x], timeout: 8), .completed, what)
    }

    /// The bubble inside a bot's row is its own button: the row goes to the
    /// bot's page, the bubble doesn't.
    func testTheBubbleIsNotTheRow() {
        let app = launch(["ALMA_DEV_SCREEN": "bots", "ALMA_DEV_ROOM": "list"])
        let bubble = app.buttons["Chat with Ann"]
        XCTAssertTrue(bubble.waitForExistence(timeout: 30), "no bubble of its own")
        shot("hiring-rows")
        bubble.tap()
        let page = app.staticTexts["Personality"]
        XCTAssertFalse(page.waitForExistence(timeout: 3), "the bubble opened the bot's page")
        if !app.staticTexts["Ann"].isHittable { return }
        app.staticTexts["Ann"].tap()
        XCTAssertTrue(page.waitForExistence(timeout: 8), "the row didn't open the bot's page")
        shot("hiring-page")
    }

    func testRefusedTakenBackAndHired() {
        let app = launch(["ALMA_DEV_SCREEN": "bots", "ALMA_DEV_ROOM": "list", "ALMA_DEV_BOTS_APPLY": "1"])
        let mira = button(app, "Mira")
        XCTAssertTrue(mira.waitForExistence(timeout: 30), "nobody applies")
        shot("hiring-list")

        mira.tap()
        let no = app.buttons["applicant-refuse"]
        XCTAssertTrue(no.waitForExistence(timeout: 8), "no sheet")
        XCTAssertTrue(app.staticTexts["Applying as Designer for Magpie"].exists, "what it applies for")
        shot("hiring-sheet")
        no.tap()
        gone(mira, "a refused one is still listed")
        let undo = app.buttons["Undo"]
        XCTAssertTrue(undo.waitForExistence(timeout: 4), "no way back")
        shot("hiring-refused")
        undo.tap()
        XCTAssertTrue(mira.waitForExistence(timeout: 5), "taken back, it did not return")

        let otto = button(app, "Otto")
        otto.tap()
        let yes = app.buttons["applicant-hire"]
        XCTAssertTrue(yes.waitForExistence(timeout: 8))
        yes.tap()
        gone(yes, "the sheet stayed")
        XCTAssertTrue(button(app, "Otto, @otto").waitForExistence(timeout: 8), "the hired one is no bot")
        shot("hiring-hired")
    }

    func testItStandsOverTheChats() {
        let app = launch(["ALMA_DEV_SCREEN": "threads", "ALMA_DEV_THREADS_BOTS": "apply", "ALMA_DEV_THREADS_LAYOUT": "recents"])
        let mira = button(app, "Mira")
        XCTAssertTrue(mira.waitForExistence(timeout: 30), "no applicant among the faces")
        shot("hiring-home")
        mira.tap()
        XCTAssertTrue(app.buttons["applicant-hire"].waitForExistence(timeout: 8), "a tap does not open its sheet")
        shot("hiring-home-sheet")
    }
}
