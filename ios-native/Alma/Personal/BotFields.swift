// What a bot's page, a new bot and an applicant's sheet share: the fields of a
// bot, its face to tap, and the model it runs on.

import SwiftUI

/// The fields of a bot, as they are typed.
struct BotDraft: Equatable, Sendable {
    var name = ""
    var slug = ""
    var avatar = ""
    var color = ""
    var description = ""
    /// Empty: the default model.
    var model = ""
    /// Dollars a day; empty: no limit of its own.
    var budget = ""
    var enabled = true

    init() {}

    init(_ bot: BotProfile) {
        name = bot.name
        slug = bot.slug
        avatar = bot.avatar ?? ""
        color = bot.color ?? ""
        description = bot.description
        model = bot.model ?? ""
        budget = bot.dailyBudgetUsd.map(Self.money) ?? ""
        enabled = bot.enabled
    }

    /// 5 as "5", not "5.0".
    static func money(_ v: Double) -> String {
        v == v.rounded() && abs(v) < 1e9 ? String(Int(v)) : String(v)
    }

    /// The budget typed: nil for none, false when it isn't an amount.
    private var amount: (value: Double?, valid: Bool) {
        let t = budget.trimmingCharacters(in: CharacterSet(charactersIn: "$ \n")).replacingOccurrences(of: ",", with: ".")
        if t.isEmpty { return (nil, true) }
        guard let v = Double(t), v.isFinite, v >= 0 else { return (nil, false) }
        return (v, true)
    }

    /// As it is sent: trimmed, and where a field can't be left like that (no
    /// name, no handle, a budget that is no amount), as it was.
    func over(_ was: BotDraft) -> BotDraft {
        func trim(_ s: String) -> String { s.trimmingCharacters(in: .whitespacesAndNewlines) }
        var d = self
        d.name = trim(name).isEmpty ? was.name : trim(name)
        d.slug = trim(slug).isEmpty ? was.slug : trim(slug)
        d.avatar = trim(avatar)
        d.color = trim(color)
        d.description = trim(description)
        d.model = trim(model)
        d.budget = amount.valid ? amount.value.map(Self.money) ?? "" : was.budget
        return d
    }

    /// `new` came from the computer where `was` stood: what is untouched here
    /// follows it, what is typed stays.
    func rebased(from was: BotDraft, onto new: BotDraft) -> BotDraft {
        func pick<T: Equatable>(_ f: KeyPath<BotDraft, T>) -> T { self[keyPath: f] == was[keyPath: f] ? new[keyPath: f] : self[keyPath: f] }
        var d = BotDraft()
        d.name = pick(\.name)
        d.slug = pick(\.slug)
        d.avatar = pick(\.avatar)
        d.color = pick(\.color)
        d.description = pick(\.description)
        d.model = pick(\.model)
        d.budget = pick(\.budget)
        d.enabled = pick(\.enabled)
        return d
    }

    /// Only what changed, as the computer takes it.
    func patch(from was: BotDraft) -> [String: JSONValue] {
        func orNull(_ s: String) -> JSONValue { s.isEmpty ? .null : .string(s) }
        var out: [String: JSONValue] = [:]
        if name != was.name { out["name"] = .string(name) }
        if slug != was.slug { out["slug"] = .string(slug) }
        if avatar != was.avatar { out["avatar"] = orNull(avatar) }
        if color != was.color { out["color"] = orNull(color) }
        if description != was.description { out["description"] = .string(description) }
        if model != was.model { out["model"] = orNull(model) }
        if budget != was.budget { out["dailyBudgetUsd"] = amount.value.map { .number($0) } ?? .null }
        if enabled != was.enabled { out["enabled"] = .bool(enabled) }
        return out
    }
}

/// The bot's face, large; a tap opens what it can look like below it.
struct BotFaceButton: View {
    let avatar: String
    let color: String
    let seed: String
    var mood: BotMood? = nil
    @Binding var open: Bool

    var body: some View {
        Button {
            Haptics.selection()
            withAnimation(Motion.snappy) { open.toggle() }
        } label: {
            BotAvatarCircle(avatar: avatar, fallback: seed, colorHex: color.isEmpty ? BotAvatarColor.defaultHex : color, size: 76, mood: mood)
                .overlay(alignment: .bottomTrailing) {
                    Image(systemName: open ? "checkmark" : "pencil")
                        .font(.system(size: 11, weight: .bold))
                        .foregroundStyle(Theme.Text.primary)
                        .frame(width: 26, height: 26)
                        .background(Theme.Surface.cell, in: Circle())
                        .overlay(Circle().strokeBorder(Theme.Surface.separator, lineWidth: 0.75))
                        .offset(x: 4, y: 2)
                }
                .padding(6)
                .contentShape(Circle())
        }
        .buttonStyle(.pressable)
        .accessibilityLabel("Avatar")
        .accessibilityValue(open ? "Expanded" : "Collapsed")
        .accessibilityIdentifier("bot-face")
    }
}

/// A field with its name before it, so one that is filled still says what it is.
struct BotField<Content: View>: View {
    let title: LocalizedStringKey
    /// For longer names (the handle, the budget).
    let wide: Bool
    /// More than one line to type in: lined up at the top, for such a field
    /// gives no first line to go by while it is empty.
    let tall: Bool
    @ViewBuilder let content: Content
    @ScaledMetric(relativeTo: .body) private var unit: CGFloat = 1

    init(_ title: LocalizedStringKey, wide: Bool = false, tall: Bool = false, @ViewBuilder content: () -> Content) {
        self.title = title
        self.wide = wide
        self.tall = tall
        self.content = content()
    }

    var body: some View {
        HStack(alignment: tall ? .top : .firstTextBaseline, spacing: SettingsGrid.rowGapX) {
            Text(title)
                .foregroundStyle(Theme.Text.primary)
                .lineLimit(1)
                .minimumScaleFactor(0.7)
                .frame(width: (wide ? 104 : 64) * min(unit, 1.6), alignment: .leading)
                .accessibilityHidden(true)
            content
                .foregroundStyle(Theme.Text.primary)
                .frame(maxWidth: .infinity, alignment: .leading)
                .accessibilityLabel(title)
        }
    }
}

/// What the bot runs on, and the list behind it.
struct BotModelRow: View {
    @AppEnvironment private var app
    @Binding var model: String

    var body: some View {
        NavigationLink {
            BotModelPicker(model: $model)
        } label: {
            BotField("Model") {
                Text(model.isEmpty ? String(localized: "Default model") : BackgroundModel.name(model, in: app.models))
                    .foregroundStyle(model.isEmpty ? Theme.Text.secondary : Theme.Text.primary)
                    .lineLimit(1)
                    .truncationMode(.middle)
            }
        }
        .accessibilityIdentifier("bot-model")
    }
}

/// The models a bot can run on, agents too; first the default one.
struct BotModelPicker: View {
    @AppEnvironment private var app
    @Environment(\.dismiss) private var dismiss
    @Binding var model: String
    @State private var query = ""

    var body: some View {
        let shared = ModelPickerView.sharedNames(app.models)
        let groups = ModelPickerView.groups(app.models, favorites: app.settings.favoriteModels, query: query)
        List {
            if query.isEmpty {
                Section {
                    row(String(localized: "Default model"), detail: app.settings.defaultModel.map { BackgroundModel.name($0, in: app.models) }, chosen: model.isEmpty) { pick("") }
                    // Chosen once, and no longer offered.
                    if !model.isEmpty, !app.models.contains(where: { $0.id == model }) {
                        row(BackgroundModel.name(model, in: app.models), detail: nil, chosen: true) { dismiss() }
                    }
                }
            }
            ForEach(groups, id: \.key) { group in
                Section(group.title) {
                    ForEach(group.models) { m in
                        let text = ModelPickerView.rowText(m, shared: shared)
                        row(text.title, detail: text.detail, chosen: m.id == model) { pick(m.id) }
                    }
                }
            }
        }
        .overlay {
            if groups.isEmpty, !query.isEmpty { ContentUnavailableView.search(text: query) }
        }
        .listStyle(.insetGrouped)
        .scrollContentBackground(.hidden)
        .background(Theme.Surface.grouped)
        .searchable(text: $query, prompt: "Search models")
        .navigationTitle("Model")
        .navigationBarTitleDisplayMode(.inline)
        .task { await app.refreshModels() }
    }

    private func pick(_ id: String) {
        Haptics.selection()
        model = id
        dismiss()
    }

    private func row(_ title: String, detail: String?, chosen: Bool, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            HStack(spacing: SettingsGrid.rowGapX) {
                VStack(alignment: .leading, spacing: SettingsGrid.sampleGapY) {
                    Text(title).foregroundStyle(Theme.Text.primary).lineLimit(2)
                    if let detail {
                        Text(detail).font(.caption).foregroundStyle(Theme.Text.secondary).lineLimit(1).truncationMode(.middle)
                    }
                }
                Spacer(minLength: SettingsGrid.trailingMinX)
                Image(systemName: "checkmark")
                    .font(.body.weight(.semibold))
                    .foregroundStyle(Theme.accent)
                    .opacity(chosen ? 1 : 0)
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(chosen ? .isSelected : [])
    }
}
