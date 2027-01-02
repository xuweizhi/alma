//go:build darwin && sqreal

package darwin

// Real AppKit test of SetAspectRatio: a window dragged by its edges and
// its corner goes the pointer's way, step by step, and never springs back
// to a size it had before.
//
//	go test -tags sqreal -count=1 -run AspectLive -v ./internal/darwin

import (
	"math"
	"testing"
	"time"

	"github.com/ebitengine/purego"

	"github.com/egoist/mygo/internal/platform"
)

type aspectH struct {
	sqH
	sizes *[]NSSize
	w     **window
}

func (h aspectH) Resized() {
	if *h.w != nil {
		*h.sizes = append(*h.sizes, msgRect((*h.w).win, sel("frame")).Size)
	}
}

var (
	cgMouse   func(source uintptr, typ uint32, at NSPoint, button uint32) uintptr
	cgPost    func(tap uint32, event uintptr)
	cgMayPost func() bool
)

func TestAspectLiveResize(t *testing.T) {
	purego.RegisterLibFunc(&cgMouse, libCG, "CGEventCreateMouseEvent")
	purego.RegisterLibFunc(&cgPost, libCG, "CGEventPost")
	purego.RegisterLibFunc(&cgMayPost, libCG, "CGPreflightPostEventAccess")
	if !cgMayPost() {
		t.Skip("needs the Accessibility permission to move the pointer")
	}
	const ratio, bar = 1.6, 36
	for _, c := range []struct {
		name   string
		fx, fy float64 // where on the frame the press is, from the bottom left
		dx, dy float64 // one step of the pointer
		dw     float64 // the width it makes, a step
	}{
		{"right edge", 1, .5, 6, 0, 6},
		{"right edge in", 1, .5, -6, 0, -6},
		{"bottom edge", .5, 0, 0, -6, 9.6},
		{"bottom edge in", .5, 0, 0, 6, -9.6},
		{"corner", 1, 0, 6, -4, 6.4},
		{"corner in", 1, 0, -6, 4, -6.4},
		{"corner sideways", 1, 0, 6, 0, 6},
		{"corner sideways in", 1, 0, -6, 0, -6},
		{"corner down", 1, 0, 0, -6, 9.6},
		{"corner up", 1, 0, 0, 6, -9.6},
		{"corner across", 1, 0, 9, 3, 4.2},
	} {
		t.Run(c.name, func(t *testing.T) {
			var w *window
			var sizes []NSSize
			sqOn(func() {
				loadSurface()
				b := New()
				theBackend = b
				pw, err := b.NewWindow(&platform.WindowOptions{
					X: 40, Y: 40, Width: 640, Height: 400 + bar, TitleBarStyle: "hidden",
					Resizable: true, Closable: true, Minimizable: true, HasShadow: true,
				}, aspectH{sizes: &sizes, w: &w})
				if err != nil {
					t.Fatal(err)
				}
				w = pw.(*window)
				w.SetAspectRatio(ratio, platform.Size{Height: bar})
				w.SetMinimumSize(platform.Size{Width: 300, Height: 200})
				pw.Show()
				send(w.win, "setLevel:", 3) // over whatever else is open there
				send(w.win, "orderFrontRegardless")
			})
			defer sqOn(func() { w.Close() })
			time.Sleep(400 * time.Millisecond)
			var at NSPoint // on the screen
			var height float64
			sqOn(func() {
				f := msgRect(w.win, sel("frame"))
				at = NSPoint{X: f.Origin.X + f.Size.Width*c.fx, Y: f.Origin.Y + f.Size.Height*c.fy}
				if c.fx == 1 {
					at.X -= 2
				}
				if c.fy == 0 {
					at.Y += 2
				}
				sizes = nil
				height = primaryScreenHeight()
			})
			// The window server starts a resize, so the presses are the
			// system's, not events made for the application.
			post := func(typ uint32) {
				ev := cgMouse(0, typ, NSPoint{X: at.X, Y: height - at.Y}, 0)
				cgPost(0, ev) // kCGHIDEventTap
				cfRelease(ev)
			}
			const moved, down, up, dragged = 5, 1, 2, 6 // kCGEvent…
			post(moved)
			time.Sleep(150 * time.Millisecond)
			post(down)
			const steps = 20
			for range steps {
				time.Sleep(25 * time.Millisecond)
				at.X, at.Y = at.X+c.dx, at.Y+c.dy
				post(dragged)
			}
			time.Sleep(25 * time.Millisecond)
			post(up)
			time.Sleep(200 * time.Millisecond)
			var got []NSSize
			sqOn(func() { got = sizes })
			t.Logf("sizes %v", got)
			if len(got) < steps/2 {
				t.Fatalf("the window was resized %d times, by %d steps", len(got), steps)
			}
			was := NSSize{Width: 640, Height: 400 + bar}
			for i, s := range got {
				if (s.Width-was.Width)*c.dw < 0 {
					t.Errorf("resize %d went back, from %v to %v", i, was, s)
				}
				if h := s.Width/ratio + bar; math.Abs(h-s.Height) > 1 {
					t.Errorf("resize %d: %v is out of shape, want a height of %v", i, s, h)
				}
				was = s
			}
			if want := 640 + steps*c.dw; math.Abs(was.Width-want) > 2 {
				t.Errorf("ended at %v, want a width of %v", was, want)
			}
		})
	}
}
