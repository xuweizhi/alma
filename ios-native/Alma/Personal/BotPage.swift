// A bot's page: its face and its chat, what it is called and does, what it
// runs on, then the pages behind it (personality, routines, memory, chats).
// Everything saves by itself (AutoSave); what is seldom changed is under
// Advanced.

import SwiftUI

struct BotDetailView: View {
    @AppEnvironment private var app
    @Environment(\.dismiss) private var dismiss
    let bot: BotProfile
    var onOpenThread: (() -> Void)? = nil

    @State private var draft: AutoSave<BotDraft>
    @State private var soul = AutoSave("")
    @State private var user = AutoSave("")
    @State private var page: BotPageModel
    @State private var groups: [BotGroupMembership] = []
    @State private var channels: [BotChannelBinding]
    /// Why the bot's own files couldn't be read.
    @State private var unread: String?
    @State private var lookOpen = false
    @State private var advanced = false
    @State private var busy = false
    @State private var errorText: String?
    @State private var confirmDelete = false
    @FocusState private var typing: Bool
    #if DEBUG
    @State private var devPage: String?
    #endif

    init(bot: BotProfile, onOpenThread: (() -> Void)? = nil) {
        self.bot = bot
        self.onOpenThread = onOpenThread
        let d = BotDraft(bot)
        _draft = State(initialValue: AutoSave(d, saved: d, tidy: { $0.over($1) }, merge: { $0.rebased(from: $1, onto: $2) }))
        _channels = State(initialValue: bot.channels)
        _page = State(initialValue: BotPageModel(botId: bot.id, isDefault: bot.isDefault, proactive: bot.proactive))
    }

    private var title: String { draft.saved?.name ?? bot.name }

    var body: some View {
        Form {
            Section {
                VStack(spacing: 14) {
                    BotFaceButton(avatar: draft.now.avatar, color: draft.now.color, seed: bot.slug, mood: app.botMood(bot), open: $lookOpen)
                    Button { openDM() } label: {
                        Label("Open 1:1 Chat", systemImage: "bubble.left")
                            .font(.subheadline.weight(.semibold))
                            .foregroundStyle(Theme.Text.primary)
                            .padding(.horizontal, 18)
                            .frame(height: 40)
                            .background(Theme.Palette.pillHover, in: Capsule())
                    }
                    .buttonStyle(.pressable)
                    .disabled(busy || !draft.now.enabled)
                    .opacity(draft.now.enabled ? 1 : 0.5)
                    .accessibilityIdentifier("bot-chat")
                    if let errorText {
                        Text(errorText).font(.footnote).foregroundStyle(Theme.Text.destructive)
                    }
                }
                .frame(maxWidth: .infinity)
                .listRowInsets(EdgeInsets())
                .listRowBackground(Color.clear)
            }
            if lookOpen {
                Section { BotAvatarPickerView(avatar: $draft.now.avatar, color: $draft.now.color, seed: bot.slug, preview: false) }
            }

            Section {
                BotField("Name") {
                    TextField("Name", text: $draft.now.name).focused($typing).accessibilityIdentifier("bot-name")
                }
                BotField("Bot role", tall: true) {
                    TextField("What it is good at", text: $draft.now.description, axis: .vertical).lineLimit(1...5).focused($typing)
                }
                BotModelRow(model: $draft.now.model)
            } footer: {
                if let error = draft.error { Text(error).foregroundStyle(Theme.Text.destructive) }
            }

            Section {
                NavigationLink("Personality") { soulPage }
                if page.routinesSupported {
                    NavigationLink { routinesPage } label: {
                        LabeledContent("Routines") { count(page.routines.count) }
                    }
                }
                if page.memorySupported {
                    NavigationLink("Memory") { memoryPage }
                }
                NavigationLink { chatsPage } label: {
                    LabeledContent("Channels") { count(channels.count + groups.count) }
                }
            }

            Section {
                FoldRow("Advanced", isExpanded: $advanced) {
                    BotField("Handle", wide: true) {
                        TextField("Handle", text: $draft.now.slug)
                            .textInputAutocapitalization(.never).autocorrectionDisabled().focused($typing)
                    }
                    BotField("Daily budget", wide: true) {
                        HStack(spacing: 2) {
                            if !draft.now.budget.isEmpty { Text(verbatim: "$").foregroundStyle(Theme.Text.secondary) }
                            TextField("No limit", text: $draft.now.budget).keyboardType(.decimalPad).focused($typing)
                        }
                    }
                    if user.saved != nil {
                        NavigationLink("Who it talks with (USER.md)") { userPage }
                    }
                    if !bot.isDefault {
                        Toggle("Enabled", isOn: $draft.now.enabled).toggleStyle(.almaSwitch)
                    }
                }
            }

            if !bot.isDefault {
                Section {
                    Button("Delete Bot", role: .destructive) { confirmDelete = true }
                        .foregroundStyle(Theme.Text.destructive)
                        .disabled(busy)
                }
            }
        }
        .contentMargins(.top, 4, for: .scrollContent)
        .scrollDismissesKeyboard(.interactively)
        .scrollContentBackground(.hidden)
        .background(Theme.Surface.grouped)
        .navigationTitle(title)
        .navigationBarTitleDisplayMode(.inline)
        .task(id: app.connectionGeneration) {
            connect()
            #if DEBUG
            if devFill() { return }
            #endif
            async let own: Void = loadDetail()
            async let rest: Void = page.load(app.api)
            _ = await (own, rest)
        }
        .refreshable {
            await loadDetail()
            await page.load(app.api)
        }
        // A choice is saved at once, what is typed when it rests.
        .onChange(of: draft.now) { old, new in
            guard new != draft.saved else { return }
            let typed = old.name != new.name || old.slug != new.slug || old.description != new.description || old.budget != new.budget
            draft.touch(after: typed ? .milliseconds(800) : .zero)
        }
        .onChange(of: draft.saved) { if !typing { draft.settle() } }
        .onChange(of: typing) { _, typing in
            guard !typing else { return }
            draft.flush()
            draft.settle()
        }
        .onDisappear { flush() }
        .onReceive(NotificationCenter.default.publisher(for: UIApplication.willResignActiveNotification)) { _ in flush() }
        .confirmationDialog(botDeleteTitle(title), isPresented: $confirmDelete, titleVisibility: .visible) {
            Button("Delete Bot", role: .destructive) { deleteBot() }
        } message: {
            Text(botDeleteMessage)
        }
        #if DEBUG
        .navigationDestination(item: $devPage) { which in
            switch which {
            case "routines": routinesPage
            case "memory": memoryPage
            case "personality": soulPage
            default: chatsPage
            }
        }
        // ALMA_DEV_BOT_SCROLL=personality|routines|memory|channels: the shot
        // rig's view of a page behind this one; =look|advanced opens those.
        .task {
            guard let to = ProcessInfo.processInfo.environment["ALMA_DEV_BOT_SCROLL"] else { return }
            try? await Task.sleep(for: .milliseconds(400))
            switch to {
            case "look": lookOpen = true
            case "advanced": advanced = true
            default: devPage = to
            }
        }
        #endif
    }

    private func count(_ n: Int) -> some View {
        Text(n > 0 ? "\(n)" : "").monospacedDigit()
    }

    // MARK: The pages behind it

    private var soulPage: some View {
        BotTextPage(title: Text("Personality"), text: soul, prompt: "Define this bot's persona, role, strengths, and boundaries…", unread: unread) { await loadDetail() }
    }

    private var userPage: some View {
        BotTextPage(title: Text(verbatim: "USER.md"), text: user, prompt: "Their name, how to address them… Empty: your own profile.", unread: unread) { await loadDetail() }
    }

    private var routinesPage: some View {
        Form { BotRoutinesSection(botName: title, channels: channels, model: page) }
            .scrollContentBackground(.hidden)
            .background(Theme.Surface.grouped)
            .navigationTitle("Routines")
            .navigationBarTitleDisplayMode(.inline)
            .refreshable { await page.load(app.api) }
            .modifier(BotRoutinePresentations(bot: bot, channels: channels, model: page))
    }

    private var memoryPage: some View {
        Form { BotMemorySection(bot: bot, model: page) }
            .scrollDismissesKeyboard(.interactively)
            .scrollContentBackground(.hidden)
            .background(Theme.Surface.grouped)
            .navigationTitle("Memory")
            .navigationBarTitleDisplayMode(.inline)
    }

    private var chatsPage: some View {
        BotChatsPage(bot: bot, channels: $channels, groups: $groups) { await loadDetail() }
    }

    // MARK: Reading and saving

    /// Saves go to the computer this page was opened on.
    private func connect() {
        guard let api = app.api else { return }
        let id = bot.id, app = app
        draft.send = { value, was in
            let patch = value.patch(from: was)
            guard !patch.isEmpty else { return value }
            let made = try await api.updateBot(id, body: .object(patch))
            app.bots.put(made)
            app.bots.scheduleRefresh(api)
            return BotDraft(made)
        }
        soul.send = { text, _ in try await api.updateBotSoul(id, content: text); return nil }
        user.send = { text, _ in try await api.updateBotUser(id, content: text); return nil }
    }

    private func flush() {
        draft.flush()
        soul.flush()
        user.flush()
    }

    private func loadDetail() async {
        guard let api = app.api else { return }
        let asked = Date.now
        do {
            let detail = try await api.botDetail(bot.id)
            draft.read(BotDraft(detail.bot), asked: asked)
            if let text = detail.soul { soul.read(text, asked: asked) }
            if let text = detail.user { user.read(text, asked: asked) }
            groups = detail.groups
            channels = detail.bot.channels
            unread = detail.soul == nil ? String(localized: "This file can't be read") : nil
        } catch {
            if error.isCancellation { return }
            unread = error.localizedDescription
        }
    }

    #if DEBUG
    /// The page with no computer behind it (ALMA_DEV_SCREEN=bots).
    private func devFill() -> Bool {
        guard app.bots.devSeeded || (app.api == nil && ProcessInfo.processInfo.environment["ALMA_DEV_SCREEN"] == "bots") else { return false }
        page.devSeed(channels: channels)
        soul.read("# Who you are\n\nYou write and edit. Short sentences, plain words, one idea each.\n\n# How you work\n\nAsk who it is for before you start. Show the draft, then say what you would still change.")
        user.read("")
        return true
    }
    #endif

    private func openDM() {
        guard let api = app.api else { return }
        flush()
        busy = true
        errorText = nil
        Task {
            defer { busy = false }
            do {
                let tid = try await api.openBotDM(bot.id)
                app.bots.scheduleRefresh(api)
                onOpenThread?()
                app.requestedPush = true
                app.requestedThreadId = tid
            } catch {
                errorText = error.localizedDescription
            }
        }
    }

    private func deleteBot() {
        guard let api = app.api else { return }
        busy = true
        errorText = nil
        Task {
            defer { busy = false }
            do {
                try await api.deleteBot(bot.id)
                draft.stop()
                soul.stop()
                user.stop()
                await app.bots.refresh(api)
                dismiss()
            } catch {
                errorText = error.localizedDescription
            }
        }
    }
}

/// One of the bot's files, the whole page to write in. Saved by itself.
struct BotTextPage: View {
    let title: Text
    @Bindable var text: AutoSave<String>
    var prompt: LocalizedStringKey?
    /// Why it couldn't be read.
    let unread: String?
    let retry: () async -> Void
    @State private var trying = false
    @FocusState private var typing: Bool

    var body: some View {
        Group {
            if text.saved != nil {
                TextEditor(text: $text.now)
                    .focused($typing)
                    .scrollContentBackground(.hidden)
                    .contentMargins(.horizontal, 12, for: .scrollContent)
                    .contentMargins(.vertical, 8, for: .scrollContent)
                    .overlay(alignment: .topLeading) {
                        if let prompt, text.now.isEmpty {
                            Text(prompt).foregroundStyle(Theme.Text.tertiary)
                                .padding(.horizontal, 17).padding(.top, 16)
                                .allowsHitTesting(false)
                                .accessibilityHidden(true)
                        }
                    }
                    .accessibilityIdentifier("bot-text")
            } else if let unread {
                // Never an empty page to write over a file that is there.
                ContentUnavailableView {
                    Text(unread).font(.subheadline).foregroundStyle(Theme.Text.secondary)
                } actions: {
                    Button("Try Again") {
                        trying = true
                        Task { await retry(); trying = false }
                    }
                    .disabled(trying)
                }
            } else {
                ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        .background(Theme.Surface.background)
        .safeAreaInset(edge: .bottom, spacing: 0) {
            if let error = text.error {
                Text(error).font(.footnote).foregroundStyle(Theme.Text.destructive)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, 17).padding(.vertical, 8)
                    .background(Theme.Surface.background)
            }
        }
        .navigationTitle(title)
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            if typing {
                ToolbarItem(placement: .confirmationAction) { Button("Done") { typing = false } }
            }
        }
        .onChange(of: text.now) { if text.now != text.saved { text.touch() } }
        .onDisappear { text.flush() }
    }
}

/// Where else the bot is written to: chats bound to it, and the group chats it
/// is in.
struct BotChatsPage: View {
    @AppEnvironment private var app
    let bot: BotProfile
    @Binding var channels: [BotChannelBinding]
    @Binding var groups: [BotGroupMembership]
    let reload: () async -> Void
    @State private var busy = false
    @State private var errorText: String?
    @State private var showJoinGroup = false
    @State private var showBindChannel = false

    var body: some View {
        Form {
            if let errorText {
                Text(errorText).font(.footnote).foregroundStyle(Theme.Text.destructive)
            }
            Section {
                ForEach(channels) { ch in
                    row(ch.displayName, botPlatformLabel(ch.platform), out: "Unbind") {
                        try await $0.unbindBotChannel(bot.id, platform: ch.platform, chatId: ch.chatId)
                        channels.removeAll { $0.id == ch.id }
                    }
                }
                Button { showBindChannel = true } label: { Label("Bind a Chat", systemImage: "plus") }
            } header: {
                Text("Chats")
            } footer: {
                Text("Chats here continue this bot's conversation in Alma — one context everywhere.")
            }
            Section {
                ForEach(groups) { g in
                    row(g.targetName, "\(botPlatformLabel(g.platform)) · \(botTr(g.modeLabel))", out: "Leave") {
                        try await $0.leaveBotGroup(bot.id, targetOrMembershipId: g.id)
                        groups.removeAll { $0.id == g.id }
                    }
                }
                Button { showJoinGroup = true } label: { Label("Join Group Chat", systemImage: "plus") }
            } header: {
                Text("Group chats")
            } footer: {
                Text("Join this bot to Alma Team channels or external Telegram, Discord, Feishu, or WeChat groups.")
            }
        }
        .scrollContentBackground(.hidden)
        .background(Theme.Surface.grouped)
        .navigationTitle("Channels")
        .navigationBarTitleDisplayMode(.inline)
        .refreshable { await reload() }
        .sheet(isPresented: $showJoinGroup) {
            JoinGroupSheet(bot: bot, onJoined: { Task { await reload() } })
        }
        .sheet(isPresented: $showBindChannel) {
            BindChannelSheet(bot: bot, bound: Set(channels.map(\.id)), onBound: { channels = $0.channels })
        }
    }

    private func row(_ name: String, _ detail: String, out: LocalizedStringKey, _ act: @escaping (AlmaAPI) async throws -> Void) -> some View {
        HStack(spacing: SettingsGrid.rowGapX) {
            VStack(alignment: .leading, spacing: SettingsGrid.subtitleGapY) {
                Text(name).foregroundStyle(Theme.Text.primary).lineLimit(1)
                Text(detail).font(.footnote).foregroundStyle(Theme.Text.secondary).lineLimit(1)
            }
            Spacer(minLength: SettingsGrid.trailingMinX)
            Button(out) { run(act) }
                .font(.subheadline)
                .foregroundStyle(Theme.Text.secondary)
                .buttonStyle(.borderless)
                .disabled(busy)
        }
    }

    private func run(_ act: @escaping (AlmaAPI) async throws -> Void) {
        guard let api = app.api else { return }
        busy = true
        errorText = nil
        Task {
            defer { busy = false }
            do {
                try await act(api)
                await app.bots.refresh(api)
            } catch {
                errorText = error.localizedDescription
            }
        }
    }
}
