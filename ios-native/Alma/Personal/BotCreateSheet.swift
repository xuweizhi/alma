// A new bot: a role to start from with one tap, a face, a name, what it does
// and what it runs on. Nothing but the name has to be filled in.

import SwiftUI

/// What the form holds. A role to start from fills only what is empty, or what
/// the last one filled: a name somebody typed stays.
struct BotNewForm: Equatable {
    var draft = BotDraft()
    private(set) var template: BotTemplate?
    private(set) var role: BotRole?
    /// The look it opened with, and what was filled in since.
    private var blank = BotDraft()
    private var filled = BotDraft()

    init(avatar: String, color: String) {
        draft.avatar = avatar
        draft.color = color
        blank = draft
        filled = draft
    }

    static func random() -> BotNewForm {
        let face = BotAvatarSpec(shape: BotAvatarShape.allCases.randomElement() ?? .orb, expr: .calm, custom: "").token
        return BotNewForm(avatar: face, color: BotAvatarColor.palette.randomElement()?.hex ?? BotAvatarColor.defaultHex)
    }

    /// Picked again, it is let go.
    mutating func pick(_ t: BotTemplate) {
        role = nil
        template = template?.id == t.id ? nil : t
        var d = blank
        if let t = template {
            d.name = t.name
            d.description = t.summary
            d.avatar = t.avatar ?? blank.avatar
            d.color = t.color ?? blank.color
            d.model = t.model ?? ""
        }
        fill(d)
    }

    mutating func pick(_ r: BotRole) {
        template = nil
        role = role == r ? nil : r
        var d = blank
        if let r = role {
            d.name = r.name
            d.description = r.summary
        }
        fill(d)
    }

    /// The role file went with its repository.
    mutating func drop(missingFrom files: BotRoleFiles) {
        if let r = role, !files.roles.contains(r) { role = nil }
    }

    private mutating func fill(_ d: BotDraft) {
        func put(_ f: WritableKeyPath<BotDraft, String>) {
            if draft[keyPath: f].isEmpty || draft[keyPath: f] == filled[keyPath: f] { draft[keyPath: f] = d[keyPath: f] }
        }
        put(\.name)
        put(\.description)
        put(\.avatar)
        put(\.color)
        put(\.model)
        filled = d
    }

    var ready: Bool { !draft.name.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }

    /// What the new bot is made from; empty fields are the computer's to fill.
    var body: [String: JSONValue] {
        var none = BotDraft()
        none.budget = draft.budget
        var out = draft.over(none).patch(from: none)
        if template == nil, let role { out["role"] = .string(role.file) }
        return out
    }
}

struct CreateBotSheet: View {
    @AppEnvironment private var app
    @Environment(\.dismiss) private var dismiss
    /// Told of the new bot as the sheet closes: a room adds it as a member.
    var onCreated: (BotProfile) -> Void = { _ in }

    @State private var form = BotNewForm.random()
    @State private var files = BotRoleFiles()
    @State private var lookOpen = false
    @State private var advanced = false
    @State private var busy = false
    @State private var error: String?

    var body: some View {
        NavigationStack {
            Form {
                if !app.bots.templates.isEmpty {
                    Section {
                        templates
                            .listRowInsets(EdgeInsets())
                            .listRowBackground(Color.clear)
                    }
                }
                Section {
                    BotFaceButton(avatar: form.draft.avatar, color: form.draft.color, seed: "new", open: $lookOpen)
                        .frame(maxWidth: .infinity)
                        .listRowInsets(EdgeInsets())
                        .listRowBackground(Color.clear)
                }
                if lookOpen {
                    Section { BotAvatarPickerView(avatar: $form.draft.avatar, color: $form.draft.color, seed: "new", preview: false) }
                }
                Section {
                    BotField("Name") {
                        TextField("Name", text: $form.draft.name).accessibilityIdentifier("bot-name")
                    }
                    BotField("Bot role", tall: true) {
                        TextField("What it is good at", text: $form.draft.description, axis: .vertical).lineLimit(1...5)
                    }
                    BotModelRow(model: $form.draft.model)
                } footer: {
                    if let error { Text(error).foregroundStyle(Theme.Text.destructive) }
                }
                Section {
                    FoldRow("Advanced", isExpanded: $advanced) {
                        BotField("Handle", wide: true) {
                            TextField("Optional", text: $form.draft.slug)
                                .textInputAutocapitalization(.never).autocorrectionDisabled()
                        }
                        if !files.roles.isEmpty || files.repositories != nil {
                            NavigationLink {
                                BotRolePicker(files: $files, picked: form.role) { form.pick($0) }
                            } label: {
                                LabeledContent("Role file", value: form.role?.name ?? "")
                            }
                        }
                    }
                }
            }
            .contentMargins(.top, 4, for: .scrollContent)
            .scrollDismissesKeyboard(.interactively)
            .scrollContentBackground(.hidden)
            .background(Theme.Surface.grouped)
            .navigationTitle("New Bot")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } }
                ToolbarItem(placement: .confirmationAction) {
                    if busy {
                        ProgressView()
                    } else {
                        Button { create() } label: {
                            // The bar's own glass doesn't dim a disabled title.
                            Text("Create").foregroundStyle(form.ready ? Theme.Text.primary : Theme.Text.tertiary)
                        }
                            .disabled(!form.ready)
                            .accessibilityIdentifier("bot-create")
                    }
                }
            }
        }
        .presentationDetents([.large])
        .interactiveDismissDisabled(busy)
        .task {
            guard let api = app.api, let found = try? await api.botRoles() else { return }
            files = found
        }
        .onChange(of: files) { form.drop(missingFrom: files) }
        #if DEBUG
        // ALMA_DEV_BOT_NEW=template|look|advanced: the shot rig's states of the form.
        .task {
            guard let to = ProcessInfo.processInfo.environment["ALMA_DEV_BOT_NEW"] else { return }
            try? await Task.sleep(for: .milliseconds(600))
            switch to {
            case "template": if let t = app.bots.templates.first { form.pick(t) }
            case "look": lookOpen = true
            case "advanced": advanced = true
            default: break
            }
        }
        #endif
    }

    private var templates: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(alignment: .top, spacing: 4) {
                ForEach(app.bots.templates) { t in
                    let on = form.template?.id == t.id
                    Button {
                        Haptics.selection()
                        withAnimation(Motion.snappy) { form.pick(t) }
                    } label: {
                        VStack(spacing: 7) {
                            BotAvatarCircle(avatar: t.avatar, fallback: t.id, colorHex: t.color, size: 44)
                            Text(t.name)
                                .font(.caption)
                                .foregroundStyle(on ? Theme.Text.primary : Theme.Text.secondary)
                                .lineLimit(1)
                                .minimumScaleFactor(0.85)
                        }
                        .frame(width: 76)
                        .padding(.vertical, 10)
                        .background(on ? Theme.Palette.pillHover : .clear, in: RoundedRectangle(cornerRadius: 16, style: .continuous))
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.pressable)
                    .accessibilityAddTraits(on ? .isSelected : [])
                }
            }
        }
        // The strip runs to the screen's edges, whatever the page's margins.
        .scrollClipDisabled()
    }

    private func create() {
        guard let api = app.api, form.ready, !busy else { return }
        busy = true
        error = nil
        Task {
            defer { busy = false }
            do {
                let made = if let t = form.template {
                    try await api.createBotFromTemplate(t.id, own: form.body)
                } else {
                    try await api.createBot(.object(form.body))
                }
                app.bots.put(made)
                app.bots.scheduleRefresh(api)
                dismiss()
                onCreated(made)
            } catch {
                Haptics.notify(.error)
                self.error = error.localizedDescription
            }
        }
    }
}
