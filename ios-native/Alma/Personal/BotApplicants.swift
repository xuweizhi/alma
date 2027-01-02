// Bots that ask for a job. Once a day the computer looks at the chats and the
// agents' sessions of each project, works out which role is missing there and
// has a bot apply for it (POST /api/bot-recruiting/look asks for a look now).
// Hired, the bot is made and says hello in a chat of its own; not needed, it
// is never made and that position isn't applied for again.

import SwiftUI

/// What an applicant would take on: "design engineer of Magpie".
struct BotApplication: Equatable, Sendable {
    /// The project's name; empty when it is for the user's work as a whole.
    var project: String
    var role: String
    /// The position, in the user's language.
    var title: String
    var duties: [String]

    init?(_ j: JSONValue) {
        guard j.object != nil else { return nil }
        project = (j["project"]?.string ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        role = j["role"]?.string ?? ""
        title = (j["title"]?.string ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        duties = (j["duties"]?.array ?? []).compactMap(\.string)
            .map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }.filter { !$0.isEmpty }
    }
}

/// Where the computer's look for open positions stands.
struct BotRecruiting: Equatable, Sendable {
    var enabled: Bool
    var looking: Bool
    /// How the last look ended: applied, none, quiet, no_model, failed.
    var outcome: String

    init?(_ j: JSONValue) {
        guard j.object != nil else { return nil }
        enabled = j["enabled"]?.bool ?? true
        looking = j["looking"]?.bool ?? false
        outcome = j["outcome"]?.string ?? ""
    }

    /// What to say of a look the reader asked for; nil when an applicant came,
    /// who says it for themselves.
    var said: LocalizedStringKey? {
        switch outcome {
        case "none", "quiet": "No open positions right now"
        case "no_model": "Pick a model first, so Alma can look at your projects"
        case "failed": "Couldn't look at your projects. Try again later."
        default: nil
        }
    }
}

extension BotProposal {
    /// The position applied for; a bot proposed without one is known by name.
    var position: String { application.flatMap { $0.title.isEmpty ? nil : $0.title } ?? name }

    /// "Applying as Design engineer for Magpie".
    var applyingAs: String {
        guard let project = application?.project, !project.isEmpty else {
            return String(format: String(localized: "Applying as %@"), position)
        }
        return String(format: String(localized: "Applying as %1$@ for %2$@"), position, project)
    }

    /// The same where the row already says whose it is: "Design engineer for Magpie".
    var forWhat: String {
        guard let project = application?.project, !project.isEmpty else { return position }
        return String(format: String(localized: "%1$@ for %2$@"), position, project)
    }

    /// What was changed on the sheet before hiring; nothing when nothing was.
    func overrides(_ own: BotDraft) -> [String: JSONValue] {
        var was = BotDraft()
        was.name = name
        was.avatar = avatar ?? ""
        was.color = color ?? ""
        was.description = description
        was.model = model ?? ""
        return own.over(was).patch(from: was)
    }
}

extension AlmaAPI {
    /// approve, deny, or reopen (a "not needed" taken back). Answers with the
    /// bot that was hired.
    @discardableResult
    func decideBotProposal(_ id: String, decision: String, overrides: [String: JSONValue] = [:]) async throws -> BotProfile? {
        let enc = id.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? id
        var body: [String: JSONValue] = ["decision": .string(decision)]
        if !overrides.isEmpty { body["overrides"] = .object(overrides) }
        let j = try check(await backend.post("/api/bots/proposals/\(enc)", json: .object(body))).json
        return j?["bot"].flatMap(BotProfile.init)
    }

    func lookForPositions() async throws -> BotRecruiting? {
        try check(await backend.post("/api/bot-recruiting/look", json: .object([:]))).json.flatMap(BotRecruiting.init)
    }
}

extension BotsModel {
    /// Hired: the bot is made, and its chat is where it has said hello.
    /// Returns that chat.
    func hire(_ p: BotProposal, overrides: [String: JSONValue] = [:], api: AlmaAPI) async throws -> String? {
        let made = try await api.decideBotProposal(p.id, decision: "approve", overrides: overrides)
        _ = dropProposal(p.id)
        if let made { put(made) }
        scheduleRefresh(api)
        guard let made else { return nil }
        if let chat = made.dmThreadId { return chat }
        return try? await api.openBotDM(made.id)
    }

    /// Not needed: gone at once, with a moment to take it back. An answer that
    /// doesn't reach the computer brings the applicant back, and says so.
    func refuse(_ p: BotProposal, api: AlmaAPI?, said: @escaping (UndoNote) -> Void) {
        guard let api else { return }
        let before = dropProposal(p.id)
        Task {
            do {
                try await api.decideBotProposal(p.id, decision: "deny")
                // A computer that predates the look can't take it back.
                let undo: (() -> Void)? = recruiting == nil ? nil : { [weak self] in
                    self?.putBack(p.id, from: before)
                    Task {
                        do {
                            try await api.decideBotProposal(p.id, decision: "reopen")
                        } catch {
                            _ = self?.dropProposal(p.id)
                            said(UndoNote(text: error.localizedDescription, undo: nil))
                        }
                        self?.scheduleRefresh(api)
                    }
                }
                said(UndoNote(text: String(format: String(localized: "%@ won't ask again"), p.name), undo: undo))
            } catch {
                putBack(p.id, from: before)
                said(UndoNote(text: error.localizedDescription, undo: nil))
            }
            scheduleRefresh(api)
        }
    }
}

// MARK: - The applicant's sheet

/// Who it is, what it applies for and why, what it would do; then hire it or
/// not. Closed without an answer, it goes on waiting.
struct BotApplicantSheet: View {
    @AppEnvironment private var app
    @Environment(\.dismiss) private var dismiss
    let proposal: BotProposal
    /// Told of the new bot's chat as the sheet closes.
    var onHired: (String) -> Void = { _ in }
    var onRefused: (UndoNote) -> Void = { _ in }

    @State private var draft: BotDraft
    @State private var lookOpen = false
    @State private var busy = false
    @State private var error: String?

    init(proposal: BotProposal, onHired: @escaping (String) -> Void = { _ in }, onRefused: @escaping (UndoNote) -> Void = { _ in }) {
        self.proposal = proposal
        self.onHired = onHired
        self.onRefused = onRefused
        var d = BotDraft()
        d.name = proposal.name
        d.avatar = proposal.avatar ?? ""
        d.color = proposal.color ?? ""
        d.description = proposal.description
        d.model = proposal.model ?? ""
        _draft = State(initialValue: d)
    }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    VStack(spacing: 14) {
                        BotFaceButton(avatar: draft.avatar, color: draft.color, seed: proposal.slug, open: $lookOpen)
                        Text(proposal.applyingAs)
                            .font(.title3.weight(.semibold))
                            .foregroundStyle(Theme.Text.primary)
                            .multilineTextAlignment(.center)
                            .fixedSize(horizontal: false, vertical: true)
                            .accessibilityAddTraits(.isHeader)
                    }
                    .frame(maxWidth: .infinity)
                    .listRowInsets(EdgeInsets(top: 4, leading: 8, bottom: 0, trailing: 8))
                    .listRowBackground(Color.clear)
                }
                if lookOpen {
                    Section { BotAvatarPickerView(avatar: $draft.avatar, color: $draft.color, seed: proposal.slug, preview: false) }
                }
                if !proposal.reason.isEmpty {
                    Section {
                        Text(proposal.reason)
                            .font(.callout)
                            .foregroundStyle(Theme.Palette.foreground2)
                            .textSelection(.enabled)
                    }
                }
                if let duties = proposal.application?.duties, !duties.isEmpty {
                    Section("What it will do") {
                        VStack(alignment: .leading, spacing: 10) {
                            ForEach(Array(duties.enumerated()), id: \.offset) { _, duty in
                                HStack(alignment: .firstTextBaseline, spacing: 10) {
                                    Circle().fill(Theme.Text.tertiary).frame(width: 4, height: 4)
                                        .alignmentGuide(.firstTextBaseline) { $0[VerticalAlignment.center] + 4 }
                                    Text(duty).font(.callout).foregroundStyle(Theme.Text.primary)
                                }
                                .accessibilityElement(children: .combine)
                            }
                        }
                        .padding(.vertical, 4)
                    }
                }
                Section {
                    BotField("Name") { TextField("Name", text: $draft.name).accessibilityIdentifier("applicant-name") }
                    BotField("Bot role", tall: true) { TextField("What it is good at", text: $draft.description, axis: .vertical).lineLimit(1...5) }
                    BotModelRow(model: $draft.model)
                }
            }
            // The face stands right under the bar, and the cards are as wide
            // as the answers below them on every phone.
            .contentMargins(.top, 4, for: .scrollContent)
            .contentMargins(.horizontal, SettingsGrid.pageMarginX, for: .scrollContent)
            .softScrollEdges()
            .scrollDismissesKeyboard(.interactively)
            .scrollContentBackground(.hidden)
            .background(Theme.Surface.grouped)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Close", systemImage: "xmark") { dismiss() }
                }
            }
            .bottomBand(page: Theme.Surface.grouped) { answers }
        }
        // Answered on another device meanwhile.
        .onChange(of: app.bots.pendingProposals.contains { $0.id == proposal.id }) { _, waiting in
            if !waiting, !busy { dismiss() }
        }
    }

    private var answers: some View {
        VStack(spacing: 10) {
            if let error {
                Text(error).font(.footnote).foregroundStyle(Theme.Text.destructive)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            HStack(spacing: 12) {
                Button { refuse() } label: {
                    Text("Not needed").foregroundStyle(Theme.Text.primary)
                        .frame(maxWidth: .infinity).frame(height: 50)
                        .background(Theme.Palette.pillHover, in: Capsule())
                }
                .accessibilityIdentifier("applicant-refuse")
                Button { hire() } label: {
                    ZStack {
                        Text("Hire").opacity(busy ? 0 : 1)
                        if busy { ProgressView().tint(Theme.Palette.primaryForeground) }
                    }
                    .foregroundStyle(Theme.Palette.primaryForeground)
                    .frame(maxWidth: .infinity).frame(height: 50)
                    .background(Theme.accent, in: Capsule())
                }
                .accessibilityIdentifier("applicant-hire")
            }
            .font(.body.weight(.semibold))
            .buttonStyle(.pressable)
            .disabled(busy)
        }
        .padding(.horizontal, SettingsGrid.pageMarginX)
        .padding(.top, 10)
        .padding(.bottom, 8)
    }

    private func hire() {
        guard let api = app.api else { return }
        Haptics.impact(.light)
        busy = true
        error = nil
        Task {
            defer { busy = false }
            do {
                let chat = try await app.bots.hire(proposal, overrides: proposal.overrides(draft), api: api)
                dismiss()
                if let chat { onHired(chat) }
            } catch {
                Haptics.notify(.error)
                self.error = error.localizedDescription
            }
        }
    }

    private func refuse() {
        Haptics.selection()
        dismiss()
        app.bots.refuse(proposal, api: app.api, said: onRefused)
    }
}

// MARK: - In the Bots page

/// An applicant in the list of bots: its face, its name and what it is for.
struct BotApplicantRow: View {
    let proposal: BotProposal

    var body: some View {
        HStack(spacing: SettingsGrid.rowGapX) {
            BotAvatarCircle(avatar: proposal.avatar, fallback: proposal.slug, colorHex: proposal.color, size: 36)
            VStack(alignment: .leading, spacing: SettingsGrid.subtitleGapY) {
                Text(proposal.name).foregroundStyle(Theme.Text.primary).lineLimit(1)
                Text(proposal.forWhat).font(.footnote).foregroundStyle(Theme.Text.secondary).lineLimit(2)
            }
            Spacer(minLength: SettingsGrid.trailingMinX)
            Text("View")
                .font(.subheadline.weight(.medium))
                .foregroundStyle(Theme.Text.primary)
                .padding(.horizontal, 14)
                .frame(height: 30)
                .background(Theme.Palette.pillHover, in: Capsule())
                .accessibilityHidden(true)
        }
        .contentShape(Rectangle())
        .accessibilityElement(children: .combine)
    }
}

/// Whether bots may apply by themselves, and a look right now.
struct BotPositionsSection: View {
    @AppEnvironment private var app
    /// A look was asked for here: its end is told here too.
    @State private var asked = false
    @State private var said: LocalizedStringKey?

    var body: some View {
        if let recruiting = app.bots.recruiting {
            Section {
                Toggle("Let bots apply", isOn: Binding(get: { recruiting.enabled }, set: { on in
                    Haptics.selection()
                    app.setBotApplications(on)
                }))
                .toggleStyle(.almaSwitch)
                .accessibilityIdentifier("bots-let-apply")
                Button { look() } label: {
                    HStack(spacing: SettingsGrid.inlineGapX) {
                        Text(recruiting.looking ? "Looking…" : "Look for open positions")
                            .foregroundStyle(recruiting.looking ? Theme.Text.secondary : Theme.Text.primary)
                        Spacer(minLength: SettingsGrid.trailingMinX)
                        if recruiting.looking { ProgressView() }
                    }
                    .contentShape(Rectangle())
                }
                .disabled(recruiting.looking)
                .accessibilityIdentifier("bots-look")
            } header: {
                Text("Open positions")
            } footer: {
                Text(said ?? "Once a day Alma looks at what your projects need, and a bot asks to take it on")
            }
            .onChange(of: recruiting.looking) { _, looking in
                guard !looking, asked else { return }
                asked = false
                said = app.bots.recruiting?.said
            }
        }
    }

    private func look() {
        guard let api = app.api else { return }
        Haptics.selection()
        asked = true
        said = nil
        Task {
            do {
                let status = try await api.lookForPositions()
                app.bots.noteLook(status)
                // Over before it began: nothing new to read, or no model.
                if let status, !status.looking {
                    asked = false
                    said = status.said
                }
                app.bots.scheduleRefresh(api)
            } catch {
                asked = false
                said = "Couldn't look at your projects. Try again later."
            }
        }
    }
}
