//go:build darwin

package darwin

import (
	"math"
	"math/rand/v2"
	"testing"
)

// drag is AppKit's side of a live resize, as traced on macOS 27.0: an edge
// proposes the pointer's side with the window's present other one, a corner
// both of the pointer's; after each the fill size is asked for, and left.
type drag struct {
	d          aspectDrag
	s          aspectShape
	start, cur NSSize
	byW, byH   bool
}

func newDrag(s aspectShape, w float64, byW, byH bool) *drag {
	r := &drag{s: s, start: s.at(w), byW: byW, byH: byH}
	r.cur = r.start
	r.d.begin(r.cur)
	return r
}

func (r *drag) to(dx, dy float64) NSSize {
	ask := r.cur
	if r.byW {
		ask.Width = math.Max(r.start.Width+dx, r.s.min.Width)
	}
	if r.byH {
		ask.Height = math.Max(r.start.Height+dy, r.s.min.Height)
	}
	r.cur = r.d.propose(ask, r.cur, r.s)
	r.d.resized(r.cur)
	r.d.propose(NSSize{Width: 1920, Height: 960}, r.cur, r.s)
	return r.cur
}

var aspectShapes = []aspectShape{
	{ratio: 16. / 9, exH: 36, min: NSSize{Width: 420, Height: 240}}, // a remote screen's window
	{ratio: 21. / 9, exH: 36, min: NSSize{Width: 420, Height: 240}},
	{ratio: 9 / 19.5, exH: 36, min: NSSize{Width: 120, Height: 200}}, // a phone's
	{ratio: 1, min: NSSize{Width: 50, Height: 50}},
}

// The pointer wanders at a corner, mostly off the ratio's own diagonal: the
// window moves no further than the pointer makes it, and rests when it does.
func TestAspectCornerFollowsPointer(t *testing.T) {
	for _, s := range aspectShapes {
		rnd := rand.New(rand.NewPCG(1, 2))
		r := newDrag(s, 800, true, true)
		var x, y float64
		for i := range 4000 {
			sx, sy := float64(rnd.IntN(13)-6), float64(rnd.IntN(13)-6)
			if i%400 < 200 { // along one side only, the worst of the fault
				sy = 0
			}
			x, y = min(max(x+sx, -300), 300), min(max(y+sy, -300), 300)
			was := r.cur
			now := r.to(x, y)
			// A side that only repeats the window's is heard one event late.
			if got, most := math.Abs(now.Width-was.Width), 2*(6+6*s.ratio)+2; got > most {
				t.Fatalf("ratio %.2f, step %d: %v to %v for a pointer step of %v,%v", s.ratio, i, was, now, sx, sy)
			}
			r.to(x, y)
			if a, b := r.to(x, y), r.to(x, y); a != b {
				t.Fatalf("ratio %.2f, step %d: at rest, but %v then %v", s.ratio, i, a, b)
			}
			if h := s.heightFor(r.cur.Width); math.Abs(h-r.cur.Height) > math.Max(1, 1/s.ratio) {
				t.Fatalf("ratio %.2f: %v is out of shape, want a height of %v", s.ratio, r.cur, h)
			}
			if r.cur.Width < s.min.Width || r.cur.Height < s.min.Height {
				t.Fatalf("ratio %.2f: %v is under the smallest, %v", s.ratio, r.cur, s.min)
			}
		}
	}
}

// By an edge the window has the pointer's side to the point, out and back.
func TestAspectEdgeFollowsPointer(t *testing.T) {
	for _, s := range aspectShapes {
		for _, byW := range []bool{true, false} {
			r := newDrag(s, 800, byW, !byW)
			for _, d := range []float64{6, 12, 40, 40, 31, 7, 0, -9, -30, -30, -12, 5} {
				now := r.to(d, d)
				if got, want := now.Width, r.start.Width+d; byW && got != want {
					t.Errorf("ratio %.2f, side edge at %v: width %v, want %v", s.ratio, d, got, want)
				}
				if got, want := now.Height, r.start.Height+d; !byW && got != want {
					t.Errorf("ratio %.2f, bottom edge at %v: height %v, want %v", s.ratio, d, got, want)
				}
			}
		}
	}
}
