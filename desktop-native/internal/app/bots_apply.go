package app

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// A bot applies for a position: once a day the server looks at what the
// person's projects ask for and who is missing, and the bot that could do it
// stands first among the bots, asking to be taken on. A click opens what it
// noticed and what it would do; Hire makes it and opens its chat, where it has
// said hello, and Not needed puts it away for good.

// botApply is that dialog, for the applicant id.
type botApply struct {
	id   string // "" once answered or closed
	p    api.BotProposal
	pres presence

	name, desc    string
	avatar, color string
	model         string

	look bool
	pick botAvatarPickerState
	mp   modelPick

	busy bool
	err  string
}

func (d *botApply) begin(p api.BotProposal) {
	in := p.Input
	*d = botApply{pres: d.pres, id: p.ID, p: p, name: in.Name, desc: in.Description,
		avatar: in.Avatar, color: in.Color, model: in.Model}
}

// close leaves the applicant waiting.
func (d *botApply) close() {
	if !d.busy {
		d.id = ""
	}
}

// botApplyText is the applicant in a sentence: who wants to be what.
func botApplyText(p *api.BotProposal) string {
	app := p.Application
	switch {
	case app == nil || app.Title == "":
		return i18n.T("bots.apply.as", "Applying as {{title}}", "title", p.Input.Name)
	case app.Project == "":
		return i18n.T("bots.apply.as", "Applying as {{title}}", "title", app.Title)
	}
	return i18n.T("bots.apply.for", "Applying as {{title}} for {{project}}", "title", app.Title, "project", app.Project)
}

// botApplyShort is that for a sidebar row, which the long one doesn't fit in.
func botApplyShort(p *api.BotProposal) string {
	if app := p.Application; app != nil && app.Title != "" && app.Project != "" {
		return i18n.T("bots.apply.row", "{{title}} for {{project}}", "title", app.Title, "project", app.Project)
	}
	return botApplyText(p)
}

func (a *App) botProposal(id string) *api.BotProposal {
	for i := range a.bots.proposals {
		if a.bots.proposals[i].ID == id {
			return &a.bots.proposals[i]
		}
	}
	return nil
}

// botProposalDrop takes an answered one off the list; a read that started
// before the answer doesn't bring it back.
func (a *App) botProposalDrop(id string) {
	kept := make([]api.BotProposal, 0, len(a.bots.proposals))
	for _, p := range a.bots.proposals {
		if p.ID != id {
			kept = append(kept, p)
		}
	}
	a.bots.proposals = kept
	a.bots.changedAt = time.Now()
	a.sbTouch()
}

// botHire takes the applicant on as the dialog has it, and opens its chat.
func (a *App) botHire(d *botApply) {
	client, name := a.client, strings.TrimSpace(d.name)
	if client == nil || d.busy || d.id == "" || name == "" {
		return
	}
	own := map[string]any{"name": name, "description": strings.TrimSpace(d.desc),
		"avatar": strings.TrimSpace(d.avatar), "color": strings.TrimSpace(d.color)}
	if d.model != "" {
		own["model"] = d.model
	}
	id := d.id
	d.busy, d.err = true, ""
	go func() {
		b, err := client.DecideBotProposal(a.ctx, id, "approve", own)
		a.update(func() {
			d.busy = false
			if err != nil {
				d.err = d6ErrText(err)
				return
			}
			d.id = ""
			a.botProposalDrop(id)
			a.botPut(b)
			a.botsChanged()
			if b != nil {
				a.openBotDM(b.ID)
			}
		})
	}()
}

// botRefuse puts the applicant away. It is gone at once, and the toast can
// take that back.
func (a *App) botRefuse(id string) {
	client, p := a.client, a.botProposal(id)
	if client == nil || p == nil {
		return
	}
	said := i18n.T("bots.apply.refused", "{{name}} won't ask again", "name", p.Input.Name)
	a.botProposalDrop(id)
	decide := func(decision string, then func()) {
		go func() {
			_, err := client.DecideBotProposal(a.ctx, id, decision, nil)
			a.update(func() {
				if err != nil {
					a.showError(d6ErrText(err))
				} else if then != nil {
					then()
				}
				a.botsChanged()
			})
		}()
	}
	decide("deny", func() {
		if it := a.pushToast(toastPlain, said, ""); it != nil && a.bots.recruiting != nil {
			it.action = i18n.T("common.undo", "Undo")
			it.onAction = func() { decide("reopen", nil) }
		}
	})
}

// botLookNow has the server look for open positions now.
func (a *App) botLookNow() {
	client := a.client
	if client == nil || a.bots.looked {
		return
	}
	a.bots.looked = true
	go func() {
		r, err := client.LookForPositions(a.ctx)
		a.update(func() {
			if err != nil {
				a.bots.looked = false
				a.showError(d6ErrText(err))
				return
			}
			a.bots.recruiting = r
			a.botsChanged()
		})
	}()
}

// botLookTold says how the look asked for here ended, once it has: nobody
// applying looks the same as nothing having happened.
func (a *App) botLookTold() {
	r := a.bots.recruiting
	if !a.bots.looked || r == nil || r.Looking {
		return
	}
	a.bots.looked = false
	T := i18n.T
	switch r.Outcome {
	case "none", "quiet":
		a.showToast(T("bots.apply.none", "No open positions right now"))
	case "no_model":
		a.showError(T("bots.apply.noModel", "Pick a model first, so Alma can look at your projects"))
	case "failed":
		a.showError(T("bots.apply.failed", "Couldn't look at your projects. Try again later."))
	}
}

const botApplyW = 460

// botApplyDialog draws d while it is open.
func (a *App) botApplyDialog(c *ui.Context, p *theme.Palette, key string, d *botApply) {
	if d.id != "" && !d.busy && a.bots.loaded && a.botProposal(d.id) == nil {
		d.id = "" // answered somewhere else
	}
	T := i18n.T
	msgDialog(c, p, key, &d.pres, d.id != "", d.close, botApplyW, func() {
		g4DlgHeader(c, p, botApplyText(&d.p), "")
		ui.Column(c).Gap(sgStep16).Padding(sgStep6, sgDialogPad).Children(func() {
			name, role := a.botIdentity(c.Key("who"), p, botIdentityOpt{key: key + "-look", open: &d.look, pick: &d.pick, chats: d == &a.bots.apply,
				avatar: &d.avatar, color: &d.color, seed: d.p.ID, name: &d.name, role: &d.desc, off: d.busy})
			if name.Submitted() || role.Submitted() {
				a.botHire(d)
			}
			if d.p.Reason != "" {
				ui.Column(c.Key("why")).Background(p.Muted).Radius(sgRadius).Padding(sgStep10, sgStep12).Children(func() {
					ui.Text(c, d.p.Reason).FontSize(textSm).LineHeight(1.5).TextColor(p.Foreground).Selectable()
				})
			}
			if app := d.p.Application; app != nil && len(app.Duties) > 0 {
				ui.Column(c.Key("duties")).Gap(sgStep6).Children(func() {
					g4Xs(c, T("bots.apply.duties", "What it will do"), p.MutedForeground).TextAlign(ui.Start)
					for i, s := range app.Duties {
						ui.Row(c.Key(i)).Gap(sgStep10).AlignItems(ui.Start).Children(func() {
							ui.Box(c).Size(4, 4).Radius(2).Margin(7.5, 0, 0, 2).Shrink(0).Background(p.MutedForeground.Alpha(0.6))
							ui.Text(c, s).FontSize(textSm).LineHeight(1.5).TextColor(p.Foreground).Grow(1).Shrink(1).MinWidth(0).Selectable()
						})
					}
				})
			}
			ui.Row(c.Key("model")).Gap(sgDialogGap).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
				ui.Text(c, T("settings.bots.model", "Model")).FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground).Shrink(0)
				a.botModelPick(c, p, &d.mp, d.model, func(v string) { d.model = v })
			})
			if d.err != "" {
				g4Xs(c, d.err, p.Destructive).TextAlign(ui.Start)
			}
		})
		g4DlgFooter(c, func() {
			if g4Btn(c, p, g4B{v: g4Outline, label: T("bots.apply.notNeeded", "Not needed"), disabled: d.busy}).Clicked() {
				id := d.id
				d.close()
				a.botRefuse(id)
			}
			if g4Btn(c, p, g4B{v: g4Primary, label: T("bots.apply.hire", "Hire"), disabled: d.busy || strings.TrimSpace(d.name) == ""}).Clicked() {
				a.botHire(d)
			}
		})
	})
}

// sbBotsApplicants are the applicants at the head of the Bots group.
func (a *App) sbBotsApplicants(c *ui.Context, p *theme.Palette) {
	for i := range a.bots.proposals {
		prop := a.bots.proposals[i]
		says := botApplyText(&prop)
		row := a.sbBotsRow(c, p, "sb-apply-"+prop.ID, says, false)
		row.Tooltip(strings.TrimSpace(says + "\n" + prop.Reason))
		no := false
		row.Children(func() {
			botAvatar(c.Key("av"), p, &prop.Input.Avatar, prop.Input.Color, prop.ID, 16, false)
			sbBotsRowText(c, p, botApplyShort(&prop), false)
			if row.Hovered() {
				b := sbHeadButton(c, p, "no", luX, i18n.T("bots.apply.notNeeded", "Not needed"))
				b.Tooltip(i18n.T("bots.apply.notNeeded", "Not needed"))
				no = b.Clicked()
				return
			}
			ui.Box(c.Key("dot")).Size(6, 6).Radius(3).Margin(0, 7, 0, 0).Shrink(0).Background(p.Primary)
		})
		switch {
		case no:
			a.botRefuse(prop.ID)
		case row.Clicked():
			a.bots.apply.begin(prop)
		}
	}
}

// sbBotsNewRow is the way to the first bot of one's own.
func (a *App) sbBotsNewRow(c *ui.Context, p *theme.Palette) {
	label := i18n.T("settings.bots.newBot", "New bot")
	row := a.sbBotsRow(c, p, "sb-bot-first", label, false)
	row.Children(func() {
		ui.Box(c).Size(16, 16).Shrink(0).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, sbIPlus).Size(13, 13).TextColor(p.MutedForeground)
		})
		ui.Text(c, label).FontSize(mgText).LineHeight(1.4).TextColor(p.MutedForeground).MaxLines(1).Ellipsis("…").Grow(1).MinWidth(0)
	})
	if row.Clicked() {
		a.bots.create.begin("")
	}
}

// botsApplicants are the applicants in Settings.
func (a *App) botsApplicants(c *ui.Context, p *theme.Palette, st *botsSettingsState) {
	if len(a.bots.proposals) == 0 {
		return
	}
	T := i18n.T
	sGroup(c, p, T("bots.apply.title", "Applicants"), func() {
		for i := range a.bots.proposals {
			prop := a.bots.proposals[i]
			sItemRow(c, p, "prop-"+prop.ID, sItem{
				name: botApplyText(&prop), sub: prop.Reason, subLines: 2,
				lead: func() { botAvatar(c.Key("av"), p, &prop.Input.Avatar, prop.Input.Color, prop.ID, 30, false) },
				tail: func() {
					if sButton(c.Key("no"), p, btnGhost, T("bots.apply.notNeeded", "Not needed"), false).Clicked() {
						a.botRefuse(prop.ID)
					}
					if sButton(c.Key("see"), p, btnOutline, T("bots.apply.see", "View"), false).Clicked() {
						st.apply.begin(prop)
					}
				},
			})
		}
	})
}

// botsRecruiting is whether bots apply by themselves, and a look on the spot.
func (a *App) botsRecruiting(c *ui.Context, p *theme.Palette) {
	r := a.bots.recruiting
	if r == nil {
		return
	}
	T := i18n.T
	sGroup(c, p, T("bots.apply.positions", "Open positions"), func() {
		on := a.sw.on("general.botApplications")
		if sSwitchRow(c.Key("on"), p, T("bots.apply.switch", "Let bots apply"),
			T("bots.apply.switchDesc", "Once a day Alma looks at what your projects need, and a bot asks to take it on"), on, false) {
			a.sw.set("general.botApplications", !on)
		}
		if !on {
			return
		}
		sRowOf(c.Key("look"), p, sRowSpec{title: T("bots.apply.look", "Look for open positions"), control: func() {
			label, busy := T("bots.apply.lookNow", "Look now"), a.bots.looked || r.Looking
			if busy {
				label = T("bots.apply.looking", "Looking…")
			}
			if sButton(c.Key("now"), p, btnOutline, label, busy).Clicked() {
				a.botLookNow()
			}
		}})
	})
}
