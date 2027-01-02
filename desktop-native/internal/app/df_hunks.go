package app

// A file's changes as one diff. A reply's list of changed files drew each
// edit as a box of its own holding old_string and new_string, numbered from
// 1: the numbers were wrong, nothing around a change was shown, and a line
// with one word changed was a red one and a green one to compare by eye.
// An Edit's answer says where it landed, so here the changes of a file are
// put together as git would show them: hunks in the file's order with its
// own line numbers, three lines around each, a gap between. Where a place
// isn't known no number is shown.

import (
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/yetone/alma/desktop-native/internal/lazyre"
)

// diffContext is how many unchanged lines are shown around a change.
const diffContext = 3

// diffListRows is how tall a file's diff in a list of changed files is at
// most: it holds all of the file's changes.
const diffListRows = 30

// diffAt is where a change stands in its file, as the tool that made it
// answered. The zero value is a change whose place is not known.
type diffAt struct {
	line   int    // the line old and new start in, 0 not known
	whole  bool   // new is the file's whole text
	missed bool   // the tool found nothing to change
	patch  string // an Edit's answer: the change with the file's line numbers
	near   string // an older Edit's: 400 UTF-16 units of the file around the change
}

// diffText is a line; cut is one of which only a part is known.
type diffText struct {
	text string
	cut  bool
}

func (t diffText) is(o diffText) bool { return t.cut || o.cut || t.text == o.text }

// diffBlock is lines that gave way to others: del were at line at of the
// file, add are there now.
type diffBlock struct {
	at       int
	del, add []diffText
}

// diffHunk is a block with its first line in the file as it was before all
// the changes (was) and as it is after them (now).
type diffHunk struct {
	was, now int
	old, new []diffText
}

// diffFile is a file's changes so far: hunks in order and apart from each
// other, and the unchanged lines known, by their number now.
type diffFile struct {
	hunks []diffHunk
	near  map[int]diffText
	whole bool // the one hunk is the whole file
}

// diffRowsOf is the diff the changes of a file, in the order they were
// made, come to. fold leaves out the unchanged lines far from a change.
func diffRowsOf(changes []hdcChange, fold bool) []w6DiffLine {
	if f, ok := diffCompose(changes); ok {
		return f.rows(fold)
	}
	// Their places are not known, or don't fit together (the file was
	// changed by something else in between): one after the other.
	var out []w6DiffLine
	for _, ch := range changes {
		f, ok := diffCompose([]hdcChange{ch})
		var rows []w6DiffLine
		if ok {
			rows = f.rows(fold)
		} else {
			rows = diffUnplaced(ch, fold)
		}
		if len(rows) == 0 {
			continue
		}
		if len(out) > 0 {
			out = append(out, w6DiffLine{op: '@'})
		}
		out = append(out, rows...)
	}
	return out
}

// diffCounts is the lines added and removed by changes together, and the
// first line changed; ok is false when their places are not known.
func diffCounts(changes []hdcChange) (n hdcCounts, ok bool) {
	f, ok := diffCompose(changes)
	if !ok {
		return n, false
	}
	for _, l := range f.rows(false) {
		switch l.op {
		case '+':
			n.add++
		case '-':
			n.del++
		default:
			continue
		}
		if n.line == 0 {
			n.line = l.num
		}
	}
	return n, true
}

// diffCompose puts changes together; false when one's place is not known or
// does not fit what the others left.
func diffCompose(changes []hdcChange) (*diffFile, bool) {
	f := &diffFile{near: map[int]diffText{}}
	for _, ch := range changes {
		if !f.change(ch) {
			return nil, false
		}
	}
	return f, true
}

func (f *diffFile) change(ch hdcChange) bool {
	if ch.at.missed {
		return false
	}
	if ch.at.whole {
		if len(f.hunks) > 0 && !f.whole {
			return false // what was there is not known
		}
		*f = diffFile{near: map[int]diffText{}, whole: true}
		if add := diffTexts(ch.new); len(add) > 0 {
			f.hunks = []diffHunk{{was: 1, now: 1, new: add}}
		}
		return true
	}
	if ch.at.patch != "" {
		if blocks, near, ok := diffPatch(ch); ok {
			return f.apply(blocks, near)
		}
	}
	old, nw := diffLF(ch.old), diffLF(ch.new)
	at := diffSpot{line: ch.at.line}
	if at.line == 0 {
		var ok bool
		if at, ok = f.find(old, nw); !ok {
			return false
		}
	} else if strings.Index(ch.at.near, nw) != strings.LastIndex(ch.at.near, nw) && nw != "" {
		return false // it was looked for from the file's start, and may be a later one
	} else if at.text, at.i, at.top = diffNear(ch.at.near, nw, at.line); at.i < 0 {
		block, ok := f.fit(old, nw, at.line)
		return ok && f.apply([]diffBlock{block}, nil)
	}
	block, near := diffPlaced(old, nw, at)
	return f.apply([]diffBlock{block}, near)
}

// diffSpot is where an edit's new text is: in line of its file, at i of
// text, a piece of the file as the edit left it, which starts the file when
// top.
type diffSpot struct {
	text    string
	i, line int
	top     bool
}

// find is where old is in a file whose whole text is known.
func (f *diffFile) find(old, nw string) (diffSpot, bool) {
	if !f.whole || old == "" || len(f.hunks) != 1 {
		return diffSpot{}, false
	}
	var b strings.Builder
	for _, l := range f.hunks[0].new {
		if l.cut {
			return diffSpot{}, false
		}
		b.WriteString(l.text)
		b.WriteByte('\n')
	}
	text := b.String()
	i := strings.Index(text, old)
	if i < 0 || strings.Contains(text[i+1:], old) {
		return diffSpot{}, false
	}
	from, to := strings.LastIndexByte(text[:i], '\n')+1, i+len(old)
	line, _, _ := strings.Cut(text[to:], "\n")
	return diffSpot{text: text[from:i] + nw + line + "\n", i: i - from, line: strings.Count(text[:i], "\n") + 1, top: true}, true
}

// line is line n of the file as it is now, when all of it is known.
func (f *diffFile) line(n int) (string, bool) {
	t, ok := f.near[n]
	if h := f.hunkAt(n); h != nil {
		t, ok = h.new[n-h.now], true
	}
	return t.text, ok && !t.cut
}

// fit is an edit of which only the line it starts in is known, out to the
// ends of its lines where the file's are known. What is not known of its
// first and last line leaves them cut. Not ok when old is not there, or is
// there twice.
func (f *diffFile) fit(old, nw string, at int) (diffBlock, bool) {
	if old == "" {
		return diffBlock{at: at, add: diffTexts(nw)}, true
	}
	del, add := strings.Split(old, "\n"), strings.Split(nw, "\n")
	first, top := f.line(at)
	last, low := f.line(at + len(del) - 1)
	var lead, tail string
	ok := true
	if len(del) == 1 {
		if top {
			i := strings.Index(first, old)
			if i < 0 || i != strings.LastIndex(first, old) {
				return diffBlock{}, false
			}
			lead, tail = first[:i], first[i+len(old):]
		}
	} else {
		if top {
			lead, ok = strings.CutSuffix(first, del[0])
		}
		if low && ok {
			tail, ok = strings.CutPrefix(last, del[len(del)-1])
		}
		if !ok {
			return diffBlock{}, false
		}
	}
	if strings.HasSuffix(old, "\n") && (strings.HasSuffix(nw, "\n") || nw == "" && lead == "") {
		// Whole lines: the next one is not the edit's.
		del, add, low = del[:len(del)-1], add[:len(add)-1], true
	}
	side := func(l []string) []diffText {
		out := make([]diffText, len(l))
		for i, s := range l {
			out[i].text = s
		}
		if n := len(out) - 1; n >= 0 {
			out[0].text, out[0].cut = lead+out[0].text, !top
			out[n].text, out[n].cut = out[n].text+tail, out[n].cut || !low
			for _, i := range []int{0, n} {
				if out[i].cut && out[i].text == "" {
					out[i].text = "…"
				}
			}
		}
		return out
	}
	return diffBlock{at: at, del: side(del), add: side(add)}, true
}

// apply makes one edit's blocks, in the file's order, each at its line as
// the file was before the edit; near is unchanged lines by their number
// after it.
func (f *diffFile) apply(blocks []diffBlock, near map[int]diffText) bool {
	shift := 0
	for _, b := range blocks {
		if !f.replace(b.at+shift, b.del, b.add) {
			return false
		}
		shift += len(b.add) - len(b.del)
	}
	for n, t := range near {
		if h := f.hunkAt(n); h != nil {
			if !h.new[n-h.now].is(t) {
				return false
			}
			continue
		}
		if was, ok := f.near[n]; ok {
			if !was.is(t) {
				return false
			}
			if t.cut {
				continue
			}
		}
		f.near[n] = t
	}
	return true
}

func (f *diffFile) hunkAt(n int) *diffHunk {
	for i := range f.hunks {
		if h := &f.hunks[i]; n >= h.now && n < h.now+len(h.new) {
			return h
		}
	}
	return nil
}

// replace puts add in place of del at line at of the file as it is now. The
// hunks it meets become one with it.
func (f *diffFile) replace(at int, del, add []diffText) bool {
	if at < 1 {
		return false
	}
	end := at + len(del)
	i := 0
	for i < len(f.hunks) && f.hunks[i].now+len(f.hunks[i].new) < at {
		i++
	}
	j := i
	for j < len(f.hunks) && f.hunks[j].now <= end {
		j++
	}
	if f.whole && (i != 0 || j != 1 || end > 1+len(f.hunks[0].new)) {
		return false // past the end of a file known whole
	}
	moved := 0 // how far the hunks before push the lines here down
	for _, h := range f.hunks[:i] {
		moved += len(h.new) - len(h.old)
	}
	met := f.hunks[i:j]
	m := diffHunk{now: at}
	if len(met) > 0 {
		m.now = min(at, met[0].now)
	}
	m.was = m.now - moved
	// What was there before all the changes, and whether del is what is
	// there now.
	pos, last := m.now, end
	for _, h := range met {
		for ; pos < h.now; pos++ {
			m.old = append(m.old, del[pos-at])
		}
		m.old = append(m.old, h.old...)
		pos = h.now + len(h.new)
		for n := max(at, h.now); n < min(end, pos); n++ {
			if !h.new[n-h.now].is(del[n-at]) {
				return false
			}
		}
		last = max(last, pos)
	}
	for ; pos < end; pos++ {
		m.old = append(m.old, del[pos-at])
	}
	for n := at; n < end; n++ {
		if t, ok := f.near[n]; ok && !t.is(del[n-at]) {
			return false
		}
	}
	// What is there now: the first hunk's lines above the edit, the edit's,
	// the last one's below it.
	if len(met) > 0 && met[0].now < at {
		m.new = append(m.new, met[0].new[:at-met[0].now]...)
	}
	m.new = append(m.new, add...)
	if len(met) > 0 && last > end {
		h := met[len(met)-1]
		m.new = append(m.new, h.new[end-h.now:]...)
	}
	by := len(add) - len(del)
	hunks := make([]diffHunk, 0, len(f.hunks)+1)
	hunks = append(append(hunks, f.hunks[:i]...), m)
	for _, h := range f.hunks[j:] {
		h.now += by
		hunks = append(hunks, h)
	}
	f.hunks = hunks
	near := make(map[int]diffText, len(f.near))
	for n, t := range f.near {
		switch {
		case n < at:
			near[n] = t
		case n >= end:
			near[n+by] = t
		}
	}
	f.near = near
	return true
}

// rows is the diff: each hunk line by line, the unchanged lines around it,
// and a gap ('@') where lines are left out between two.
func (f *diffFile) rows(fold bool) []w6DiffLine {
	var out []w6DiffLine
	told := 0 // the last line of the file shown
	around := map[int]diffText{}
	for n, t := range f.near {
		around[n] = t
	}
	hunks := make([]diffHunk, 0, len(f.hunks))
	for _, h := range f.hunks {
		// The lines an edit left as they were at its ends are around it.
		for len(h.old) > 0 && len(h.new) > 0 && h.old[0].text == h.new[0].text {
			around[h.now] = h.new[0]
			h.old, h.new, h.was, h.now = h.old[1:], h.new[1:], h.was+1, h.now+1
		}
		for len(h.old) > 0 && len(h.new) > 0 && h.old[len(h.old)-1].text == h.new[len(h.new)-1].text {
			around[h.now+len(h.new)-1] = h.new[len(h.new)-1]
			h.old, h.new = h.old[:len(h.old)-1], h.new[:len(h.new)-1]
		}
		if len(h.old) > 0 || len(h.new) > 0 {
			hunks = append(hunks, h)
		}
	}
	room := diffContext
	if !fold {
		room = 1 << 30
	}
	for i, h := range hunks {
		from := h.now
		for ; from > told+1 && h.now-from < room; from-- {
			if _, ok := around[from-1]; !ok {
				break
			}
		}
		if len(out) > 0 && from > told+1 {
			out = append(out, w6DiffLine{op: '@'})
		}
		for n := from; n < h.now; n++ {
			out = append(out, w6DiffLine{op: ' ', num: n, text: around[n].text})
		}
		out = append(out, diffFold(w6DiffWalk(diffStrings(h.old), diffStrings(h.new), h.was, h.now), fold)...)
		told = h.now + len(h.new) - 1
		next := 1 << 30
		if i+1 < len(hunks) {
			next = hunks[i+1].now
		}
		for n := told + 1; n < next && n-h.now-len(h.new) < room; n++ {
			t, ok := around[n]
			if !ok {
				break
			}
			out = append(out, w6DiffLine{op: ' ', num: n, text: t.text})
			told = n
		}
	}
	return out
}

// diffUnplaced is a change whose place is not known, without numbers.
func diffUnplaced(ch hdcChange, fold bool) []w6DiffLine {
	old, nw := diffTexts(ch.old), diffTexts(ch.new)
	rows := w6DiffWalk(diffStrings(old), diffStrings(nw), 1, 1)
	if !diffLooksWhole(ch, rows) {
		for i := range rows {
			rows[i].num = 0
		}
	}
	rows = diffFold(rows, fold)
	if fold { // what is left out at the ends needs no gap
		for len(rows) > 0 && rows[0].op == '@' {
			rows = rows[1:]
		}
		for len(rows) > 0 && rows[len(rows)-1].op == '@' {
			rows = rows[:len(rows)-1]
		}
	}
	return rows
}

// diffLooksWhole: some agents give a file's whole text before and after
// (ACP asks for it), others only the part they changed. Whole texts end in
// a newline and agree for longer than a part is given context.
func diffLooksWhole(ch hdcChange, rows []w6DiffLine) bool {
	if !strings.HasSuffix(ch.old, "\n") || !strings.HasSuffix(ch.new, "\n") {
		return false
	}
	same := 0
	for same < len(rows) && rows[same].op == ' ' {
		same++
	}
	return same > diffContext && same < len(rows)
}

// diffFold leaves out the unchanged lines more than diffContext from a
// change, a gap in their place. One line alone is shown, not a gap for it.
func diffFold(rows []w6DiffLine, fold bool) []w6DiffLine {
	if !fold {
		return rows
	}
	out := rows[:0:0]
	for i := 0; i < len(rows); {
		j := i
		for j < len(rows) && rows[j].op == ' ' {
			j++
		}
		if j == i {
			out = append(out, rows[i])
			i++
			continue
		}
		head, tail := diffContext, diffContext
		if i == 0 {
			head = 0
		}
		if j == len(rows) {
			tail = 0
		}
		if (i == 0 && j == len(rows)) || j-i <= head+tail+1 {
			out = append(out, rows[i:j]...)
		} else {
			out = append(out, rows[i:i+head]...)
			out = append(out, w6DiffLine{op: '@'})
			out = append(out, rows[j-tail:j]...)
		}
		i = j
	}
	return out
}

// diffTexts is a text's lines; the newline a text ends in starts no line.
func diffTexts(s string) []diffText {
	lines := artDiffSplit(s)
	out := make([]diffText, len(lines))
	for i, l := range lines {
		out[i].text = l
	}
	return out
}

func diffStrings(l []diffText) []string {
	out := make([]string, len(l))
	for i, t := range l {
		out[i] = t.text
	}
	return out
}

// ---- an Edit's answer ----

var (
	diffPatchRow = lazyre.New(`^([-+ ])(\d+)(?:#[^:\s]+)?:`)
	diffClipHead = lazyre.New(`^\[(\d+) characters?\]…`)
	diffClipTail = lazyre.New(`…\[(\d+) more characters?\]$`)
)

// diffPatch reads the diff an Edit answers with (electron/tools/editDiff.ts):
// "-12:" is line 12 of the file before the edit, "+12:" and " 12:" lines of
// it after, "..." lines left out. Not ok when it says it left changes out.
func diffPatch(ch hdcChange) (blocks []diffBlock, near map[int]diffText, ok bool) {
	near = map[int]diffText{}
	old, nw := artDiffSplit(ch.old), artDiffSplit(ch.new)
	shift := 0 // new line numbers less the old ones, here
	var b *diffBlock
	end := func() {
		if b != nil {
			shift += len(b.add) - len(b.del)
		}
		b = nil
	}
	for _, row := range strings.Split(ch.at.patch, "\n") {
		if row == "..." {
			end()
			continue
		}
		if strings.HasPrefix(row, "[The file ") {
			continue // about the newline it ends in
		}
		m := diffPatchRow.FindStringSubmatch(row)
		if m == nil {
			return nil, nil, false
		}
		n, err := strconv.Atoi(m[2])
		if err != nil || n < 1 {
			return nil, nil, false
		}
		text := row[len(m[0]):]
		switch m[1] {
		case " ":
			end()
			near[n] = diffUnclip(text, nil, 0)
		case "-":
			if b == nil {
				blocks = append(blocks, diffBlock{at: n})
				b = &blocks[len(blocks)-1]
			}
			if n != b.at+len(b.del) || len(b.add) > 0 {
				return nil, nil, false
			}
			b.del = append(b.del, diffUnclip(text, old, n-ch.at.line))
		case "+":
			if b == nil {
				blocks = append(blocks, diffBlock{at: n - shift})
				b = &blocks[len(blocks)-1]
			}
			if n != b.at+shift+len(b.add) {
				return nil, nil, false
			}
			b.add = append(b.add, diffUnclip(text, nw, n-ch.at.line))
		}
	}
	return blocks, near, len(blocks) > 0
}

// diffUnclip is a row's text: a long line comes clipped, and is taken whole
// from the edit's own text (its line i) when that is the same line.
func diffUnclip(text string, from []string, i int) diffText {
	head, tail := diffClipHead.FindStringSubmatch(text), diffClipTail.FindStringSubmatch(text)
	if head == nil && tail == nil {
		return diffText{text: text}
	}
	mid, before, after := text, 0, 0
	if head != nil {
		mid = mid[len(head[0]):]
		before, _ = strconv.Atoi(head[1])
	}
	if tail != nil && len(mid) >= len(tail[0]) {
		mid = mid[:len(mid)-len(tail[0])]
		after, _ = strconv.Atoi(tail[1])
	}
	if i >= 0 && i < len(from) {
		u, n := utf16.Encode([]rune(from[i])), len(utf16.Encode([]rune(mid)))
		if len(u) == before+n+after && string(utf16.Decode(u[before:before+n])) == mid {
			return diffText{text: from[i]}
		}
	}
	if head != nil {
		mid = "…" + mid
	}
	if tail != nil {
		mid += "…"
	}
	return diffText{text: mid, cut: true}
}

func diffLF(s string) string { return strings.ReplaceAll(s, "\r\n", "\n") }

// diffPlaced is an edit out to the ends of its lines, and the whole lines
// around it, as far as the file's text there tells.
func diffPlaced(old, nw string, at diffSpot) (diffBlock, map[int]diffText) {
	near := map[int]diffText{}
	before, after := at.text[:at.i], at.text[at.i+len(nw):]
	from := strings.LastIndexByte(before, '\n') + 1
	lead := before[from:]
	above := strings.Split(before[:from], "\n")
	above = above[:len(above)-1]
	for k := range above {
		if k > 0 || at.top { // the first may start within a line
			near[at.line-len(above)+k] = diffText{text: above[k]}
		}
	}
	b, rest := diffBlock{at: at.line}, after
	if strings.HasSuffix(old, "\n") && (strings.HasSuffix(nw, "\n") || nw == "" && lead == "") {
		// Whole lines: the next one is not the edit's.
		b.del, b.add = diffTexts(lead+old), diffTexts(lead+nw)
	} else {
		tail := after
		if i := strings.IndexByte(after, '\n'); i >= 0 {
			tail, rest = after[:i], after[i+1:]
		} else {
			rest = ""
		}
		for _, l := range strings.Split(lead+old+tail, "\n") {
			b.del = append(b.del, diffText{text: l})
		}
		for _, l := range strings.Split(lead+nw+tail, "\n") {
			b.add = append(b.add, diffText{text: l})
		}
	}
	below := strings.Split(rest, "\n")
	for k, l := range below[:len(below)-1] { // the last may end within a line
		near[at.line+len(b.add)+k] = diffText{text: l}
	}
	return b, near
}

// diffNear is an older Edit's preview and where the change is in it: 200
// UTF-16 units from its start, or less when the file starts there (top).
// i is -1 when that can't be told.
func diffNear(near, nw string, line int) (text string, i int, top bool) {
	if near == "" || nw == "" || strings.Contains(near, "\r") {
		return near, -1, false
	}
	n := 0
	for i, r := range near {
		if n >= 200 {
			if strings.HasPrefix(near[i:], nw) && strings.Count(near[:i], "\n") < line {
				return near, i, false
			}
			break
		}
		if strings.HasPrefix(near[i:], nw) {
			if strings.Count(near[:i], "\n") != line-1 {
				break
			}
			return near, i, true
		}
		n += utf16.RuneLen(r)
	}
	return near, -1, false
}
