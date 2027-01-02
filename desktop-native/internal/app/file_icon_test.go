package app

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

func flatPNG(c color.Color) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	for y := range 32 {
		for x := range 32 {
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

// sysIconsFake answers for the system's icons: a dmg's red, the file at own
// green, and the empty page for the rest.
func sysIconsFake(t *testing.T, own string) {
	t.Helper()
	get, here := sysIconPNG, sysIconsHere
	red, green, blank := flatPNG(color.NRGBA{255, 0, 0, 255}), flatPNG(color.NRGBA{0, 255, 0, 255}), flatPNG(color.White)
	sysIconsHere = true
	sysIconPNG = func(of string, kind bool, px float64) []byte {
		switch {
		case !kind && of == own:
			return green
		case kind && of == "dmg", !kind && strings.HasSuffix(of, ".dmg"):
			return red
		}
		return blank
	}
	clean := func() {
		sysIconsMu.Lock()
		clear(sysIcons)
		sysIconsMu.Unlock()
	}
	clean()
	t.Cleanup(func() { sysIconPNG, sysIconsHere = get, here; clean() })
}

// inkOf counts img's points of a strong colour: red, green, and any other.
func inkOf(img image.Image) (red, green, other int) {
	for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y; y++ {
		for x := img.Bounds().Min.X; x < img.Bounds().Max.X; x++ {
			r, g, b, _ := img.At(x, y).RGBA()
			r, g, b = r>>8, g>>8, b>>8
			switch {
			case r > 230 && g < 30 && b < 30:
				red++
			case g > 230 && r < 30 && b < 30:
				green++
			case max(r, g, b)-min(r, g, b) > 70:
				other++
			}
		}
	}
	return red, green, other
}

// fileIconFrames draws build until ok, with what it loads let in.
func fileIconFrames(t *testing.T, w, h int, build func(a *App, c *ui.Context), ok func(tt *ui.Tester) bool) *ui.Tester {
	t.Helper()
	ch := make(chan func(), 1024)
	a := New()
	t.Cleanup(a.Close)
	a.post = func(fn func()) { ch <- fn }
	tt := ui.NewTester(func(c *ui.Context) { build(a, c) }, w, h)
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
		for len(ch) > 0 {
			(<-ch)()
		}
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
		if ok(tt) {
			break
		}
	}
	return tt
}

// A file's icon is the one the system has for that very file, then for its
// kind; where that is the empty page, the file tree's.
func TestFileIconIsTheFilesOwn(t *testing.T) {
	sysIconsFake(t, "/o/mine.dmg")
	for _, tc := range []struct{ name, abs, want string }{
		{"mine.dmg", "/o/mine.dmg", "green"},
		{"a.dmg", "/o/a.dmg", "red"},
		{"far.dmg", "", "red"},
		{"app.apk", "/o/app.apk", "other"},
	} {
		got := ""
		fileIconFrames(t, 40, 40, func(a *App, c *ui.Context) {
			ui.Box(c).Fill().Background(paletteSoftDark.Background).Children(func() {
				ui.Box(c).Size(16, 16).Draw(func(pt *ui.Painter, r ui.Rect) {
					a.drawFileIcon(pt, r, tc.name, tc.abs, false, paletteSoftDark.MutedForeground)
				})
			})
		}, func(tt *ui.Tester) bool {
			switch red, green, other := inkOf(tt.Image()); {
			case green > 100:
				got = "green"
			case red > 100:
				got = "red"
			case other > 20:
				got = "other"
			}
			return got == tc.want
		})
		if got != tc.want {
			t.Errorf("%s at %q is drawn %q, want %q", tc.name, tc.abs, got, tc.want)
		}
	}
}

// The system's empty page is told from an icon, by a file's path and by its
// kind alike.
func TestSysIconsOfThisMac(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS only")
	}
	dir := t.TempDir()
	at := func(name string) string {
		f := filepath.Join(dir, name)
		if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		return f
	}
	for _, tc := range []struct {
		k    sysIconKey
		want bool
	}{
		{sysIconKey{"dmg", true, 32}, true},
		{sysIconKey{"zip", true, 64}, true},
		{sysIconKey{sysIconFolder, true, 32}, true},
		{sysIconKey{at("a.dmg"), false, 32}, true},
		{sysIconKey{dir, false, 32}, true},
		{sysIconKey{"alma-nothing-has-this", true, 32}, false},
		{sysIconKey{at("a.alma-nothing-has-this"), false, 32}, false},
		{sysIconKey{filepath.Join(dir, "gone.alma-nothing-has-this"), false, 32}, false},
	} {
		if got := sysIconLoad(tc.k) != nil; got != tc.want {
			t.Errorf("%+v has an icon: %v, want %v", tc.k, got, tc.want)
		}
	}
}

func TestHdcWebFile(t *testing.T) {
	for in, want := range map[string]string{
		"https://github.com/o/r/releases/download/v1/IchorCast-0.42.1-arm64.dmg": "IchorCast-0.42.1-arm64.dmg",
		"https://e.com/a/Report%20Q3.pdf?dl=1#p2":                                "Report Q3.pdf",
		"https://github.com/o/r":                                                 "",
		"https://x.ai":                                                           "",
		"https://files.zip":                                                      "",
		"https://github.com/o/site.ai":                                           "",
		"https://e.com/docs/index.html":                                          "",
		hdcFileScheme + "a.dmg":                                                  "",
	} {
		if got := hdcWebFile(in); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
	const dmg = "https://e.com/v1/a.dmg"
	for text, want := range map[string]string{"a.dmg": "a.dmg", "the installer": "", dmg: "e.com/v1/a.dmg"} {
		if got := hdcFileLinkLabel(dmg, text); got != want {
			t.Errorf("%s in the words %q reads %q, want %q", dmg, text, got, want)
		}
	}
}

// A release's file linked by its name shows that name alone, with the file's
// icon, as one the agent made here does.
func TestHdcReplyNamesFilesWithTheirIcons(t *testing.T) {
	sysIconsFake(t, "")
	old := hdcIsFile
	hdcIsFile = func(p string) bool { return strings.HasSuffix(p, ".dmg") }
	hdcResetLinkedCache()
	t.Cleanup(func() { hdcIsFile = old; hdcResetLinkedCache() })
	for _, text := range []string{
		"安装包：[`IchorCast-0.42.1-arm64.dmg`](https://github.com/o/r/releases/download/v1/IchorCast-0.42.1-arm64.dmg)",
		"安装包：`/o/IchorCast-0.42.1-arm64.dmg`",
	} {
		red := 0
		tt := fileIconFrames(t, 700, 80, func(a *App, c *ui.Context) {
			p := paletteSoftDark
			ui.Column(c).Fill().Padding(20).Background(p.Background).Children(func() {
				markdown.View(c, hdcReplyLinked(text, "/w", "/h"), &a.hdcMarkdown(p).reply)
			})
		}, func(tt *ui.Tester) bool {
			red, _, _ = inkOf(tt.Image())
			return red >= 100
		})
		all := strings.Join(tt.Texts(), "\n")
		if red < 100 {
			t.Errorf("%s: %d points of the file's icon", text, red)
		}
		if strings.Contains(all, "](") || strings.Contains(all, "github.com") || !strings.Contains(all, "IchorCast-0.42.1-arm64.dmg") {
			t.Errorf("%s\nreads %q", text, all)
		}
	}
}

// TestFileIconShot draws replies with this Mac's own icons, to look at:
// FILE_ICON_SHOT=dir.
func TestFileIconShot(t *testing.T) {
	out := os.Getenv("FILE_ICON_SHOT")
	if out == "" {
		t.Skip("FILE_ICON_SHOT")
	}
	dir := t.TempDir()
	var b strings.Builder
	b.WriteString("## 已发布 [`IchorCast-0.42.1-arm64.dmg`](https://github.com/o/r/releases/download/v1/IchorCast-0.42.1-arm64.dmg)\n\n" +
		"- 安装包：[`IchorCast-0.42.1-arm64.dmg`](https://github.com/o/r/releases/download/v1/IchorCast-0.42.1-arm64.dmg)，已签名并公证\n" +
		"- 说明见 [发布页](https://github.com/o/r)，代码在 `internal/app/file_icon.go`\n")
	for _, n := range []string{"IchorCast-0.42.1-arm64.dmg", "ichorcast_v0.42.1_ichor_style.mp4", "报告（定稿）.pdf", "季度数据.xlsx", "方案.pptx", "合同.docx", "源码.zip", "Setup.pkg", "app-release.apk", "封面.png", "录音.mp3", "书.epub"} {
		f := filepath.Join(dir, n)
		if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&b, "- 我把它放在了 `%s` 里，可以直接打开\n", f)
	}
	hdcResetLinkedCache()
	t.Cleanup(hdcResetLinkedCache)
	for name, p := range map[string]bool{"dark": true, "light": false} {
		pal := paletteLight
		if p {
			pal = paletteSoftDark
		}
		n := 0
		tt := fileIconFrames(t, 760, 480, func(a *App, c *ui.Context) {
			ui.Column(c).Fill().Padding(24).Background(pal.Background).Children(func() {
				markdown.View(c, hdcReplyLinked(b.String(), dir, "/h"), &a.hdcMarkdown(pal).reply)
			})
		}, func(tt *ui.Tester) bool {
			if n++; n == 1 {
				tt.SetScale(2)
			}
			return n > 300
		})
		f, err := os.Create(filepath.Join(out, "file-icons-"+name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		_ = png.Encode(f, tt.Image())
		_ = f.Close()
	}
}
