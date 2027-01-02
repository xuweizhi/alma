package darwin

import "math"

// The arithmetic of SetAspectRatio, away from AppKit: what
// windowWillResize:toSize: answers.

// aspectShape is the ratio a window keeps: of its frame less exW and exH
// (the frame's own edges and SetAspectRatio's extra), no smaller than min.
type aspectShape struct {
	ratio    float64
	exW, exH float64
	min      NSSize
}

func (s aspectShape) heightFor(w float64) float64 { return math.Max(w-s.exW, 1)/s.ratio + s.exH }
func (s aspectShape) widthFor(h float64) float64  { return math.Max(h-s.exH, 1)*s.ratio + s.exW }

// at is the frame size near width w. The shorter side is rounded from the
// longer, so a size asked for by either side comes back to the point.
func (s aspectShape) at(w float64) NSSize {
	w = math.Max(w, math.Max(s.min.Width, s.widthFor(s.min.Height)))
	if s.ratio >= 1 {
		w = math.Round(w)
		return NSSize{Width: w, Height: math.Round(s.heightFor(w))}
	}
	h := math.Round(s.heightFor(w))
	return NSSize{Width: math.Round(s.widthFor(h)), Height: h}
}

// fit answers a resize that is no drag: the side that moves more leads.
func (s aspectShape) fit(ask, cur NSSize) NSSize {
	if math.Abs(ask.Width-cur.Width) >= math.Abs(ask.Height-cur.Height) {
		return s.at(ask.Width)
	}
	return s.at(s.widthFor(ask.Height))
}

// aspectDrag is one live resize of a window that keeps a ratio.
//
// What AppKit proposes depends on what is dragged. By an edge, the other
// side is the window's present one, as last answered. By a corner, both
// sides are the pointer's, counted from where the drag began, whatever was
// answered since. Comparing a corner's proposal with the present size takes
// the last answer for a move of the pointer: the other side then leads, and
// the window jumps between two sizes at every event.
//
// So the pointer's own size is kept: a side that only repeats the window's
// has not been moved. The answer counts from the start of the drag and is
// continuous in both sides, so a corner needs no side that leads.
type aspectDrag struct {
	on         bool
	start, ptr NSSize // the frame as the drag began; the size the pointer asks for
	ask, got   NSSize // the last proposal, less what it repeats; its answer
}

func (d *aspectDrag) begin(frame NSSize) { *d = aspectDrag{on: true, start: frame, ptr: frame} }

func (d *aspectDrag) end() { *d = aspectDrag{} }

// propose answers the proposal ask for a window of size cur.
func (d *aspectDrag) propose(ask, cur NSSize, s aspectShape) NSSize {
	if sameLen(ask.Width, cur.Width) {
		ask.Width = d.ptr.Width
	}
	if sameLen(ask.Height, cur.Height) {
		ask.Height = d.ptr.Height
	}
	x, y := ask.Width-d.start.Width, (ask.Height-d.start.Height)*s.ratio
	d.ask, d.got = ask, s.at(d.start.Width+math.Max(math.Max(x, y), 0)+math.Min(math.Min(x, y), 0))
	d.resized(cur) // no change: nothing else will say that it was taken
	return d.got
}

// resized hears the window's new size. Only a proposal whose answer the
// window took was the pointer's: between them AppKit asks for the size that
// fills the screen, and leaves it at that.
func (d *aspectDrag) resized(frame NSSize) {
	if d.on && sameLen(frame.Width, d.got.Width) && sameLen(frame.Height, d.got.Height) {
		d.ptr = d.ask
	}
}

func sameLen(a, b float64) bool { return math.Abs(a-b) < .5 }
