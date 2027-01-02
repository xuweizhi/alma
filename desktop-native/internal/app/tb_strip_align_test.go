package app

import (
	"image"
	"image/color"
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// tbInk is where r's drawn pixels lie in a picture taken at 2x.
func tbInk(img image.Image, r ui.Rect) (ink ui.Rect, ok bool) {
	gray := func(x, y int) int { return int(color.GrayModel.Convert(img.At(x, y)).(color.Gray).Y) }
	x0, y0, x1, y1 := int(r.X*2), int(r.Y*2), int((r.X+r.W)*2), int((r.Y+r.H)*2)
	bg := gray(x0, y0)
	l, t, e, b := x1, y1, x0, y0
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			if d := gray(x, y) - bg; d > 40 || d < -40 {
				l, t, e, b = min(l, x), min(t, y), max(e, x+1), max(b, y+1)
			}
		}
	}
	if e <= l {
		return ui.Rect{}, false
	}
	return ui.Rect{X: float32(l) / 2, Y: float32(t) / 2, W: float32(e-l) / 2, H: float32(b-t) / 2}, true
}

// The title strip's words, the dot between them and its icons stand on one
// centre line whatever the interface's font, and the last button's count
// leaves its icon alone: the words and dots rode .75 over the icons, and a
// pill covered half of the icon (X: LockUrLep).
func TestTbStripOneCentreLine(t *testing.T) {
	prev := i18n.Language()
	t.Cleanup(func() { i18n.SetLanguage(prev) })
	for _, lang := range []string{"zh", "en"} {
		for _, font := range []string{"", "Songti SC", "Times New Roman"} {
			t.Run(lang+"/"+font, func(t *testing.T) {
				i18n.SetLanguage(lang)
				a, ts := liveApp()
				a.settingsTree = map[string]any{"ui": map[string]any{"fontFamily": font}}
				ws := "s1"
				title := map[string]string{"zh": "快速思考", "en": "HEIGHT"}[lang]
				a.threads[0].Title, a.threads[0].WorkspaceID = title, &ws
				ts.data.Thread = a.threads[0]
				a.cv.ws = map[string]*cvWorkspace{ws: {loaded: true, w: &api.CVWorkspace{ID: ws, Name: "s", Path: "/tmp/s", IsSession: true}}}
				a.sidebarShown = false // its row says the title too
				a.sbTouch()
				ts.data.Messages = []api.Message{mustMsg("u1", "user", "hi", 0), mustMsg("a1", "assistant", "hello", 1)}
				ts.data.Messages[1].Message.Metadata = []byte(`{"endResources":[{"type":"url","target":"https://example.com/a","title":"A"},{"type":"url","target":"https://example.com/b","title":"B"}]}`)
				tt := ui.NewTester(a.View, 1100, 300)
				tt.SetScale(2)
				for i := 0; i < 40; i++ {
					tt.Advance(16 * time.Millisecond)
					tt.Frame()
				}
				img := tt.Image()
				find := func(s string) ui.Rect {
					r, ok := tt.Find(s)
					if !ok || r.Y > cvTitleH {
						t.Fatalf("%q is not in the strip: %v", s, r)
					}
					return r
				}
				inkOf := func(what string, r ui.Rect) ui.Rect {
					k, ok := tbInk(img, r)
					if !ok {
						t.Fatalf("%s: nothing is drawn in %v", what, r)
					}
					return k
				}
				mid := func(r ui.Rect) float32 { return r.Y + r.H/2 }
				line := mid(find(i18n.T("sidebar.contextMenu.favorite", "Add to Favorites")))
				level := func(what string, r ui.Rect, slack float64) {
					t.Helper()
					if d := float64(mid(r) - line); math.Abs(d) > slack {
						t.Errorf("%s stands %.2f off the icons' line", what, d)
					}
				}
				count := find(cvMetaCountText(2))
				n := count
				n.W = 8                                             // the figure alone: "messages" has a descender
				level("the title", inkOf("title", find(title)), .8) // a serif's strokes reach lower
				level("the count", inkOf("count", n), .5)

				// Up to the next part's box.
				dot := inkOf("the dot", ui.Rect{X: count.X + count.W + .5, Y: count.Y, W: cvMetaCountEnd + tbToolGap + 3 + cvMetaDot + 3, H: count.H})
				level("the dot", dot, .3)
				if dot.W > 2.5 || dot.H > 2.5 {
					t.Errorf("the dot is %v", dot)
				}

				res := find(mzT("outputsSources", "Outputs & Sources"))
				icon, figure := res, res
				icon.W = srcResPad + tbToolIcon + srcResGap/2
				figure.X += icon.W
				figure.W -= icon.W
				level("the last button", res, .01)
				level("its icon", inkOf("icon", icon), .5)
				level("its count", inkOf("figure", figure), .5)
				if k := inkOf("icon", icon); k.H > tbToolIcon || k.W > tbToolIcon {
					t.Errorf("something stands on the last icon: %v", k)
				}
			})
		}
	}
}
