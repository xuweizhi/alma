import XCTest

/// Alma's own conversation has no tools row: what the row offers in any
/// other chat is in its + menu (GitHub: #1815).
/// ALMA_DEV_THREADS_PERSONAL draws the chat as Alma's own,
/// ALMA_DEV_CONTEXT brings a reasoning model.
final class PersonalPlusMenuUITests: XCTestCase {
    override func setUp() { continueAfterFailure = false }

    private func shot(_ app: XCUIApplication, _ name: String) {
        let a = XCTAttachment(screenshot: app.screenshot())
        a.name = name
        a.lifetime = .keepAlways
        add(a)
    }

    func testThePlusMenuHasTheTools() {
        let app = XCUIApplication()
        app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launchEnvironment = ["ALMA_DEV_SCREEN": "threads", "ALMA_DEV_NO_SAFE_MODE": "1",
                                 "ALMA_DEV_THREADS_OPEN": "c2", "ALMA_DEV_CONTEXT": "40",
                                 "ALMA_DEV_TOOL_MODE": "ask", "ALMA_DEV_THREADS_PERSONAL": "1"]
        app.launch()
        let plus = app.buttons["Attach"]
        XCTAssertTrue(plus.waitForExistence(timeout: 30))
        sleep(2)
        plus.tap()
        sleep(1)
        shot(app, "personal-plus")
        for row in ["Change Model", "Thinking effort", "Permission mode", "Skills"] {
            XCTAssertTrue(app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", row)).firstMatch.exists, "no \(row)")
        }
        app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "Thinking effort")).firstMatch.tap()
        XCTAssertTrue(app.buttons["Low"].waitForExistence(timeout: 5))
        sleep(1)
        shot(app, "personal-effort")
    }
}
