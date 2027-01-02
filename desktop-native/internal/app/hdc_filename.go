package app

import (
	"math"
	"net/url"
	pathpkg "path"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// An agent names a file it made by its whole path, because in a terminal
// that is the only way to point at one. Here the path is a link, so the text
// says what a person would: the file's name, with its icon. The path is under
// the pointer, in the menu, and in what a copy of the reply gives. Code keeps
// its path: where it is is what is being said.

// hdcFileNamed is whether a link to dest is written as the file's name.
func hdcFileNamed(dest string) bool { return hdcNamedFile(dest) != "" }

// hdcNamedFile is the path of the file dest links to when it is one to call
// by its name, or "".
func hdcNamedFile(dest string) string {
	if !strings.HasPrefix(dest, hdcFileScheme) && !strings.HasPrefix(dest, "file://") {
		return ""
	}
	p, line, _, ok := hdcLinkLoc(dest)
	if !ok || p == "" || line > 0 {
		return ""
	}
	switch kind := msgFileKind(p); kind {
	case "image", "document", "html", "json", "yaml", "toml":
		if !rcIsAbs(p) && !fileLinkHomeRel(p) {
			return "" // docs/plan.md is a place in the project
		}
		if kind != "image" && !hdcDeliverable(p, "") {
			return ""
		}
	default:
		if !hdcDeliverable(p, "") {
			return ""
		}
	}
	return p
}

// hdcFileLinkLabel is Options.LinkLabel in an agent's reply.
func hdcFileLinkLabel(dest, text string) string {
	text = strings.TrimSpace(text)
	p := hdcNamedFile(dest)
	name := rcBase(p)
	if p == "" {
		name = hdcWebFile(dest)
	}
	if name != "" && text == name {
		return name // in words, not code: the icon says it is a file
	}
	if p == "" {
		return msgLinkLabel(dest, text)
	}
	if !strings.ContainsAny(text, `/\`) || rcBase(text) != name {
		return "" // the agent's own words for it
	}
	switch strings.ToLower(strings.TrimSuffix(name, "."+msgExt(name))) {
	case "readme", "index", "skill", "changelog", "main": // says nothing by itself
		if dir := rcBase(hdcDirName(p)); dir != "" && dir != "." && dir != "/" {
			return dir + "/" + name
		}
	}
	return name
}

// hdcWebFile is the name of the file a web address gives, or "": a release's
// IchorCast-0.42.1-arm64.dmg is that file to whoever reads the reply, not a page
// of github.com. Only kinds no site or repository is named like (x.ai).
func hdcWebFile(dest string) string {
	u, err := url.Parse(dest)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" {
		return ""
	}
	name := pathpkg.Base(u.Path)
	switch msgExt(name) {
	case "dmg", "pkg", "apk", "aab", "ipa", "exe", "msi", "deb", "rpm", "appimage",
		"zip", "7z", "rar", "tar", "gz", "tgz", "xz", "zst", "bz2",
		"pdf", "docx", "xlsx", "pptx", "csv", "epub",
		"mp4", "mov", "webm", "mkv", "mp3", "m4a", "wav", "flac":
		return name
	}
	return ""
}

// hdcFileHere is where the file a link of the chat being drawn names is on
// this computer, "" when it isn't.
func (a *App) hdcFileHere(dest string) string {
	sel := a.hdcFileSelection()
	if webFileUI || sel == nil || sel.far() {
		return ""
	}
	abs, _, _, _ := hdcFileLinkPathIn(dest, a.hdcLinkDirs(sel), hdcHome())
	return abs
}

// hdcFileLinkIcon is Options.LinkIcon there: the file's icon (file_icon.go),
// or what next has for the link.
func (a *App) hdcFileLinkIcon(ink ui.Color, next func(dest string, size float32) (markdown.InlineObject, bool)) func(dest string, size float32) (markdown.InlineObject, bool) {
	type key struct {
		name, abs string
		size      float32
	}
	objs := map[key]markdown.InlineObject{}
	return func(dest string, size float32) (markdown.InlineObject, bool) {
		k := key{size: size}
		if p := hdcNamedFile(dest); p != "" {
			k.name, k.abs = rcBase(p), a.hdcFileHere(dest)
		} else if k.name = hdcWebFile(dest); k.name == "" {
			if next == nil {
				return markdown.InlineObject{}, false
			}
			return next(dest, size)
		}
		if o, ok := objs[k]; ok {
			return o, true
		}
		if len(objs) >= 512 {
			clear(objs)
		}
		// 16 points beside a reply's 14, as in Finder's lists, its middle on
		// that of the capitals: no line grows for it. Whole points, and so
		// whole pixels: between them the marks on a page blur away.
		g := max(16, float32(math.Round(float64(size)*16/14)))
		under := (g - .72*size) / 2
		o := markdown.InlineObject{Width: g + .16*size, Height: g - under, Depth: under, Draw: func(p *ui.Painter, r ui.Rect) {
			a.drawFileIcon(p, ui.Rect{X: r.X, Y: r.Y + r.H - g, W: g, H: g}, k.name, k.abs, false, ink)
		}}
		objs[k] = o
		return o, true
	}
}
