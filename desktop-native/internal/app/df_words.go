package app

// What changed within a line. A line taken out and the one put in for it
// are mostly the same; the words that differ are marked in both, as a diff
// on GitHub marks them, so a changed number in a long line is seen at once.

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

// diffMark is bytes from..to of a line's text as drawn (tabs expanded).
type diffMark struct{ from, to int }

const (
	diffPairMost = 2500 // pairs of lines compared in one change
	diffLineMost = 4000 // bytes of a line compared
	diffTokMost  = 250_000
	diffAlike    = .5 // how much of two lines is the same when one became the other
)

// diffMarkWords sets the marks of the lines of every change in rows.
func diffMarkWords(rows []w6DiffLine) {
	for i := 0; i < len(rows); {
		if rows[i].op != '-' {
			i++
			continue
		}
		j := i
		for j < len(rows) && rows[j].op == '-' {
			j++
		}
		k := j
		for k < len(rows) && rows[k].op == '+' {
			k++
		}
		diffMarkChange(rows[i:j], rows[j:k])
		i = k
	}
}

// diffMarkChange pairs the lines gone with those that came, in order, by
// how alike they are, and marks what differs in each pair.
func diffMarkChange(del, add []w6DiffLine) {
	n, m := len(del), len(add)
	if n == 0 || m == 0 {
		return
	}
	if n*m > diffPairMost {
		if n == m { // the same lines, each changed a little
			for i := range del {
				diffMarkPair(&del[i], &add[i])
			}
		}
		return
	}
	a, b := make([]map[string]int, n), make([]map[string]int, m)
	la, lb := make([]int, n), make([]int, m)
	for i, l := range del {
		a[i], la[i] = diffBag(l.text)
	}
	for j, l := range add {
		b[j], lb[j] = diffBag(l.text)
	}
	like := make([]float32, n*m)
	best := make([]float32, (n+1)*(m+1))
	at := func(i, j int) int { return i*(m+1) + j }
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			s := float32(0)
			if la[i]+lb[j] > 0 {
				same := 0
				for t, x := range a[i] {
					if y := b[j][t]; y > 0 {
						same += min(x, y) * len(t)
					}
				}
				s = float32(2*same) / float32(la[i]+lb[j])
			}
			if s < diffAlike {
				s = 0
			}
			like[i*m+j] = s
			v := max(best[at(i+1, j)], best[at(i, j+1)])
			if s > 0 {
				v = max(v, best[at(i+1, j+1)]+s)
			}
			best[at(i, j)] = v
		}
	}
	for i, j := 0, 0; i < n && j < m; {
		v := best[at(i, j)]
		switch s := like[i*m+j]; {
		case s > 0 && v == best[at(i+1, j+1)]+s:
			diffMarkPair(&del[i], &add[j])
			i, j = i+1, j+1
		case v == best[at(i+1, j)]:
			i++
		default:
			j++
		}
	}
}

// diffBag is the words of a line with how often each is there, and their
// length together, spaces aside.
func diffBag(s string) (map[string]int, int) {
	bag, n := map[string]int{}, 0
	if len(s) > diffLineMost {
		return bag, 0
	}
	for _, t := range diffWords(s) {
		if strings.TrimSpace(t) != "" {
			bag[t]++
			n += len(t)
		}
	}
	return bag, n
}

// diffWords cuts a line into words, runs of spaces, and single characters
// of everything else, Chinese and Japanese included.
func diffWords(s string) []string {
	var out []string
	kind := func(r rune) int {
		switch {
		case r == ' ' || r == '\t':
			return 1
		case r == '_' || unicode.IsDigit(r):
			return 2
		case r >= 0x2E80 && (r < 0xAC00 || r > 0xD7AF):
			return 0 // no spaces between words
		case unicode.IsLetter(r) || unicode.IsMark(r):
			return 2
		}
		return 0
	}
	from, was := 0, 0
	for i, r := range s {
		k := kind(r)
		if i > 0 && (k == 0 || k != was) {
			out = append(out, s[from:i])
			from = i
		}
		was = k
	}
	if from < len(s) {
		out = append(out, s[from:])
	}
	return out
}

// diffMarkPair marks what differs between a line and the one it became.
func diffMarkPair(del, add *w6DiffLine) {
	if len(del.text) > diffLineMost || len(add.text) > diffLineMost {
		return
	}
	x, y := diffWords(del.text), diffWords(add.text)
	pre := 0
	for pre < len(x) && pre < len(y) && x[pre] == y[pre] {
		pre++
	}
	suf := 0
	for suf < len(x)-pre && suf < len(y)-pre && x[len(x)-1-suf] == y[len(y)-1-suf] {
		suf++
	}
	keepX, keepY := make([]bool, len(x)), make([]bool, len(y))
	for i := range pre {
		keepX[i], keepY[i] = true, true
	}
	for i := range suf {
		keepX[len(x)-1-i], keepY[len(y)-1-i] = true, true
	}
	mx, my := x[pre:len(x)-suf], y[pre:len(y)-suf]
	if n, m := len(mx), len(my); n > 0 && m > 0 && n*m <= diffTokMost {
		t := make([]int32, (n+1)*(m+1))
		for i := n - 1; i >= 0; i-- {
			for j := m - 1; j >= 0; j-- {
				if mx[i] == my[j] {
					t[i*(m+1)+j] = t[(i+1)*(m+1)+j+1] + int32(len(mx[i]))
				} else {
					t[i*(m+1)+j] = max(t[(i+1)*(m+1)+j], t[i*(m+1)+j+1])
				}
			}
		}
		// A run of words kept: both sides' changes go on across one too
		// short to read as kept (a space, a comma, one 的).
		type run struct{ i, j, n int }
		var runs []run
		for i, j := 0, 0; i < n && j < m; {
			switch {
			case mx[i] == my[j]:
				if k := len(runs) - 1; k >= 0 && runs[k].i+runs[k].n == i && runs[k].j+runs[k].n == j {
					runs[k].n++
				} else {
					runs = append(runs, run{i, j, 1})
				}
				i, j = i+1, j+1
			case t[(i+1)*(m+1)+j] >= t[i*(m+1)+j+1]:
				i++
			default:
				j++
			}
		}
		for _, r := range runs {
			letters := 0
			for _, w := range mx[r.i : r.i+r.n] {
				if strings.TrimSpace(w) != "" {
					letters += utf8.RuneCountInString(w)
				}
			}
			if letters < 2 {
				continue
			}
			for k := range r.n {
				keepX[pre+r.i+k], keepY[pre+r.j+k] = true, true
			}
		}
	}
	dm, same, all := diffMarksOf(x, keepX)
	am, same2, all2 := diffMarksOf(y, keepY)
	if all+all2 == 0 || float32(same+same2)/float32(all+all2) < diffAlike {
		return // another line, not this one changed
	}
	del.mark, add.mark = diffMarksDrawn(del.text, dm), diffMarksDrawn(add.text, am)
}

// diffMarksOf is the bytes of the words not kept, and how much of the line,
// spaces aside, is kept.
func diffMarksOf(words []string, keep []bool) (marks []diffMark, same, all int) {
	at := 0
	for i, w := range words {
		if strings.TrimSpace(w) != "" {
			all += len(w)
			if keep[i] {
				same += len(w)
			}
		}
		if !keep[i] {
			if k := len(marks) - 1; k >= 0 && marks[k].to == at {
				marks[k].to += len(w)
			} else {
				marks = append(marks, diffMark{at, at + len(w)})
			}
		}
		at += len(w)
	}
	return marks, same, all
}

// diffMarksDrawn is marks where artExpandTabs puts their text.
func diffMarksDrawn(text string, marks []diffMark) []diffMark {
	if len(marks) == 0 || !strings.Contains(text, "\t") {
		return marks
	}
	to := func(i int) int { return len(artExpandTabs(text[:i])) }
	for i := range marks {
		marks[i] = diffMark{to(marks[i].from), to(marks[i].to)}
	}
	return marks
}

// diffMarkSpans is a line's colours with bg behind its marks.
func diffMarkSpans(spans []ui.Span, marks []diffMark, bg ui.Color) []ui.Span {
	out := make([]ui.Span, 0, len(spans)+2*len(marks))
	at, k := 0, 0
	for _, sp := range spans {
		text := sp.Text
		for text != "" {
			for k < len(marks) && marks[k].to <= at {
				k++
			}
			n, on := len(text), false
			if k < len(marks) {
				if at < marks[k].from {
					n = min(n, marks[k].from-at)
				} else {
					n, on = min(n, marks[k].to-at), true
				}
			}
			s := sp
			s.Text = text[:n]
			if on {
				s.Background, s.Radius, s.BackgroundPadding = bg, 3, .5
			}
			out = append(out, s)
			text, at = text[n:], at+n
		}
	}
	return out
}
