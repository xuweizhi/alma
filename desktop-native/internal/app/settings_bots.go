package app

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

func init() { settingsPages["bots"] = (*App).settingsBots }

type botsSettingsState struct {
	roomAsk botRoomAsk // a room's rename and delete (bots_room_menu.go)

	stale bool
	busy  bool
	msg   string
	err   string
	// What of them a toast has said already (botsTell).
	toldMsg, toldErr string

	// The bot whose page is open, "" for the list, and the tab it shows.
	selectedBotID  string
	tab            string
	loadedBotID    string
	editName       string
	editAvatar     string
	editColor      string
	editDesc       string
	editModel      string
	editEffort     string
	editBudget     string
	editSlug       string
	editModelPick  modelPick
	editEnabled    bool
	editProactive  bool
	soulDraft      string
	soulSaved      string // what SOUL.md holds
	soulErr        string // why it could not be read
	soulLoading    bool
	soulOf         string // the bot whose SOUL.md soulDraft was read from
	editPicker     botAvatarPickerState
	editPickerOpen bool

	// What saves itself (bots_autosave.go): the profile as it is saved, and
	// as the server wrote what was sent last.
	base, kept, keptFor botEdit
	typing              bool // in one of the profile's fields
	saves               *botSave[botEdit]
	soulSave            *botSave[string]
	savedAt             time.Time

	// The selected bot's Routines and Memory (bots_routines.go,
	// bots_memory.go): a fresh state each when another bot is picked.
	rt  *cronState
	mem *botMemState

	// The selected bot's own USER.md (bots_user.go).
	user *botUserState

	create botCreate // "New bot" (bots_create.go)
	apply  botApply  // an applicant (bots_apply.go)

	// Joining a group chat that is not in the list
	groupManualOpen bool
	manualPlatform  string
	manualTargetID  string
	manualGroupName string

	// Channel binding: the manual entry (folded)
	chanManualOpen bool
	chanPlatform   string
	chanChatID     string
	chanName       string

	// Create room form
	roomOpen    bool
	roomTitle   string
	roomBudget  string
	roomMembers map[string]bool

	// "Delete Bot…" confirmation
	del botDeleteConfirm
}

func (st *botsSettingsState) ensureDefaults() {
	if st.chanPlatform == "" {
		st.chanPlatform = "feishu"
	}
	if st.manualPlatform == "" {
		st.manualPlatform = "telegram"
	}
	if st.roomMembers == nil {
		st.roomMembers = map[string]bool{"alma": true}
	}
	if st.saves == nil {
		st.saves, st.soulSave = &botSave[botEdit]{}, &botSave[string]{}
	}
}

// botsSettingsSyncSelected reads the open page's bot once. A bot that is
// gone closes its page, when the list was read and it is not in it.
func (a *App) botsSettingsSyncSelected(st *botsSettingsState) {
	if st.selectedBotID == "" {
		return
	}
	b := a.botByID(st.selectedBotID)
	if b == nil {
		if a.bots.loaded && a.bots.failure == "" {
			st.selectedBotID, st.loadedBotID = "", ""
		}
		return
	}
	if st.loadedBotID == b.ID {
		return
	}
	st.loadedBotID = b.ID
	st.base, st.kept, st.keptFor = botEditOf(b), botEdit{}, botEdit{}
	st.saves, st.soulSave = &botSave[botEdit]{}, &botSave[string]{}
	if e, ok := a.bots.edits[b.ID]; ok {
		st.fill(e) // its save is still on the way
	} else {
		st.fill(st.base)
	}
	st.soulDraft, st.soulSaved = b.Soul, b.Soul
	st.user, st.mem = nil, nil
	a.botsLoadSoul(st, b.ID)
}

// botEdit is what the profile's fields hold.
type botEdit struct {
	name, slug, avatar, color, desc, model, effort, budget string
	enabled, proactive                                     bool
}

func botEditOf(b *api.BotProfile) botEdit {
	e := botEdit{name: b.Name, slug: b.Slug, color: b.Color, desc: b.Description, enabled: b.Enabled, proactive: b.Proactive}
	if b.Avatar != nil {
		e.avatar = *b.Avatar
	}
	if b.Model != nil {
		e.model = *b.Model
	}
	if b.ReasoningEffort != nil {
		e.effort = *b.ReasoningEffort
	}
	if b.DailyBudgetUsd != nil {
		e.budget = d6BudgetString(b.DailyBudgetUsd)
	}
	return e
}

func (st *botsSettingsState) edit() botEdit {
	return botEdit{name: st.editName, slug: st.editSlug, avatar: st.editAvatar, color: st.editColor, desc: st.editDesc,
		model: st.editModel, effort: st.editEffort, budget: st.editBudget, enabled: st.editEnabled, proactive: st.editProactive}
}

func (st *botsSettingsState) fill(e botEdit) {
	st.editName, st.editAvatar, st.editColor, st.editDesc = e.name, e.avatar, e.color, e.desc
	st.editSlug, st.editModel, st.editEffort, st.editBudget = e.slug, e.model, e.effort, e.budget
	st.editEnabled, st.editProactive = e.enabled, e.proactive
	st.editPicker.syncedFor = ""
}

// soulReady is whether SOUL.md is the selected bot's, read: until then it
// can't be typed in or saved, or an empty box would replace it.
func (st *botsSettingsState) soulReady() bool {
	return !st.soulLoading && st.soulOf != "" && st.soulOf == st.selectedBotID
}

func (a *App) botsLoadSoul(st *botsSettingsState, botID string) {
	st.soulOf, st.soulErr = "", ""
	if a.client == nil {
		return
	}
	st.soulLoading = true
	client := a.client
	a.botLane("soul/"+botID, func() func() {
		soul, err := client.GetBotSoul(a.ctx, botID)
		return func() {
			if st.selectedBotID != botID {
				return
			}
			st.soulLoading = false
			if err != nil {
				st.err, st.soulErr = d6ErrText(err), d6ErrText(err)
				st.toldErr = st.err // the Personality group says it, with Retry
				return
			}
			st.soulDraft, st.soulSaved, st.soulOf = soul, soul, botID
		}
	})
}

func (a *App) settingsBots(c *ui.Context, p *theme.Palette) {
	st := pageState[botsSettingsState](&a.sw, "bots")
	st.ensureDefaults()
	page := ui.Column(c.Key("bots-page")).Gap(sgCardGap)
	if g3Mounted(page) || st.stale || !a.bots.loaded {
		st.stale = false
		a.botsRefresh()
	}
	page.Children(func() {
		a.botsSettingsSyncSelected(st)
		a.botsFailureCard(c.Key("bots-failure"), p) // server_problem.go
		if a.bots.failure != "" && len(a.bots.bots) == 0 {
			return // nothing was read: "No rooms yet" would be a guess
		}
		if a2Anc.reveal && (a2Anc.id == "settings-bots-roster" || a2Anc.id == "settings-bots-rooms") {
			a.botsShow(st, "", "") // what was searched for is in the list
		}
		if bot := a.botByID(st.selectedBotID); bot != nil {
			st.typing = false
			a.botPage(c.Key("bot-"+bot.ID), p, st, bot)
			st.botsSettle(st.typing)
			a.botsAutosave(c, st)
			return
		}
		a.botsApplicants(c.Key("bots-applicants"), p, st)
		a.botsRoster(c.Key("bots-roster"), p, st)
		a.botsRoomsSection(c.Key("rooms"), p, st)
		a.botsRecruiting(c.Key("recruiting"), p)
	})

	a.botCreateDialog(c, p, "bots-new", &st.create, func(b *api.BotProfile) { a.botsShow(st, b.ID, "") })
	a.botApplyDialog(c, p, "bots-apply", &st.apply)
	a.botDeleteDialog(c, p, "bots-del", &st.del, func(id string) { a.botsDelete(st, id) })
	if st.rt != nil {
		a.cronEditDialog(c, p, st.rt)
		a.cronDeleteDialog(c, p, st.rt)
	}
	if st.mem != nil {
		a.botsMemoryNoteDialog(c, p, st.mem)
	}
	a.botRoomDialogs(c, p, "set-room", &st.roomAsk)
	a.botsTell(st)
	a.dataSToaster(c, p)
}

// botDeleteConfirm is one window's "Delete {{bot}}?" alert: the editor's
// Delete Bot button and the bot rows' Delete and context menus ask it.
type botDeleteConfirm struct {
	id   string // the bot asked about; "" once answered
	name string // kept for the title while the alert fades out
	pres presence
}

func (d *botDeleteConfirm) ask(b api.BotProfile) {
	if b.IsDefault || b.ID == "" {
		return
	}
	d.id, d.name = b.ID, b.Name
}

// botDeleteDialog draws d's alert; Delete runs del with the bot's id.
func (a *App) botDeleteDialog(c *ui.Context, p *theme.Palette, key string, d *botDeleteConfirm, del func(id string)) {
	T := i18n.T
	g3AlertDialog(c, p, key, &d.pres, d.id != "", func() { d.id = "" },
		T("settings.bots.deleteConfirmTitle", "Delete {{bot}}?", "bot", d.name),
		T("settings.bots.deleteConfirmDesc", "It leaves its rooms and group chats. Its 1:1 chat stays in your threads."),
		func() {
			if g3AlertButton(c, p, false, T("common.cancel", "Cancel")).Clicked() {
				d.id = ""
			}
			if g3AlertButton(c, p, true, T("common.delete", "Delete")).Clicked() && d.id != "" {
				id := d.id
				d.id = ""
				del(id)
			}
		})
}

// botsChannelSection lists the chats that belong to the bot: their messages
// continue the bot's DM thread, so the user keeps one conversation with it
// in the app and in Telegram/Discord/Feishu/Lark/WeChat (X: Ari_Yin_).
func (a *App) botsChannelSection(c *ui.Context, p *theme.Palette, st *botsSettingsState, bot *api.BotProfile) {
	T := i18n.T
	owner := map[string]string{} // platform:chatId → bot name
	for _, b := range a.bots.channelBindings {
		if o := a.botByID(b.BotID); o != nil {
			owner[b.Platform+":"+b.ChatID] = o.Name
		}
	}
	mine := map[string]bool{}
	for _, b := range bot.Channels {
		mine[b.Platform+":"+b.ChatID] = true
	}
	chats, others := a.botPluginChats(bot)
	var avail []api.GroupTarget
	for _, t := range a.bots.groupTargets {
		if t.TargetKind != "team_channel" && t.Platform != "team" && !mine[t.Platform+":"+t.TargetID] {
			avail = append(avail, t)
		}
	}
	// A chat another bot answers in says whose it is: adding it here takes
	// it from that one.
	from := func(label, bot string) string {
		if bot == "" {
			return label
		}
		return label + " · " + bot
	}
	unbind := func(c *ui.Context, off bool, do func()) func(op float32) {
		return func(op float32) {
			if sItemDel(c.Key("unbind"), p, luX, T("settings.bots.unbind", "Unbind"), op) && !off {
				do()
			}
		}
	}

	sGroupActs(c, p, T("settings.bots.channels", "Channels"), "", func() {
		botsAddMenu(c.Key("add"), p, T("settings.bots.addChat", "Add a chat"), st.busy, func(m *ui.Menu) {
			for _, o := range others {
				who := ""
				for i := range a.bots.bots {
					if b := &a.bots.bots[i]; b.ID == chStr(o, "bot") || b.IsDefault && chStr(o, "bot") == "" {
						who = b.Name
					}
				}
				if m.Item(from(chPluginLabel(o), who)).Chosen() {
					chPluginSet(&a.sw, chStr(o, "channel"), chStr(o, "chat"), func(m map[string]any) { m["bot"] = bot.ID })
				}
			}
			for _, t := range avail {
				if m.Item(from(botTargetLabel(t), owner[t.Platform+":"+t.TargetID])).Chosen() {
					a.botsBindChannel(st, bot.ID, t.Platform, t.TargetID, t.TargetName)
				}
			}
			if len(others)+len(avail) > 0 {
				m.Separator()
			}
			if m.Item(T("settings.bots.bindById", "By chat ID…")).Chosen() {
				st.chanManualOpen = true
			}
		})
	}, func() {
		for _, ch := range bot.Channels {
			key := "chan-" + ch.Platform + ":" + ch.ChatID
			it := botsChat(c, p, cmp.Or(ch.Name, ch.ChatID), botPlatformLabel(ch.Platform))
			it.acts = unbind(c, st.busy, func() { a.botsUnbindChannel(st, bot.ID, ch.Platform, ch.ChatID) })
			sItemRow(c, p, key, it)
		}
		for _, m := range chats {
			channel, chat := chStr(m, "channel"), chStr(m, "chat")
			it := botsChat(c, p, cmp.Or(chStr(m, "name"), chat), cmp.Or(chStr(m, "channelName"), channel))
			it.sub = T("settings.bots.pluginChatsHint", "Keeps a conversation of its own")
			if !bot.IsDefault {
				it.acts = unbind(c, st.busy, func() {
					chPluginSet(&a.sw, channel, chat, func(m map[string]any) { delete(m, "bot") })
				})
			}
			sItemRow(c, p, "chan-"+channel+":"+chat, it)
		}
		if st.chanManualOpen {
			a.botsChatByID(c.Key("by-id"), p, "chan-plat-"+bot.ID, &st.chanPlatform, &st.chanChatID, &st.chanName, T("settings.bots.bind", "Add"), st.busy,
				func() { st.chanManualOpen = false }, func() {
					a.botsBindChannel(st, bot.ID, st.chanPlatform, strings.TrimSpace(st.chanChatID), strings.TrimSpace(st.chanName))
					st.chanChatID, st.chanName, st.chanManualOpen = "", "", false
				})
		} else if len(bot.Channels)+len(chats) == 0 {
			sEmptyRow(c.Key("none"), p, T("settings.bots.noChannels", "No chats yet"),
				T("settings.bots.channelsHint", "Write to it from Telegram, Discord, Feishu or WeChat and carry on the same conversation there."))
		}
	})
}

// botPluginChats splits the allowed chats of plugin channels into those bot
// answers in and the others. A chat nobody was picked for is the default
// bot's.
func (a *App) botPluginChats(bot *api.BotProfile) (its, others []map[string]any) {
	for _, m := range chPluginChats(&a.sw) {
		if id := chStr(m, "bot"); id == bot.ID || id == "" && bot.IsDefault {
			its = append(its, m)
		} else {
			others = append(others, m)
		}
	}
	return its, others
}

// chPluginLabel names an allowed chat: "[QQ] Reading club".
func chPluginLabel(m map[string]any) string {
	return fmt.Sprintf("[%s] %s", cmp.Or(chStr(m, "channelName"), chStr(m, "channel")), cmp.Or(chStr(m, "name"), chStr(m, "chat")))
}

func (a *App) botsBindChannel(st *botsSettingsState, botID, platform, chatID, name string) {
	if a.client == nil {
		return
	}
	st.busy, st.err, st.msg = true, "", ""
	go func() {
		_, err := a.client.BindBotChannel(a.ctx, botID, platform, chatID, name)
		a.update(func() {
			st.busy = false
			if err != nil {
				st.err = d6ErrText(err)
				return
			}
			st.msg = i18n.T("settings.bots.msgBound", "Chat bound")
			a.botsChanged()
		})
	}()
}

func (a *App) botsUnbindChannel(st *botsSettingsState, botID, platform, chatID string) {
	if a.client == nil {
		return
	}
	st.busy, st.err, st.msg = true, "", ""
	go func() {
		err := a.client.UnbindBotChannel(a.ctx, botID, platform, chatID)
		a.update(func() {
			st.busy = false
			if err != nil {
				st.err = d6ErrText(err)
				return
			}
			st.msg = i18n.T("settings.bots.msgUnbound", "Chat unbound")
			a.botsChanged()
		})
	}()
}

// botsGroupSection is the group chats the bot sits in, and when it speaks up
// in each.
func (a *App) botsGroupSection(c *ui.Context, p *theme.Palette, st *botsSettingsState, bot *api.BotProfile) {
	T := i18n.T
	var modes []selOpt
	for _, m := range []string{"on_mention", "active", "silent"} {
		modes = append(modes, selOpt{value: m, label: botGroupModeLabel(m)})
	}
	// Joining a group it is in already sets how it answers there.
	join := func(kind, platform, id, name, mode string) {
		a.botsJoinGroup(st, bot.ID, map[string]any{
			"targetKind": kind, "platform": platform, "targetId": id, "targetName": name, "mode": mode,
		})
	}
	joined := map[string]bool{}
	for _, g := range bot.Groups {
		joined[g.Platform+":"+g.TargetID] = true
	}

	sGroupActs(c, p, T("settings.bots.groupChats", "Group chats"), "", func() {
		botsAddMenu(c.Key("add"), p, T("settings.bots.joinGroup", "Join a group"), st.busy, func(m *ui.Menu) {
			n := 0
			for _, t := range a.bots.groupTargets {
				if joined[t.Platform+":"+t.TargetID] {
					continue
				}
				n++
				if m.Item(botTargetLabel(t)).Chosen() {
					join(t.TargetKind, t.Platform, t.TargetID, t.TargetName, "on_mention")
				}
			}
			if n > 0 {
				m.Separator()
			}
			if m.Item(T("settings.bots.bindById", "By chat ID…")).Chosen() {
				st.groupManualOpen = true
			}
		})
	}, func() {
		for _, g := range bot.Groups {
			name := g.TargetID
			if g.TargetName != nil && *g.TargetName != "" {
				name = *g.TargetName
			}
			it := botsChat(c, p, name, botPlatformLabel(g.Platform))
			it.tail = func() {
				if v, ok := a.sw.rowSelect(c, p, "grp-mode-"+g.ID, g.Mode, modes); ok && v != g.Mode && !st.busy {
					join(g.TargetKind, g.Platform, g.TargetID, name, v)
				}
			}
			it.acts = func(op float32) {
				if sItemDel(c.Key("leave"), p, luX, T("settings.bots.leave", "Leave"), op) && !st.busy {
					a.botsLeaveGroup(st, bot.ID, g.ID)
				}
			}
			sItemRow(c, p, "gmem-"+g.ID, it)
		}
		if st.groupManualOpen {
			a.botsChatByID(c.Key("by-id"), p, "grp-plat-"+bot.ID, &st.manualPlatform, &st.manualTargetID, &st.manualGroupName, T("settings.bots.join", "Join"), st.busy,
				func() { st.groupManualOpen = false }, func() {
					join("external_group", st.manualPlatform, strings.TrimSpace(st.manualTargetID), strings.TrimSpace(st.manualGroupName), "on_mention")
					st.manualTargetID, st.manualGroupName, st.groupManualOpen = "", "", false
				})
		} else if len(bot.Groups) == 0 {
			sEmptyRow(c.Key("none"), p, T("settings.bots.noGroups", "Not in any group yet"),
				T("settings.bots.groupChatsHint", "It can join channels of your Alma Team, and groups in Telegram, Discord, Feishu, Lark and WeChat."))
		}
	})
}

// botsTurn switches a bot on or off from its row.
func (a *App) botsTurn(st *botsSettingsState, botID string, on bool) {
	client := a.client
	if client == nil {
		return
	}
	st.err = ""
	a.botLane("profile/"+botID, func() func() {
		b, err := client.UpdateBot(a.ctx, botID, map[string]any{"enabled": on})
		return func() {
			if err != nil {
				st.err = d6ErrText(err)
				return
			}
			a.botPut(b)
			a.botsChanged()
		}
	})
}

func (a *App) botsDelete(st *botsSettingsState, botID string) {
	if a.client == nil {
		return
	}
	st.busy, st.err, st.msg = true, "", ""
	go func() {
		err := a.client.DeleteBot(a.ctx, botID)
		a.update(func() {
			st.busy = false
			if err != nil {
				st.err = d6ErrText(err)
				return
			}
			a.botDrop(botID)
			if st.selectedBotID == botID {
				st.selectedBotID, st.loadedBotID = "", ""
			}
			st.msg = i18n.T("settings.bots.msgDeleted", "Deleted bot")
			a.botsChanged()
		})
	}()
}

func (a *App) botsJoinGroup(st *botsSettingsState, botID string, body map[string]any) {
	if a.client == nil {
		return
	}
	st.busy, st.err, st.msg = true, "", ""
	go func() {
		_, err := a.client.JoinBotGroup(a.ctx, botID, body)
		a.update(func() {
			st.busy = false
			if err != nil {
				st.err = d6ErrText(err)
				return
			}
			st.msg = i18n.T("settings.bots.msgJoinedGroup", "Bot joined group chat")
			a.botsChanged()
		})
	}()
}

func (a *App) botsLeaveGroup(st *botsSettingsState, botID, membershipID string) {
	if a.client == nil {
		return
	}
	st.busy, st.err, st.msg = true, "", ""
	go func() {
		err := a.client.LeaveBotGroup(a.ctx, botID, membershipID)
		a.update(func() {
			st.busy = false
			if err != nil {
				st.err = d6ErrText(err)
				return
			}
			st.msg = i18n.T("settings.bots.msgLeftGroup", "Bot left group chat")
			a.botsChanged()
		})
	}()
}

func (a *App) botsCreateRoom(st *botsSettingsState) {
	if a.client == nil {
		return
	}
	var members []string
	for id, on := range st.roomMembers {
		if on {
			members = append(members, id)
		}
	}
	if len(members) == 0 {
		st.err = i18n.T("settings.bots.errPickMember", "Pick at least one bot member")
		return
	}
	body := map[string]any{
		"title":        strings.TrimSpace(st.roomTitle),
		"memberBotIds": members,
	}
	if v, err := strconv.ParseFloat(strings.TrimSpace(st.roomBudget), 64); err == nil && v >= 0 {
		body["budgetUsd"] = v
	}
	st.busy, st.err, st.msg = true, "", ""
	go func() {
		room, err := a.client.CreateRoom(a.ctx, body)
		a.update(func() {
			st.busy = false
			if err != nil {
				st.err = d6ErrText(err)
				return
			}
			st.roomTitle, st.roomOpen = "", false
			a.fetchThreads()
			a.botsChanged()
			a.d6OpenThread(room.ThreadID)
		})
	}()
}

func botTemplateLabel(t api.BotTemplate) string {
	return i18n.T("settings.bots.templates."+t.ID, t.Name)
}

func botGroupModeLabel(mode string) string {
	switch mode {
	case "on_mention":
		return i18n.T("settings.bots.groupMode.on_mention", "When mentioned")
	case "active":
		return i18n.T("settings.bots.groupMode.active", "Every message")
	case "silent":
		return i18n.T("settings.bots.groupMode.silent", "Listens only")
	default:
		return mode
	}
}

func botPlatformLabel(platform string) string {
	switch platform {
	case "telegram":
		return i18n.T("settings.bots.platform.telegram", "Telegram")
	case "discord":
		return i18n.T("settings.bots.platform.discord", "Discord")
	case "feishu":
		return i18n.T("settings.bots.platform.feishu", "Feishu")
	case "lark":
		return i18n.T("settings.bots.platform.lark", "Lark")
	case "weixin":
		return i18n.T("settings.bots.platform.weixin", "WeChat")
	case "team":
		return i18n.T("settings.bots.platform.team", "Team")
	default:
		return platform
	}
}

func botGoalStatusLabel(status string) string {
	switch status {
	case "planning":
		return i18n.T("bots.goal.status.planning", "Planning")
	case "awaiting_plan_ok":
		return i18n.T("bots.goal.status.awaiting_plan_ok", "Awaiting approval")
	case "executing":
		return i18n.T("bots.goal.status.executing", "Executing")
	case "review":
		return i18n.T("bots.goal.status.review", "In review")
	case "done":
		return i18n.T("bots.goal.status.done", "Done")
	case "cancelled":
		return i18n.T("bots.goal.status.cancelled", "Cancelled")
	default:
		return status
	}
}

func botTaskStatusLabel(status string) string {
	switch status {
	case "todo":
		return i18n.T("bots.goal.taskStatus.todo", "To do")
	case "running":
		return i18n.T("bots.goal.taskStatus.running", "Running")
	case "waiting_approval":
		return i18n.T("bots.goal.taskStatus.waiting_approval", "Waiting approval")
	case "review":
		return i18n.T("bots.goal.taskStatus.review", "In review")
	case "done":
		return i18n.T("bots.goal.taskStatus.done", "Done")
	case "failed":
		return i18n.T("bots.goal.taskStatus.failed", "Failed")
	case "blocked":
		return i18n.T("bots.goal.taskStatus.blocked", "Blocked")
	default:
		return status
	}
}

// botsQualifyModel is a bot model saved by its bare id (before the editor
// saved "providerId:modelId") as the one model it names, so the picker
// shows it and the next save stores it whole; else model as it is.
func botsQualifyModel(models []api.Model, model string) string {
	if model == "" {
		return model
	}
	var hit string
	for _, m := range models {
		full := m.ProviderID + ":" + m.ID
		if full == model {
			return model
		}
		if m.ID == model {
			if hit != "" {
				return model // more than one provider has it
			}
			hit = full
		}
	}
	if hit != "" {
		return hit
	}
	return model
}

// botsTell says once, in a toast, what the last action came to.
func (a *App) botsTell(st *botsSettingsState) {
	if st.msg != st.toldMsg {
		if st.toldMsg = st.msg; st.msg != "" {
			a.dataSToast(toastSuccess, st.msg)
		}
	}
	if st.err != st.toldErr {
		if st.toldErr = st.err; st.err != "" {
			a.dataSToast(toastError, st.err)
		}
	}
}

// botsRoster lists the bots; a click opens one's page.
func (a *App) botsRoster(c *ui.Context, p *theme.Palette, st *botsSettingsState) {
	T := i18n.T
	n := ""
	if len(a.bots.bots) > 0 {
		n = strconv.Itoa(len(a.bots.bots))
	}
	a2Mark(c, p, "settings-bots-roster", sGroupActs(c, p, T("settings.bots.heading", "Personal bots"), n, func() {
		if sActText(c.Key("new"), p, btnGhost, artXIPlus, T("settings.bots.newBot", "New bot"), false) {
			st.create.begin("")
		}
	}, func() {
		if len(a.bots.bots) == 0 {
			sLoadingRow(c, p) // there is always the default bot
			return
		}
		ui.Column(c).Gap(sgTextY).Padding(sgCardPadX - sgListItemPad).Children(func() {
			for i := range a.bots.bots {
				a.botsRosterItem(c.Key("bot-row-"+a.bots.bots[i].ID), p, st, a.bots.bots[i])
			}
		})
	}))
}

// botsRosterItem is one bot of the roster. Its Delete sits on the row
// itself: one only on its page went unseen (X: @AXmake110).
func (a *App) botsRosterItem(c *ui.Context, p *theme.Palette, st *botsSettingsState, b api.BotProfile) {
	T := i18n.T
	pick := func() { a.botsShow(st, b.ID, "") }
	row := ui.Row(c).AlignItems(ui.Center).Padding(sgIconX, sgListItemPad).Gap(sgListItemPad).Radius(radiusMd)
	shown := float32(0)
	if row.Hovered() {
		shown = 1
		row.Background(rowHover(p))
	}
	row.Transition(colorFade(hoverDuration))
	op := fadeValue(row, sItemActKey{}, shown, hoverDuration)
	row.Children(func() {
		it := ui.ButtonBase(c.Key("pick")).Grow(1).Shrink(1).MinWidth(0).Gap(sgListItemPad).AlignItems(ui.Center).
			Label(b.Name + "  @" + b.Slug)
		if it.Clicked() {
			pick()
		}
		it.Children(func() {
			// One that is off keeps its face here, faded: asleep it is a dot, and
			// a list to pick from has to show who is who.
			if b.Enabled {
				botAvatarLive(c.Key("av"), p, b.Avatar, b.Color, b.Slug, 30, a.botMoodOf(&b), "set", true)
			} else {
				botAvatar(c.Key("off"), p, b.Avatar, b.Color, b.Slug, 30, false).Opacity(.45)
			}
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(sgTextY).Children(func() {
				ui.Row(c).Gap(sgBadgeX).AlignItems(ui.Center).MinWidth(0).Children(func() {
					sItemName(c, p, sItem{name: b.Name, dim: !b.Enabled})
					quiet := "@" + b.Slug
					if b.IsDefault {
						quiet += " · " + T("settings.bots.badgeDefault", "Default")
					}
					if !b.Enabled {
						quiet += " · " + T("settings.bots.badgeDisabled", "Off")
					}
					ui.Text(c, quiet).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).MaxLines(1).Shrink(0)
				})
				if sub := botRosterSub(a.botRunsLabel(&b), b); sub != "" {
					sItemSub(c, p, sItem{sub: sub}).MaxLines(1).Ellipsis("…")
				}
			})
		})
		ui.Row(c).Gap(sgTextY).AlignItems(ui.Center).Shrink(0).Children(func() {
			if b.Enabled && sItemAct(c.Key("dm"), p, siPeopleMessageCircle, T("settings.bots.openDM", "Open 1:1 DM"), op) {
				a.openBotDM(b.ID)
			}
			if !b.IsDefault && sItemDel(c.Key("del"), p, luTrash2, T("settings.bots.delete", "Delete"), op) && !st.busy {
				st.del.ask(b)
			}
			ui.Icon(c, luChevronRight).Size(14, 14).TextColor(p.MutedForeground.Alpha(.7)).Margin(0, 0, 0, sgStep4)
		})
	})
	row.ContextMenu(func(m *ui.Menu) {
		if m.Item(T("settings.bots.openDM", "Open 1:1 DM")).Disabled(!b.Enabled).Chosen() {
			a.openBotDM(b.ID)
		}
		if m.Item(T("settings.bots.edit", "Edit")).Chosen() {
			pick()
		}
		turn := T("settings.bots.turnOn", "Turn on")
		if b.Enabled {
			turn = T("settings.bots.turnOff", "Turn off")
		}
		if m.Item(turn).Disabled(st.busy).Chosen() {
			a.botsTurn(st, b.ID, !b.Enabled)
		}
		if !b.IsDefault {
			m.Separator()
			if m.Item(T("settings.bots.deleteBotMenu", "Delete bot…")).Disabled(st.busy).Chosen() {
				st.del.ask(b)
			}
		}
	})
}

// botRosterSub is what the bot runs on, what it is for, what it spent today
// of its budget, and how many group chats it is in.
func botRosterSub(runs string, b api.BotProfile) string {
	T := i18n.T
	var parts []string
	if runs != "" {
		parts = append(parts, runs)
	}
	if d := strings.TrimSpace(b.Description); d != "" {
		parts = append(parts, d)
	}
	if b.DailyBudgetUsd != nil {
		parts = append(parts, T("settings.bots.spentBudget", "Spent {{spent}} / {{budget}}", "spent", d6Money(b.SpentTodayUsd), "budget", d6Money(*b.DailyBudgetUsd)))
	}
	switch n := len(b.Groups); {
	case n == 1:
		parts = append(parts, T("settings.bots.groupCount_one", "{{count}} group", "count", n))
	case n > 1:
		parts = append(parts, T("settings.bots.groupCount_other", "{{count}} groups", "count", n))
	}
	return strings.Join(parts, " · ")
}

// botsFormFoot ends a form of the page: Cancel, and what it does.
func botsFormFoot(c *ui.Context, p *theme.Palette, label string, busy, blank bool, cancel, ok func()) {
	sBlock(c, p, func() {
		ui.Row(c).Gap(sgInlineX).Justify(ui.End).Children(func() {
			if sButton(c.Key("cancel"), p, btnOutline, i18n.T("common.cancel", "Cancel"), false).Clicked() {
				cancel()
			}
			if sButton(c.Key("ok"), p, btnPrimary, label, busy || blank).Clicked() {
				ok()
			}
		})
	})
}

// botsArea is one of the bot's files: as tall as its text up to 14 lines,
// then it scrolls.
func botsArea(c *ui.Context, p *theme.Palette, text *string, placeholder string) ui.Element {
	return g3Textarea(c, p, text, placeholder, 14).MinHeight(110)
}

// botsAddMenu is the button at a group's caption that lists what can be
// added to it.
func botsAddMenu(c *ui.Context, p *theme.Palette, label string, off bool, menu func(m *ui.Menu)) {
	mgBtn(c, p, btnOpt{V: btnGhost, Sm: true, Icon: artXIPlus, Label: label, Disabled: off}).Height(sgActH).Shrink(0).Menu(menu)
}

// botsChat is a chat a bot is in, as a row: its name, and the app it is in
// as a quiet word after it.
func botsChat(c *ui.Context, p *theme.Palette, name, app string) sItem {
	return sItem{name: name, badges: func() {
		ui.Text(c, app).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).MaxLines(1).Shrink(0)
	}}
}

// botsChatByID is the form for a chat that is not in the list: the app it is
// in, its ID, and a name for it.
func (a *App) botsChatByID(c *ui.Context, p *theme.Palette, id string, platform, chat, name *string, ok string, busy bool, cancel, add func()) {
	T := i18n.T
	sRow(c.Key("plat"), p, T("settings.bots.app", "App"), "", func() {
		var opts []selOpt
		for _, pl := range []string{"telegram", "discord", "feishu", "lark", "weixin"} {
			opts = append(opts, selOpt{value: pl, label: botPlatformLabel(pl)})
		}
		if v, picked := a.sw.rowSelect(c, p, id, *platform, opts); picked {
			*platform = v
		}
	})
	idLabel := T("settings.bots.chatIdPlaceholder", "Chat ID")
	sRow(c.Key("id"), p, idLabel, "", func() {
		g3ShellInput(c.Key("in"), p, chat, "").Label(idLabel).Width(sTextW)
	})
	nameLabel := T("settings.bots.name", "Name")
	sRow(c.Key("name"), p, nameLabel, "", func() {
		g3ShellInput(c.Key("in"), p, name, T("settings.bots.groupLabelPlaceholder", "Optional")).Label(nameLabel).Width(sTextW)
	})
	botsFormFoot(c.Key("foot"), p, ok, busy, strings.TrimSpace(*chat) == "", cancel, add)
}

// botTargetLabel names a chat a bot could be in: "[Feishu] Design".
func botTargetLabel(t api.GroupTarget) string {
	return fmt.Sprintf("[%s] %s", botPlatformLabel(t.Platform), t.TargetName)
}

// botsRoomsSection is the rooms where several bots work together, and the
// form for a new one.
func (a *App) botsRoomsSection(c *ui.Context, p *theme.Palette, st *botsSettingsState) {
	T := i18n.T
	n := ""
	if len(a.bots.rooms) > 0 {
		n = strconv.Itoa(len(a.bots.rooms))
	}
	a2Mark(c, p, "settings-bots-rooms", sGroupActs(c, p, T("settings.bots.roomsHeading", "Bot rooms"), n, func() {
		if sActText(c.Key("new"), p, btnGhost, artXIPlus, T("settings.bots.newRoom", "New room"), st.roomOpen) {
			st.roomOpen = true
		}
	}, func() {
		for _, r := range a.bots.rooms {
			var names []string
			for _, m := range r.Members {
				names = append(names, "@"+m.Slug)
			}
			sub := strings.Join(names, ", ")
			if r.Paused {
				sub += " · " + T("settings.bots.paused", "Paused")
			}
			sItemRow(c, p, "room-"+r.ThreadID, sItem{icon: siPeopleUsers, name: r.Title, sub: sub, dim: r.Paused, acts: func(op float32) {
				if sItemAct(c.Key("open"), p, siPeopleMessageCircle, T("settings.bots.open", "Open"), op) {
					a.d6OpenThread(r.ThreadID)
				}
				if sItemAct(c.Key("rename"), p, luPencil, T("bots.room.rename", "Rename room"), op) {
					st.roomAsk.askRename(&r)
				}
				if sItemDel(c.Key("del"), p, luTrash2, T("settings.bots.delete", "Delete"), op) && !st.busy {
					st.roomAsk.askDelete(&r)
				}
			}})
		}
		if st.roomOpen {
			a.botsRoomForm(c.Key("form"), p, st)
		} else if len(a.bots.rooms) == 0 {
			sEmptyRow(c.Key("none"), p, T("settings.bots.noRooms", "No rooms yet"),
				T("settings.bots.roomsIntro", "Several bots plan, argue and work together in one chat."))
		}
	}))
}

func (a *App) botsRoomForm(c *ui.Context, p *theme.Palette, st *botsSettingsState) {
	T := i18n.T
	title := T("settings.bots.name", "Name")
	sRow(c.Key("title"), p, title, "", func() {
		g3ShellInput(c.Key("nr-title"), p, &st.roomTitle, T("settings.bots.roomTitlePlaceholder", "Launch squad")).Label(title).Width(sTextW)
	})
	sAreaRow(c.Key("members"), p, T("settings.bots.members", "Members"), "", func() {
		ui.Row(c).Gap(sgStep6).Wrap().Children(func() {
			for _, b := range a.bots.bots {
				if b.Enabled && sCheckChip(c.Key("nr-mem-"+b.ID), p, b.Name, st.roomMembers[b.ID]) {
					st.roomMembers[b.ID] = !st.roomMembers[b.ID]
				}
			}
		})
	})
	budget := T("settings.bots.budget", "Budget")
	sRow(c.Key("budget"), p, budget, "", func() {
		sNumUnit(c, p, "USD", 1e8, func() ui.Element {
			return g3ShellInput(c.Key("nr-budget"), p, &st.roomBudget, T("settings.bots.noLimit", "No limit")).Label(budget)
		})
	})
	botsFormFoot(c.Key("foot"), p, T("settings.bots.createRoom", "Create room"), st.busy, strings.TrimSpace(st.roomTitle) == "",
		func() { st.roomOpen = false }, func() { a.botsCreateRoom(st) })
}
