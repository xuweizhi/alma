package app

// The speaker of another computer's screen, and of a page in its browser:
// a click mutes it here, and its volume slides out beside it under the
// pointer. What plays there stays as loud as it is there.

import (
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

const (
	hdtRemoteMutedPref  = "herdr-remote-screen-muted"
	hdtRemoteVolumePref = "herdr-remote-screen-volume"

	// hdtVolumeHeard is the least that unmuting plays at.
	hdtVolumeHeard = 0.1
)

// hdtRemoteVolume is how loud other computers play here, 0 to 1, as last set.
func hdtRemoteVolume() float64 {
	v := 1.0
	artPrefGet(hdtRemoteVolumePref, &v)
	return min(1, max(0, v))
}

// hdtSpeaker is one stream's sound, as its button shows and sets it.
type hdtSpeaker struct {
	muted     bool
	volume    float64
	setMuted  func(bool)
	setVolume func(float64)
}

func hdtScreenSpeaker(st *hdtRemoteState, ls herdr.ScreenLiveState) hdtSpeaker {
	return hdtSpeaker{
		muted: ls.Muted, volume: ls.Volume,
		setMuted: func(m bool) {
			artPrefSet(hdtRemoteMutedPref, m)
			st.live.SetMuted(m)
		},
		setVolume: func(v float64) {
			artPrefSet(hdtRemoteVolumePref, v)
			st.live.SetVolume(v)
		},
	}
}

func hdtBrowserSpeaker(st *hdtBrowserState, ls herdr.BrowserLiveState) hdtSpeaker {
	return hdtSpeaker{
		muted: ls.Muted, volume: ls.Volume,
		setMuted: st.live.SetMuted,
		setVolume: func(v float64) {
			artPrefSet(hdtRemoteVolumePref, v)
			st.live.SetVolume(v)
		},
	}
}

func (sp hdtSpeaker) look() (*ui.SVG, string) {
	if sp.muted {
		return apIVolumeX, i18n.T("herdr.remoteBrowser.unmute", "Unmute")
	}
	return hdtIconVolume2, i18n.T("herdr.remoteBrowser.mute", "Mute")
}

// hdtSoundButton is the speaker in a bar.
func hdtSoundButton(c *ui.Context, p *theme.Palette, sp hdtSpeaker) {
	look := hdtVolumeLook{w: 76, h: 26, padL: 6, padR: 10, track: p.Foreground.Alpha(0.14), fill: p.Foreground.Alpha(0.6), thumb: p.Foreground}
	hdtVolume(c.Key("sound"), sp, look, func() (bool, bool) {
		icon, tip := sp.look()
		b := z6Title(c, p, hdtGhost(c.Key("mute"), icon, 26, 13, radiusMd, p.MutedForeground, p.Foreground, p.Muted, tip, false), tip)
		return b.Clicked(), b.FocusVisible()
	})
}

// hdtPipSound is the speaker of a picture-in-picture w wide; whether the
// pointer holds its volume, which may take it out of the window.
func (a *App) hdtPipSound(c *ui.Context, sp hdtSpeaker, w float32) bool {
	const others = 2*8 + 4*24 + 3*5 // its buttons, the gaps and the edges
	white := func(a float32) ui.Color { return ui.RGBA(255, 255, 255, a) }
	look := hdtVolumeLook{w: min(70, w-others), h: 24, padL: 8, padR: 8, gap: 5, radius: 7, bg: ui.RGBA(28, 28, 30, 0.55),
		track: white(0.3), fill: white(0.9), thumb: white(1)}
	return hdtVolume(c.Key("sound"), sp, look, func() (bool, bool) {
		icon, tip := sp.look()
		return a.bpPipBtn(c, "hdt-pip-sound", icon, tip), false
	})
}

// hdtVolumeLook is the volume, w×h with the gap to the speaker.
type hdtVolumeLook struct {
	w, h, padL, padR, gap, radius float32
	bg, track, fill, thumb        ui.Color
}

type (
	hdtVolumeKey     struct{}
	hdtVolumeOpenKey struct{}
)

// hdtVolumeState is what a speaker keeps between frames.
type hdtVolumeState struct {
	over time.Time // since when the pointer is on it
	keys bool      // the keyboard is on the speaker or its volume
	held bool      // the pointer holds the volume
	from float64   // the volume as it took it
}

// hdtVolumeDwell is how long the pointer rests on a speaker before its
// volume comes out, which one on its way past doesn't.
const hdtVolumeDwell = 90 * time.Millisecond

// hdtVolume is a speaker, which button draws (was it clicked, is the
// keyboard on it), and its volume beside it while the pointer is on
// either. It reports whether the pointer holds the volume.
func hdtVolume(c *ui.Context, sp hdtSpeaker, look hdtVolumeLook, button func() (clicked, keys bool)) bool {
	row := ui.Row(c).AlignItems(ui.Center).Shrink(0).KeepFocus() // the keys stay with the picture
	st := ui.Local(row, hdtVolumeKey{}, func() hdtVolumeState { return hdtVolumeState{} })
	out := st.held || st.keys
	if !row.Hovered() {
		st.over = time.Time{}
	} else {
		if st.over.IsZero() {
			st.over = c.Now()
		}
		if wait := hdtVolumeDwell - c.Now().Sub(st.over); wait > 0 {
			c.After(wait)
		} else {
			out = true
		}
	}
	open := boolf(out)
	if !c.Preferences().ReduceMotion {
		open = row.AnimateWith(hdtVolumeOpenKey{}, open, 180*time.Millisecond, hdtFullEase)
	}
	row.Children(func() {
		keys, held := false, false
		if open > 0 && look.w > look.padL+look.padR {
			// It comes out from behind the speaker, which stays where it is.
			ui.Box(c.Key("volume")).Width(open * look.w).Height(look.h).Shrink(0).Clip().Opacity(open).Children(func() {
				s := hdtVolumeSlider(c, sp, look, st)
				keys = s.FocusVisible()
				_, _, held = s.Dragged() // wherever the pointer has got to
			})
		}
		st.held = held
		clicked, on := button()
		st.keys = keys || on
		if clicked {
			if sp.muted && sp.volume < hdtVolumeHeard {
				sp.setVolume(hdtVolumeHeard)
			}
			sp.setMuted(!sp.muted)
		}
	})
	return st.held
}

// hdtVolumeSlider is the volume itself: all the way down is muted, and
// what unmutes it then is the volume it had.
func hdtVolumeSlider(c *ui.Context, sp hdtSpeaker, look hdtVolumeLook, st *hdtVolumeState) ui.Element {
	const thumb, line = 9, 3
	shown := sp.volume
	if sp.muted {
		shown = 0
	}
	v := shown
	w := look.w - look.gap
	s := ui.SliderBase(c, &v, 0, 1).Step(0.01).Absolute().Right(look.gap).Top(0).Size(w, look.h).
		Padding(0, look.padR, 0, look.padL).Radius(look.radius).Background(look.bg).
		Label(i18n.T("herdr.remoteScreen.volume", "Volume"))
	_, _, held := s.Dragged()
	if held && !st.held {
		st.from = sp.volume
	}
	if s.Changed() && v != shown {
		switch {
		case v > 0:
			sp.setVolume(v)
			if sp.muted {
				sp.setMuted(false)
			}
		default:
			sp.setMuted(true) // first: the volume it had isn't to be heard
			if held {
				sp.setVolume(st.from)
			}
		}
	}
	s.Draw(func(pt *ui.Painter, r ui.Rect) {
		x, n, mid := r.X+look.padL, r.W-look.padL-look.padR, r.Y+r.H/2
		at := x + n*float32(v)
		pt.Fill(ui.Rect{X: x, Y: mid - line/2., W: n, H: line}, look.track, line/2.)
		pt.Fill(ui.Rect{X: x, Y: mid - line/2., W: at - x, H: line}, look.fill, line/2.)
		pt.Fill(ui.Rect{X: at - thumb/2., Y: mid - thumb/2., W: thumb, H: thumb}, look.thumb, thumb/2.)
	})
	return s
}
