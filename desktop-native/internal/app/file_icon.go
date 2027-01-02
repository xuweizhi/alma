package app

import (
	"bytes"
	"math"
	"runtime"
	"sync"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/fileicon"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// The icon of a file an agent's reply names is the one the file has in
// Finder: its own when it was given one, else its kind's. Finder draws a kind
// no app here has claimed as an empty page, and there is no Finder on the
// other systems or in a browser: those have their kind's icon in the file
// tree's set (fileicon).

// sysIconPNG is the system's icon of the file at path, or of a kind (an
// extension, or a type's identifier), px points square. sysIconsHere is
// whether the system has any to give. Tests replace both.
var (
	sysIconPNG   = nsIconPNG
	sysIconsHere = runtime.GOOS == "darwin"
)

const (
	sysIconsMax   = 512
	sysIconFolder = "public.folder"
	// No app claims this one: its icon is the empty page.
	sysIconNoKind = "alma-no-such-kind"
)

type sysIconKey struct {
	of   string // a path, or a kind
	kind bool
	px   int
}

type sysIcon struct {
	src  ui.ImageSource // nil: none, or an empty page
	done bool
}

var (
	sysIconsMu sync.Mutex
	sysIcons   = map[sysIconKey]*sysIcon{}
	// A path may be on a disk that answers late: only so many wait for one.
	sysIconPaths = make(chan struct{}, 4)
)

// sysIcon is the system's icon for k. The first time it is asked for off the
// window's thread, and the window drawn again once it is there.
func (a *App) sysIcon(k sysIconKey) sysIcon {
	sysIconsMu.Lock()
	defer sysIconsMu.Unlock()
	if ic := sysIcons[k]; ic != nil {
		return *ic
	}
	if len(sysIcons) >= sysIconsMax {
		for old := range sysIcons {
			delete(sysIcons, old)
			break
		}
	}
	ic := &sysIcon{}
	sysIcons[k] = ic
	go func() {
		if !k.kind {
			sysIconPaths <- struct{}{}
			defer func() { <-sysIconPaths }()
		}
		src := sysIconLoad(k)
		a.update(func() {
			sysIconsMu.Lock()
			ic.src, ic.done = src, true
			sysIconsMu.Unlock()
		})
	}()
	return *ic
}

func sysIconLoad(k sysIconKey) ui.ImageSource {
	b := sysIconPNG(k.of, k.kind, float64(k.px))
	if len(b) == 0 || bytes.Equal(b, sysIconPNG(sysIconNoKind, true, float64(k.px))) {
		return nil
	}
	src, err := ui.DecodeImage(b)
	if err != nil {
		return nil
	}
	releaseBitmapPixels(src)
	return src
}

// drawFileIcon draws the icon of the file called name in r, a square. abs is
// where it is on this computer, "" for one that isn't here.
func (a *App) drawFileIcon(pt *ui.Painter, r ui.Rect, name, abs string, dir bool, ink ui.Color) {
	kind := msgExt(name)
	if dir {
		kind = sysIconFolder
	}
	if s := pt.Scale(); s > 0 { // on whole pixels, or its marks blur
		r.X, r.Y = float32(math.Round(float64(r.X*s)))/s, float32(math.Round(float64(r.Y*s)))/s
	}
	if sysIconsHere {
		// The system has a drawing made for 32 pixels, its marks heavier
		// than the large one's: 16 points on a Retina display.
		px := 32
		if r.W*pt.Scale() > 36 {
			px = 64
		}
		if abs != "" && !pathForeign(abs) { // slow_paths.go
			if ic := a.sysIcon(sysIconKey{abs, false, px}); ic.src != nil {
				pt.Image(ic.src, r, ui.Contain)
				return
			}
		}
		if kind != "" {
			ic := a.sysIcon(sysIconKey{kind, true, px})
			if ic.src != nil {
				pt.Image(ic.src, r, ui.Contain)
				return
			}
			if !ic.done {
				return // the room it will take
			}
		}
	}
	in := r.W * .06
	r = ui.Rect{X: r.X + in, Y: r.Y + in, W: r.W - 2*in, H: r.H - 2*in}
	if dir {
		pt.Icon(luFolder, r, ink)
	} else if svg := fileicon.For(name); svg != nil {
		pt.Image(svg, r, ui.Contain)
	} else {
		pt.Icon(icFile, r, ink)
	}
}

// replyFileMark is the mark of a file's row in a reply (reply_rows.go).
func (a *App) replyFileMark(c *ui.Context, p *theme.Palette, name, abs string, dir bool) func() {
	return func() {
		ui.Box(c).Size(replyMark, replyMark).Draw(func(pt *ui.Painter, r ui.Rect) {
			a.drawFileIcon(pt, r, name, abs, dir, p.MutedForeground)
		})
	}
}
