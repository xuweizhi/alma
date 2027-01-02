package app

import (
	"math"
	"reflect"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// hdtSoundCame has live as it is once that computer has made a sound.
func hdtSoundCame(live *herdr.ScreenLive) {
	f := reflect.ValueOf(live).Elem().FieldByName("st").FieldByName("Sound")
	*(*bool)(unsafe.Pointer(f.UnsafeAddr())) = true
}

// The windows a screen shows in say so by name: the Dock's menu and the
// window switchers list them with every other.
func TestHdtOutName(t *testing.T) {
	o := &hdtRemoteOut{pane: hdtPane{HostName: "hq"}}
	if n := o.name(); !strings.HasPrefix(n, "hq") || !strings.Contains(n, "Remote Desktop") {
		t.Fatalf("the window is called %q", n)
	}
}

// A speaker's volume comes out under the pointer without moving the
// speaker, follows the drag, is muted at its end, and never takes the keys
// from the picture.
func TestHdtVolume(t *testing.T) {
	theme.RegisterFonts()
	for _, place := range []struct {
		name string
		kind hdtOutKind
		w, h int
	}{
		{"window", hdtOutWindow, 900, 540},
		{"smallest window", hdtOutWindow, hdtOwnMinW, hdtOwnMinH},
		{"picture-in-picture", hdtOutPip, 400, 225},
		{"smallest picture-in-picture", hdtOutPip, hdtPipMinW, 95},
	} {
		t.Run(place.name, func(t *testing.T) {
			t.Setenv("ALMA_NATIVE_PREFS", t.TempDir()+"/prefs.json")
			artPrefDel(hdtRemoteMutedPref)
			artPrefDel(hdtRemoteVolumePref)
			a := New()
			pane := &hdtPane{HostID: "mini", HostName: "Studio Mac", Remote: true, Backend: &herdr.Backend{HostID: "mini", Base: "http://127.0.0.1:1"}}
			t.Cleanup(func() {
				for _, st := range a.hdt().remotes {
					st.live.Close()
				}
				a.Close()
				hdtMu.Lock()
				delete(hdtStates, a)
				hdtMu.Unlock()
				artPrefDel(hdtRemoteMutedPref)
				artPrefDel(hdtRemoteVolumePref)
			})
			a.post = func(func()) {}
			a.hdt().sweep = true
			a.current, a.cv.page = "", herdr.ScreenRoute("mini")
			st := a.hdtRemoteFor(pane)
			img, err := ui.DecodeImage(hdtHeaderTestPNG(t, 640, 360))
			if err != nil {
				t.Fatal(err)
			}
			st.img, st.imgW, st.imgH = img, 640, 360
			hdtSoundCame(st.live)
			a.hdtTakeOut(pane, place.kind)
			tt := ui.NewTester(func(c *ui.Context) { a.hdtOutView(c, a.hdtOutOf("mini")) }, place.w, place.h)
			rest := func(d time.Duration) {
				for ; d > 0; d -= 20 * time.Millisecond {
					tt.Advance(20 * time.Millisecond)
				}
			}
			rest(400 * time.Millisecond)
			find := func(s string) ui.Rect {
				t.Helper()
				r, ok := tt.Find(s)
				if !ok {
					t.Fatalf("no %q among %q", s, tt.Texts())
				}
				return r
			}
			sound := func(muted bool, volume float64) {
				t.Helper()
				tt.Frame()
				ls := st.live.State()
				if ls.Muted != muted || math.Abs(ls.Volume-volume) > .03 {
					t.Fatalf("muted %v at %.2f, want %v at %.2f", ls.Muted, ls.Volume, muted, volume)
				}
				if artPrefBool(hdtRemoteMutedPref, false) != muted || math.Abs(hdtRemoteVolume()-volume) > .03 {
					t.Fatalf("keeps %v at %.2f", artPrefBool(hdtRemoteMutedPref, false), hdtRemoteVolume())
				}
			}
			keys := func() {
				t.Helper()
				if want := place.kind == hdtOutWindow; st.focused != want {
					t.Fatalf("the picture has the keys %v, want %v", st.focused, want)
				}
			}
			keys()

			tt.Move(float32(place.w)/2, float32(place.h)-10) // picture-in-picture shows its buttons
			rest(300 * time.Millisecond)
			speaker := find("Mute")
			if tt.HasText("Volume") {
				t.Fatal("the volume is out with the pointer away")
			}
			sx, sy := speaker.X+speaker.W/2, speaker.Y+speaker.H/2
			tt.Move(sx, sy)
			rest(40 * time.Millisecond)
			tt.Move(float32(place.w)/2, float32(place.h)-10)
			rest(200 * time.Millisecond)
			if tt.HasText("Volume") {
				t.Fatal("the pointer passed by, and the volume came out")
			}
			tt.Move(sx, sy)
			rest(400 * time.Millisecond)
			if now := find("Mute"); now != speaker {
				t.Fatalf("the speaker moved from %+v to %+v", speaker, now)
			}
			r := find("Volume")
			if r.X < 0 || r.X+r.W > speaker.X || r.W < 30 {
				t.Fatalf("the volume is %+v, the speaker %+v", r, speaker)
			}
			pad := hdtVolumeLook{padL: 6, padR: 10}
			if place.kind == hdtOutPip {
				pad = hdtVolumeLook{padL: 8, padR: 8}
			}
			at := func(v float32) float32 { return r.X + pad.padL + v*(r.W-pad.padL-pad.padR) }
			mid := r.Y + r.H/2

			tt.Press(at(.5), mid)
			sound(false, .5)
			tt.Move(at(.25), mid)
			sound(false, .25)
			tt.Move(0, float32(place.h)-4) // off the volume, past its end
			rest(300 * time.Millisecond)
			sound(true, 1) // silent, and what it was is kept
			if now := find("Volume"); now != r {
				t.Fatalf("held, the volume went from %+v to %+v", r, now)
			}
			tt.Move(at(.75), mid)
			sound(false, .75)
			tt.Release(at(.75), mid)
			rest(100 * time.Millisecond)
			keys()

			if err := tt.Click("Mute"); err != nil {
				t.Fatal(err)
			}
			sound(true, .75)
			if err := tt.Click("Unmute"); err != nil {
				t.Fatal(err)
			}
			sound(false, .75)
			keys()

			tt.Move(float32(place.w)/2, float32(place.h)-10)
			rest(400 * time.Millisecond)
			if tt.HasText("Volume") {
				t.Fatal("the volume stays out")
			}
			st.live.Close()
			delete(a.hdt().remotes, "mini")
			if v := a.hdtRemoteFor(pane).live.State().Volume; math.Abs(v-.75) > .03 {
				t.Fatalf("connected again, it plays at %.2f", v)
			}
		})
	}
}
