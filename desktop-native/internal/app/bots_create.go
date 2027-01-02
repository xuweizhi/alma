package app

import (
	"cmp"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// botCreate is the "New bot" dialog, the one way a bot is made: from
// Settings, from the sidebar's +, and from a room, which the bot then joins.
// The three had a form each, and none of them the same fields. A template
// made its bot the moment it was clicked; here it fills the form in, and the
// bot is made when Create is pressed.
type botCreate struct {
	open bool
	pres presence
	room string // the room it joins, "" for none

	name, desc    string
	avatar, color string
	model         string

	look  bool // the face's choices are open
	pick  botAvatarPickerState
	mp    modelPick
	role  botRolePick
	tpl   string  // the template picked
	was   botFill // what was last filled in: the rest was typed
	start botFill // the face it opened with

	busy bool
	err  string
}

// botFill is what a template or a role file fills in.
type botFill struct{ name, desc, avatar, color string }

// begin opens a fresh form with a face of its own.
func (d *botCreate) begin(room string) {
	h := botAvatarHash(fmt.Sprint(room, time.Now().UnixNano()))
	d.start = botFill{
		avatar: botAvatarToken(int(h%uint32(len(botAvatarShapes))), 0),
		color:  botAvatarPalette[int((h>>16)%uint32(len(botAvatarPalette)))].hex,
	}
	*d = botCreate{pres: d.pres, open: true, room: room, start: d.start,
		avatar: d.start.avatar, color: d.start.color, was: d.start}
}

func (d *botCreate) cancel() {
	if !d.busy {
		d.open = false
	}
}

// fill puts f in the fields that are empty or still hold what was filled in
// before; what the user typed or chose stays.
func (d *botCreate) fill(f botFill) {
	put := func(v, was *string, now string) {
		if strings.TrimSpace(*v) == "" || *v == *was {
			*v = now
		}
		*was = now
	}
	put(&d.name, &d.was.name, f.name)
	put(&d.desc, &d.was.desc, f.desc)
	put(&d.avatar, &d.was.avatar, f.avatar)
	put(&d.color, &d.was.color, f.color)
	d.pick.syncedFor = ""
	d.err = ""
}

// pickTemplate fills the form from t, or lets go of it when it was picked.
func (d *botCreate) pickTemplate(t api.BotTemplate) {
	if d.tpl == t.ID {
		d.tpl = ""
		d.fill(d.start)
		return
	}
	d.tpl, d.role.role = t.ID, ""
	d.fill(botFill{name: botTemplateLabel(t), desc: t.Description, avatar: t.Avatar, color: t.Color})
}

// botCreateRun makes the bot; made runs with it on the UI thread. One that
// was made and could not join its room is offered by the room's members
// popover like any other bot.
func (a *App) botCreateRun(d *botCreate, made func(b *api.BotProfile)) {
	client, name := a.client, strings.TrimSpace(d.name)
	if client == nil || d.busy || name == "" {
		return
	}
	body := map[string]any{"name": name, "description": strings.TrimSpace(d.desc),
		"avatar": strings.TrimSpace(d.avatar), "color": strings.TrimSpace(d.color)}
	if d.model != "" {
		body["model"] = d.model
	}
	d.role.into(body)
	tpl, room := d.tpl, d.room
	d.busy, d.err = true, ""
	go func() {
		var b *api.BotProfile
		var err error
		if tpl != "" {
			b, err = client.CreateBotFromTemplate(a.ctx, tpl, body)
		} else {
			b, err = client.CreateBot(a.ctx, body)
		}
		if err != nil {
			a.update(func() { d.busy, d.err = false, d6ErrText(err) })
			return
		}
		var joined *api.BotRoom
		if room != "" {
			joined, err = client.AddRoomMember(a.ctx, room, b.ID, "member")
		}
		a.update(func() {
			a.botPut(b)
			if err != nil {
				a.showError(d6ErrText(err))
			}
			if room != "" {
				a.botRoomPut(room, joined)
			}
			d.busy, d.open = false, false
			if made != nil {
				made(b)
			}
			a.botsChanged()
		})
	}()
}

// botCreateW is the dialog's width.
const botCreateW = 440

func (a *App) botCreateDialog(c *ui.Context, p *theme.Palette, key string, d *botCreate, made func(b *api.BotProfile)) {
	T := i18n.T
	msgDialog(c, p, key, &d.pres, d.open, d.cancel, botCreateW, func() {
		g4DlgHeader(c, p, T("settings.bots.newBot", "New bot"), "")
		ui.Column(c).Gap(sgDialogGap).Padding(sgStep6, sgDialogPad).Children(func() {
			name, role := a.botIdentity(c.Key("who"), p, botIdentityOpt{key: key + "-look", open: &d.look, pick: &d.pick, chats: d == &a.bots.create,
				avatar: &d.avatar, color: &d.color, seed: "new", name: &d.name, role: &d.desc, off: d.busy})
			if d.pres.entering {
				name.Focus()
			}
			if name.Submitted() || role.Submitted() {
				a.botCreateRun(d, made)
			}
			a.botCreateStart(c.Key("start"), p, d)
			ui.Row(c.Key("model")).Gap(sgDialogGap).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
				ui.Text(c, T("settings.bots.model", "Model")).FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground).Shrink(0)
				a.botModelPick(c, p, &d.mp, d.model, func(v string) { d.model = v })
			})
			if d.err != "" {
				g4Xs(c, d.err, p.Destructive).TextAlign(ui.Start)
			}
		})
		g4DlgFooter(c, func() {
			if g4Btn(c, p, g4B{v: g4Outline, label: T("common.cancel", "Cancel"), disabled: d.busy}).Clicked() {
				d.cancel()
			}
			off := d.busy || strings.TrimSpace(d.name) == ""
			if g4Btn(c, p, g4B{v: g4Primary, label: T("settings.bots.createBot", "Create bot"), disabled: off}).Clicked() {
				a.botCreateRun(d, made)
			}
		})
	})
}

// botCreateStart is what a bot can start from: the templates, and a role
// file on this computer. One at a time.
func (a *App) botCreateStart(c *ui.Context, p *theme.Palette, d *botCreate) {
	if len(a.bots.templates) == 0 && len(a.bots.roles.Roles) == 0 && a.bots.roles.Collections == nil {
		return
	}
	ui.Column(c).Gap(sgInlineX).Children(func() {
		g4Xs(c, i18n.T("settings.bots.fromTemplate", "From a template"), p.MutedForeground).TextAlign(ui.Start)
		ui.Row(c).Gap(sgStep6).Wrap().Children(func() {
			for _, t := range a.bots.templates {
				if botStartChip(c.Key("tpl-"+t.ID), p, t, d.tpl == t.ID, d.busy) {
					d.pickTemplate(t)
				}
			}
			had := d.role.role
			var name, desc string
			a.botRoleChip(c, p, &d.role, &name, &desc, d.busy)
			switch {
			case d.role.role == had:
			case d.role.role == "":
				d.fill(d.start)
			default:
				d.tpl = ""
				d.fill(botFill{name: name, desc: desc, avatar: d.start.avatar, color: d.start.color})
			}
		})
	})
}

// botStartChip is a template to start from: its face and its name.
func botStartChip(c *ui.Context, p *theme.Palette, t api.BotTemplate, on, off bool) bool {
	label := botTemplateLabel(t)
	b := ui.ButtonBase(c).Height(26).Radius(radiusSm).Padding(0, 8.5).
		AlignItems(ui.Center).Gap(5).Label(label).Selected(on).Disabled(off)
	hov := b.Hovered() && !off
	bg, fg := btnColors(p, btnOutline, hov)
	if on {
		bg, fg = p.Foreground.Alpha(0.1), p.Foreground
	}
	b.Background(bg)
	fg = w3Button(b, btnOutline, hov, b.Pressed() && !off, fg)
	mgPress(b, .96, b.Pressed() && !off)
	b.Transition(colorFade(hoverDuration))
	b.Children(func() {
		av := t.Avatar
		botAvatar(c.Key("av"), p, &av, t.Color, t.ID, 16, false)
		ui.Text(c.Key("lbl"), label).FontSize(textSm).FontWeight(500).LineHeight(lhSm).TextColor(fg).MaxLines(1).Unselectable()
	})
	return b.Clicked()
}

// botIdentityOpt is who a bot is: its face, name and role, as the dialog
// that makes it and its page both show them.
type botIdentityOpt struct {
	key           string
	open          *bool // the face's choices are open
	pick          *botAvatarPickerState
	avatar, color *string
	seed          string
	name, role    *string
	hint          string // in the name's place while it is empty
	off           bool
	chats         bool // drawn over the chats, not in Settings
}

// botIdentityFace is the face's tile: as tall as the two fields beside it.
const botIdentityFace = 2*swControlH + sgStep6

// botIdentity draws the face with the name and the role beside it. A click
// on the face opens its choices under them, and the face shows each one as
// it is picked.
func (a *App) botIdentity(c *ui.Context, p *theme.Palette, o botIdentityOpt) (name, role ui.Element) {
	T := i18n.T
	ui.Column(c).Gap(sgStep12).Children(func() {
		ui.Row(c).Gap(sgStep12).AlignItems(ui.Center).Children(func() {
			face := ui.ButtonBase(c.Key("face")).Size(botIdentityFace, botIdentityFace).Radius(sgRadius).Shrink(0).
				AlignItems(ui.Center).Justify(ui.Center).
				Label(T("settings.bots.change", "Change")).Tooltip(T("settings.bots.avatar", "Avatar")).Disabled(o.off)
			bg, pen := p.Muted, p.MutedForeground
			if (face.Hovered() || *o.open) && !o.off {
				bg, pen = pillHover(p), p.Foreground
			}
			face.Background(bg).Transition(colorFade(hoverDuration))
			mgPress(face, .97, face.Pressed() && !o.off)
			if face.Clicked() {
				*o.open = !*o.open
			}
			face.Children(func() {
				botAvatarSpecView(c.Key("av"), p, resolveBotAvatar(o.avatar, o.seed), botAccentColor(*o.color, ui.Hex(botAvatarDefaultColor)),
					o.seed, 44, false, o.pick.blinking(c))
				ui.Row(c.Key("pen")).Absolute().Right(-sgStep4).Bottom(-sgStep4).Size(20, 20).Radius(999).
					AlignItems(ui.Center).Justify(ui.Center).Background(p.Popover).Border(1, p.Border).PassThrough().Children(func() {
					ui.Icon(c, luPencil).Size(10, 10).TextColor(pen)
				})
			})
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(sgStep6).Children(func() {
				title := T("settings.bots.name", "Name")
				name = g3ShellInput(c.Key("name"), p, o.name, cmp.Or(o.hint, title)).Label(title)
				role = g3ShellInput(c.Key("role"), p, o.role, T("settings.bots.rolePlaceholder", "What it is good at")).
					Label(T("settings.bots.description", "Role"))
			})
		})
		sFoldBody(c, "look", *o.open, foldOpts{over: sgStep12}, func() {
			win := a.settingsParent()
			if o.chats {
				win = a.win
			}
			botAvatarChoices(c.Key(o.key), p, o.key, func(got func(id string)) { a.botPicPick(win, got) }, o.pick, o.avatar, o.color, o.seed)
		})
	})
	return name, role
}

// botModelPick is the model a bot answers with: the list the other model
// settings open, with its search, the providers and the favourites. "" is
// the default model.
func (a *App) botModelPick(c *ui.Context, p *theme.Palette, st *modelPick, value string, set func(v string)) {
	T := i18n.T
	def := T("settings.bots.defaultModel", "Default model")
	var cur *api.Model
	for i := range a.models {
		if a.models[i].Key() == value {
			cur = &a.models[i]
		}
	}
	label := def
	switch {
	case cur != nil:
		label = cmp.Or(cur.Name, cur.ID)
		if h := botHarness(cur); h != almaHarness {
			label = botRanLabel("", h, label) // the same model may be on offer in both
		}
	case value != "":
		label = value[strings.Index(value, ":")+1:]
	}
	opt := pickOpt{label: label, open: st.open, empty: value == ""}
	if cur != nil {
		opt.lead = func(ui.Color) { provLogo(c, p, cur.ProviderType, cur.ProviderIcon, 13, p.Foreground.Alpha(0.4)) }
	}
	trig := mgPick(c, p, "model-pick", opt).MaxWidth(280)
	if trig.Clicked() || sTakeEnter() {
		if st.open = !st.open; st.open {
			st.search, st.hi, st.focused = "", 0, false
		}
	}
	st.width, st.none = 320, def
	st.pick = func(m api.Model) {
		if m.ID == "" {
			set("")
			return
		}
		set(m.Key())
	}
	a.modelPopover(c, p, st, trig, a.models, value, value, true)
}
