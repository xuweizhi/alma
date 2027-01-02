package app

// The names in a reply of a chat on another computer. On this computer a
// name is a link only when its file is there (hdcReplyLinkedIn). One of
// another computer was a link by its looks alone, read as a file of the
// chat's folder: an agent that kept Cast.dmg in a folder of its own and wrote
// `Cast.dmg` got a link that could only say "File not found"
// (postmortem/909). Now that computer is asked, as for the Outputs panel
// (out_there.go), and a name it says it has no file for is code again. Until
// it answers, or when it can't be asked, a name stays a link: most are there,
// so the fewest change under the reader.

import "net/url"

// hdcFarText is a reply, the files it names, and its text with the names of
// those that are gone left as they were written.
type hdcFarText struct {
	names []hdcFarName
	how   uint64 // outThereSt.goneHow when it was made
	out   string
}

type hdcFarName struct {
	name, path string // as written, and on the chat's computer
	gone       bool
}

func (e *hdcFarText) has(name string) bool {
	for i := range e.names {
		if e.names[i].name == name {
			return !e.names[i].gone
		}
	}
	return true
}

// hdcFarReplyLinked is hdcRemoteReplyLinked without the names ps's computer
// has no file for. A reply still being written (live) has names cut short, so
// it is asked about once it is whole.
func (a *App) hdcFarReplyLinked(ps *hdcPaneSt, text string, live bool) string {
	linked := hdcRemoteReplyLinked(text)
	if live || len(linked) == len(text) || a.ctx == nil {
		return linked
	}
	key := hdcReplyLinkKey{dirs: a.hdcRemoteCwd(ps.sel), text: text}
	e := ps.farTexts[key]
	how := a.outThere.goneHow()
	if e != nil && e.how == how {
		return e.out
	}
	cl := a.hdcOwner(ps.sel) // hd_far.go
	if cl == nil {
		if e != nil {
			return e.out
		}
		return linked // a later frame asks
	}
	if e == nil {
		e = &hdcFarText{out: linked}
		seen := map[string]bool{}
		hdcRemoteLinkFilePathsIf(text, func(name string) bool {
			if !seen[name] {
				seen[name] = true
				if abs, _, _, _ := a.hdcRemoteFilePath(hdcFileScheme+url.PathEscape(name), ps.sel); abs != "" {
					e.names = append(e.names, hdcFarName{name: name, path: abs})
				}
			}
			return true
		})
		if ps.farTexts == nil || len(ps.farTexts) >= 256 {
			ps.farTexts = map[hdcReplyLinkKey]*hdcFarText{}
		}
		ps.farTexts[key] = e
	}
	e.how = how
	changed := false
	for i := range e.names {
		n := &e.names[i]
		if gone := a.outThere.gone(a, cl, n.path); gone != n.gone {
			n.gone, changed = gone, true
		}
	}
	if changed {
		e.out = hdcRemoteLinkFilePathsIf(text, e.has)
	}
	return e.out
}
