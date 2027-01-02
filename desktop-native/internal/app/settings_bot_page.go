package app

import (
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// settingsSub is a page inside a section: a bot's own, inside Bots & rooms.
// The crumb names it after the section, which takes you back.
type settingsSub struct {
	key, name string
	back      func()
}

// settingsSubs is the page a section shows inside itself, nil for its own.
var settingsSubs = map[string]func(a *App) *settingsSub{}

func (a *App) settingsSubOf(tab string) *settingsSub {
	if fn := settingsSubs[tab]; fn != nil {
		return fn(a)
	}
	return nil
}

func init() {
	settingsSubs["bots"] = func(a *App) *settingsSub {
		st := pageState[botsSettingsState](&a.sw, "bots")
		b := a.botByID(st.selectedBotID)
		if b == nil {
			return nil
		}
		return &settingsSub{key: b.ID, name: b.Name, back: func() { a.botsShow(st, "", "") }}
	}
	a2Leave["bots"] = func(a *App) {
		st := pageState[botsSettingsState](&a.sw, "bots")
		a.botsFlush(st)
		st.loadedBotID = "" // read again when it is come back to
	}
}

// botsShow goes to a bot's page, or to the list for "": what the page left
// behind still held is saved.
func (a *App) botsShow(st *botsSettingsState, botID, tab string) {
	a.botsFlush(st)
	st.selectedBotID, st.loadedBotID, st.tab = botID, "", tab
	st.editPickerOpen, st.groupManualOpen, st.chanManualOpen = false, false, false
	st.savedAt = time.Time{}
}

// botPage is one bot: who it is, when it works by itself, what it remembers
// and where it answers, a tab each. They stood one under the other below the
// list of bots, and picking a bot changed things further down than the
// window showed.
func (a *App) botPage(c *ui.Context, p *theme.Palette, st *botsSettingsState, bot *api.BotProfile) {
	T := i18n.T
	ui.Row(c.Key("head")).Gap(sgInlineX).AlignItems(ui.Center).FillWidth().Children(func() {
		if sIconButton(c.Key("back"), p, luChevronLeft, T("common.back", "Back"), swControlH, swControlH).Clicked() {
			a.botsShow(st, "", "")
		}
		if v, ok := sSegmented(c, p, "bot-tab", st.tab, []selOpt{
			{value: "", label: T("settings.bots.tabProfile", "Profile")},
			{value: "routines", label: T("settings.bots.routines.title", "Routines")},
			{value: "memory", label: T("settings.bots.memory.title", "Memory")},
			{value: "chats", label: T("settings.bots.tabChats", "Chats")},
		}); ok {
			st.tab = v
		}
		ui.Box(c).Grow(1)
		a.botsSaved(c, p, st)
		switch {
		case bot.Enabled:
			if sActText(c.Key("dm"), p, btnOutline, siPeopleMessageCircle, T("settings.bots.message", "Message"), false) {
				a.openBotDM(bot.ID)
			}
		default:
			if sActText(c.Key("on"), p, btnOutline, nil, T("settings.bots.turnOn", "Turn on"), false) {
				st.editEnabled = true
			}
		}
	})
	switch st.tab {
	case "routines":
		a.botsRoutinesSection(c.Key("routines"), p, st, bot)
	case "memory":
		a.botsMemorySection(c.Key("memory"), p, st, bot)
		a.botsUserSection(c.Key("user"), p, st, bot)
	case "chats":
		a.botsChannelSection(c.Key("channels"), p, st, bot)
		a.botsGroupSection(c.Key("groups"), p, st, bot)
	default:
		a.botsProfile(c.Key("profile"), p, st, bot)
		a.botsPersonality(c.Key("soul"), p, st, bot)
		a.botsAdvanced(c.Key("more"), p, st, bot)
	}
}

// A bot on the default model can run on different models in different rooms.
// For a known model offer the composer's levels, keeping a saved choice
// visible so it can still be cleared if the provider's capabilities change.
func (a *App) botEffortOpts(model, current string) []selOpt {
	opts := cronEffortOpts(current)
	m := a.cmpModel(model)
	if m == nil {
		return opts
	}
	supported := a.cmpSupportsReasoning(m)
	if !supported && current == "" {
		return nil
	}
	levels := cmpAllowedEfforts(m)
	return slices.DeleteFunc(opts, func(o selOpt) bool {
		if o.value == "" || o.value == current {
			return false
		}
		return !supported || (o.value != "off" && !slices.Contains(levels, o.value))
	})
}

// botsProfile is who the bot is, and what it thinks with.
func (a *App) botsProfile(c *ui.Context, p *theme.Palette, st *botsSettingsState, bot *api.BotProfile) {
	T := i18n.T
	a.cmpLoadModels()
	// "providerId:modelId", as every model setting: a bare id read its first
	// ":" as the provider's end, so an Ollama tag "deepseek-v4.1-flash:1214"
	// named no provider (Discord: Pin).
	st.editModel = botsQualifyModel(a.models, st.editModel)
	st.base.model = botsQualifyModel(a.models, st.base.model)
	sGroup(c, p, "", func() {
		sBlock(c.Key("who"), p, func() {
			name, role := a.botIdentity(c, p, botIdentityOpt{key: "ed-picker-" + bot.ID, open: &st.editPickerOpen, pick: &st.editPicker,
				avatar: &st.editAvatar, color: &st.editColor, seed: bot.Slug, name: &st.editName, role: &st.editDesc})
			st.typing = name.Focused() || role.Focused()
		})
		sRow(c.Key("model"), p, T("settings.bots.model", "Model"), "", func() {
			a.botModelPick(c, p, &st.editModelPick, st.editModel, func(v string) {
				if v == st.editModel {
					return
				}
				st.editModel = v
				if !slices.ContainsFunc(a.botEffortOpts(v, ""), func(o selOpt) bool { return o.value == st.editEffort }) {
					st.editEffort = ""
				}
			})
		})
		if opts := a.botEffortOpts(st.editModel, st.editEffort); len(opts) > 0 {
			sRow(c.Key("effort"), p, T("settings.cron.reasoningEffort", "Reasoning effort"), T("settings.cron.reasoningEffortAuto", "Automatic uses the chat's thinking depth, else the default"), func() {
				if v, ok := a.sw.rowSelect(c, p, "bot-effort-"+bot.ID, st.editEffort, opts); ok {
					st.editEffort = v
				}
			})
		}
	})
}

// botsPersonality is the bot's SOUL.md.
func (a *App) botsPersonality(c *ui.Context, p *theme.Palette, st *botsSettingsState, bot *api.BotProfile) {
	T := i18n.T
	sGroupNote(c, p, T("settings.bots.personality", "Personality"), "SOUL.md", func() {
		sBlock(c, p, func() {
			ui.Column(c).Gap(sgFieldY).Children(func() {
				if st.soulErr != "" {
					ui.Text(c, st.soulErr).FontSize(textXs).LineHeight(lhXs).TextColor(p.Destructive)
				}
				botsArea(c.Key("ed-soul"), p, &st.soulDraft, T("settings.bots.soulPlaceholder", "Define this bot's persona, role, strengths, and boundaries…")).
					ReadOnly(!st.soulReady()).Label("SOUL.md")
				if a.client == nil || st.soulLoading || st.soulReady() {
					return
				}
				ui.Row(c).Justify(ui.End).Children(func() {
					if sButton(c.Key("retry"), p, btnOutline, T("common.retry", "Retry"), false).Clicked() {
						st.err = ""
						a.botsLoadSoul(st, bot.ID)
					}
				})
			})
		})
	})
}

// botsAdvanced is what is seldom changed, and Delete.
func (a *App) botsAdvanced(c *ui.Context, p *theme.Palette, st *botsSettingsState, bot *api.BotProfile) {
	T := i18n.T
	sAdvanced(c, p, "bot-page", nil, func() {
		if !bot.IsDefault {
			handle := T("settings.bots.handle", "Handle")
			sRow(c.Key("handle"), p, handle, "", func() {
				in := g3ShellInput(c.Key("ed-slug"), p, &st.editSlug, "").Label(handle).Width(sTextW)
				st.typing = st.typing || in.Focused()
			})
		}
		budget := T("settings.bots.dailyBudget", "Daily budget")
		sRow(c.Key("budget"), p, budget, "", func() {
			sNumUnit(c, p, "USD", 1e8, func() ui.Element {
				in := g3ShellInput(c.Key("ed-budget"), p, &st.editBudget, T("settings.bots.noLimit", "No limit")).Label(budget)
				st.typing = st.typing || in.Focused()
				return in
			})
		})
		if sSwitchRow(c.Key("proactive"), p, T("settings.bots.proactive", "Proactive"), T("settings.bots.proactiveHint", "Allow this bot to run scheduled check-ins and background tasks."), st.editProactive, false) {
			st.editProactive = !st.editProactive
		}
		if sSwitchRow(c.Key("enabled"), p, T("settings.bots.enabled", "Enabled"), T("settings.bots.enabledHint", "Disabled bots do not answer mentions or join rooms."), st.editEnabled, false) {
			st.editEnabled = !st.editEnabled
		}
	})
	if !bot.IsDefault {
		ui.Row(c.Key("del-row")).Children(func() {
			if sActText(c.Key("del"), p, btnGhost, luTrash2, T("settings.bots.deleteBotMenu", "Delete bot…"), st.busy) {
				st.del.ask(*bot)
			}
		})
	}
}
