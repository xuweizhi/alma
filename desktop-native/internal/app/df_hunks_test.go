package app

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/egoist/mygo/ui"
)

// dfText is rows as git prints them, a number before each line.
func dfText(rows []w6DiffLine) string {
	var b strings.Builder
	for _, l := range rows {
		switch {
		case l.op == '@':
			b.WriteString("@@\n")
		case l.num == 0:
			fmt.Fprintf(&b, "%c %s\n", l.op, l.text)
		default:
			fmt.Fprintf(&b, "%d%c %s\n", l.num, l.op, l.text)
		}
	}
	return b.String()
}

// dfPreview is what an Edit answered with before its diff: 400 UTF-16
// units of the file around the new text, and the line it starts in.
func dfPreview(file, old, nw string) (after string, at diffAt) {
	i := strings.Index(file, old)
	after = file[:i] + nw + file[i+len(old):]
	if nw != "" {
		i = strings.Index(after, nw)
	}
	u := utf16.Encode([]rune(after))
	n := len(utf16.Encode([]rune(after[:i])))
	from := max(0, n-200)
	return after, diffAt{line: strings.Count(after[:i], "\n") + 1, near: string(utf16.Decode(u[from:min(len(u), from+400)]))}
}

// dfPatch is the diff an Edit answers with now.
func dfPatch(before, after string) string {
	x, y := artDiffSplit(before), artDiffSplit(after)
	rows := w6DiffWalk(x, y, 1, 1)
	show := make([]bool, len(rows))
	for i, l := range rows {
		if l.op != ' ' {
			for j := max(0, i-3); j <= min(len(rows)-1, i+3); j++ {
				show[j] = true
			}
		}
	}
	var out []string
	for i, l := range rows {
		if !show[i] {
			if len(out) > 0 && out[len(out)-1] != "..." {
				out = append(out, "...")
			}
			continue
		}
		out = append(out, fmt.Sprintf("%c%d:%s", l.op, l.num, l.text))
	}
	if len(out) > 0 && out[len(out)-1] == "..." {
		out = out[:len(out)-1]
	}
	return strings.Join(out, "\n")
}

const dfPage = `<script>
  const sky = document.querySelector("#sky");
  const ctx = sky.getContext("2d");
  let stars = [];
  let meteor = null, nextMeteor = performance.now() + 9000;
  function resize() {
    sky.width = innerWidth;
    sky.height = innerHeight;
  }
  addEventListener("resize", resize);
  resize();
  function draw(t) {
    ctx.clearRect(0, 0, sky.width, sky.height);
    for (const s of stars) s.draw(t);
    requestAnimationFrame(draw);
  }
  requestAnimationFrame(draw);
</script>
`

// The user's screenshot: a file changed by several edits was a box for
// each, numbered from 1, with nothing around the change. It is one diff,
// by the file's numbers.
func TestDiffOfAFilesEdits(t *testing.T) {
	old1, new1 := "performance.now() + 9000;", "performance.now() + 4000;"
	old2, new2 := "    requestAnimationFrame(draw);\n  }", "    if (meteor) meteor.draw(t);\n    requestAnimationFrame(draw);\n  }"
	one, at1 := dfPreview(dfPage, old1, new1)
	two, at2 := dfPreview(one, old2, new2)
	want := `2    const sky = document.querySelector("#sky");
3    const ctx = sky.getContext("2d");
4    let stars = [];
5-   let meteor = null, nextMeteor = performance.now() + 9000;
5+   let meteor = null, nextMeteor = performance.now() + 4000;
6    function resize() {
7      sky.width = innerWidth;
8      sky.height = innerHeight;
@@
12    function draw(t) {
13      ctx.clearRect(0, 0, sky.width, sky.height);
14      for (const s of stars) s.draw(t);
15+     if (meteor) meteor.draw(t);
16      requestAnimationFrame(draw);
17    }
18    requestAnimationFrame(draw);
`
	older := []hdcChange{{old: old1, new: new1, at: at1}, {old: old2, new: new2, at: at2}}
	if got := dfText(diffRowsOf(older, true)); got != want {
		t.Errorf("by the previews:\n%s\nwant\n%s", got, want)
	}
	newer := []hdcChange{
		{old: old1, new: new1, at: diffAt{line: 5, patch: dfPatch(dfPage, one)}},
		{old: old2, new: new2, at: diffAt{line: 15, patch: dfPatch(one, two)}},
	}
	if got := dfText(diffRowsOf(newer, true)); got != want {
		t.Errorf("by the diffs:\n%s\nwant\n%s", got, want)
	}
	if n, ok := diffCounts(newer); !ok || n != (hdcCounts{add: 2, del: 1, line: 5}) {
		t.Errorf("counts %+v %v", n, ok)
	}
	// The second edit taken back: only the first is left.
	_, at3 := dfPreview(two, new2, old2)
	back := append(older[:2:2], hdcChange{old: new2, new: old2, at: at3})
	if got := dfText(diffRowsOf(back, true)); got != want[:strings.Index(want, "@@")] {
		t.Errorf("taken back:\n%s", got)
	}
}

func TestDiffPlacesNotKnown(t *testing.T) {
	// No numbers, nothing made up.
	got := dfText(diffRowsOf([]hdcChange{{old: "a\nb\nc", new: "a\nB\nc"}, {old: "q", new: "r"}}, true))
	if want := "  a\n- b\n+ B\n  c\n@@\n- q\n+ r\n"; got != want {
		t.Errorf("unplaced:\n%s", got)
	}
	// One that doesn't fit what the other left: each by itself.
	got = dfText(diffRowsOf([]hdcChange{
		{old: "a", new: "b", at: diffAt{line: 3, patch: "-3:a\n+3:b"}},
		{old: "x", new: "y", at: diffAt{line: 3, patch: "-3:x\n+3:y"}},
	}, true))
	if want := "3- a\n3+ b\n@@\n3- x\n3+ y\n"; got != want {
		t.Errorf("conflict:\n%s", got)
	}
	// A file written, then edited by an agent that tells no places.
	got = dfText(diffRowsOf([]hdcChange{
		{new: "one\ntwo\nthree\n", at: diffAt{whole: true}},
		{old: "two", new: "2"},
	}, true))
	if want := "1+ one\n2+ 2\n3+ three\n"; got != want {
		t.Errorf("written, then edited:\n%s", got)
	}
	// An agent that gives whole files: numbered, only what changed shown.
	var a, b strings.Builder
	for i := 1; i <= 30; i++ {
		fmt.Fprintf(&a, "line %d\n", i)
		if i == 20 {
			b.WriteString("line twenty\n")
		} else {
			fmt.Fprintf(&b, "line %d\n", i)
		}
	}
	got = dfText(diffRowsOf([]hdcChange{w6ACPChange(a.String(), b.String())}, true))
	if want := "17  line 17\n18  line 18\n19  line 19\n20- line 20\n20+ line twenty\n21  line 21\n22  line 22\n23  line 23\n"; got != want {
		t.Errorf("whole files:\n%s", got)
	}
	// Text taken out within a line: the preview doesn't tell where in it,
	// what another edit left there does.
	got = dfText(diffRowsOf([]hdcChange{
		{old: "x", new: "y", at: diffAt{line: 3, patch: " 2:keep one\n-3:x\n+3:y\n 4:and two\n 5:three"}},
		{old: " one\ny\nand", new: "", at: diffAt{line: 2, near: "zero\nkeep two\nthree\n"}},
	}, true))
	if want := "2- keep one\n3- x\n4- and two\n2+ keep two\n3  three\n"; got != want {
		t.Errorf("taken out within lines:\n%s", got)
	}
	// The preview has the new text twice: the line told may be the wrong
	// one's.
	got = dfText(diffRowsOf([]hdcChange{{old: "  two\n}", new: "}", at: diffAt{line: 2, near: "one\n}\nif x {\n}\n"}}}, true))
	if want := "-   two\n  }\n"; got != want {
		t.Errorf("there twice:\n%s", got)
	}
	// An Edit that found nothing changed nothing.
	if at := w6EditAt(json.RawMessage(`{"file_path":"/a","replacements":0,"changed":false,"preview":"x","start_line":1}`)); !at.missed {
		t.Errorf("no match: %+v", at)
	}
	// The hashline Edit's answer alone.
	at := w6EditAt(json.RawMessage(`{"result":"Applied 1 edit\nThe change, with the file's current LINE#ID tags:\n 2#AB:two\n-3:three\n+3#CD:3","changed":true}`))
	if got := dfText(diffRowsOf([]hdcChange{{at: at}}, true)); got != "2  two\n3- three\n3+ 3\n" {
		t.Errorf("hashline:\n%s", got)
	}
}

// A long line comes clipped: it is whole again where the edit has it.
func TestDiffClippedLine(t *testing.T) {
	long := strings.Repeat("字", 150) + strings.Repeat("x", 250)
	head := string([]rune(long)[:300])
	patch := " 1:" + head + "…[100 more characters]\n-2:" + head + "…[100 more characters]\n+2:y"
	rows := diffRowsOf([]hdcChange{{old: long, new: "y", at: diffAt{line: 2, patch: patch}}}, true)
	if len(rows) != 3 || rows[1].text != long {
		t.Fatalf("%q", dfText(rows))
	}
	if rows[0].text != head+"…" {
		t.Errorf("the line beside it: %q", rows[0].text)
	}
}

// The server's own diffs (the fixture both servers answer by) read back as
// the edits they came from.
func TestDiffReadsServersDiffs(t *testing.T) {
	raw, err := os.ReadFile("../../../server-go/internal/turns/testdata/edit_diff_fixture.json")
	if err != nil {
		t.Skip(err)
	}
	var fx map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatal(err)
	}
	var cases []struct{ Name, Before, After, Diff string }
	for _, k := range []string{"diffs", "cases"} {
		if fx[k] != nil {
			_ = json.Unmarshal(fx[k], &cases)
		}
	}
	read := 0
	for _, tc := range cases {
		blocks, near, ok := diffPatch(hdcChange{at: diffAt{patch: tc.Diff}})
		if !ok {
			if !strings.Contains(tc.Diff, "not shown") && !strings.Contains(tc.Diff, "Too many") && strings.Contains(tc.Diff, "\n+") {
				t.Errorf("%s not read:\n%s", tc.Name, tc.Diff)
			}
			continue
		}
		f := &diffFile{near: map[int]diffText{}}
		if !f.apply(blocks, near) {
			t.Errorf("%s does not fit itself:\n%s", tc.Name, tc.Diff)
			continue
		}
		read++
		x, y := artDiffSplit(strings.ReplaceAll(tc.Before, "\r\n", "\n")), artDiffSplit(strings.ReplaceAll(tc.After, "\r\n", "\n"))
		dfHolds(t, tc.Name, x, y, f.rows(true))
	}
	if read < 5 {
		t.Errorf("only %d of %d diffs read", read, len(cases))
	}
}

// dfHolds checks that rows is a diff of x and y: every line is what the
// file has at its number, and what is not shown is the same in both.
func dfHolds(t *testing.T, name string, x, y []string, rows []w6DiffLine) {
	t.Helper()
	is := func(lines []string, l w6DiffLine) bool {
		if l.num < 1 || l.num > len(lines) {
			return false
		}
		s, cut := strings.CutSuffix(l.text, "…")
		_, tail, mid := strings.Cut(s, "…")
		return l.text == lines[l.num-1] || cut && strings.HasPrefix(lines[l.num-1], s) || mid && strings.Contains(lines[l.num-1], tail)
	}
	gone, came := map[int]bool{}, map[int]bool{}
	last := 0
	for _, l := range rows {
		ok := true
		switch l.op {
		case '-':
			ok, gone[l.num] = is(x, l), true
		case '+':
			ok, came[l.num] = is(y, l), true
		case ' ':
			ok = is(y, l)
		}
		if l.op == '+' || l.op == ' ' {
			ok = ok && l.num > last
			last = l.num
		}
		if !ok {
			t.Errorf("%s: %d%c %q is not the file's:\n%s", name, l.num, l.op, l.text, dfText(rows))
			return
		}
	}
	var a, b []string
	for i, s := range x {
		if !gone[i+1] {
			a = append(a, s)
		}
	}
	for i, s := range y {
		if !came[i+1] {
			b = append(b, s)
		}
	}
	if strings.Join(a, "\n") != strings.Join(b, "\n") {
		t.Errorf("%s: changed lines are missing from\n%s", name, dfText(rows))
	}
}

// Edits one after another, over, beside and far from each other, at whole
// lines and within them, always come to the diff of the file before and
// after.
func TestDiffComposes(t *testing.T) {
	whole := 0
	for seed := range 4000 {
		r := rand.New(rand.NewSource(int64(seed)))
		line := func() string {
			s := fmt.Sprintf("v%d = %c%d 唤", r.Intn(1000), 'a'+r.Intn(26), r.Intn(100000))
			if r.Intn(12) == 0 {
				return ""
			}
			return strings.Repeat("\t", r.Intn(3)) + s
		}
		var lines []string
		for range 3 + r.Intn(40) {
			lines = append(lines, line())
		}
		start := strings.Join(lines, "\n") + "\n"
		file := start
		kind := seed % 3 // the diffs, the previews, both
		var changes []hdcChange
		if seed%10 == 0 { // the file is new
			start = ""
			changes = append(changes, hdcChange{new: file, at: diffAt{whole: true}})
		}
		for range 1 + r.Intn(5) {
			cur := strings.SplitAfter(strings.TrimSuffix(file, "\n"), "\n")
			i := r.Intn(len(cur))
			j := min(len(cur), i+1+r.Intn(3))
			old := strings.Join(cur[i:j], "")
			if r.Intn(2) == 0 { // part of the lines
				ru := []rune(old)
				a := r.Intn(len(ru) + 1)
				old = string(ru[a : a+r.Intn(len(ru)+1-a)])
			}
			if old == "" || strings.Count(file, old) != 1 {
				continue
			}
			var nw string
			switch r.Intn(4) {
			case 0: // taken out
			case 1:
				nw = line() + "\n" + old
			case 2:
				nw = strings.Replace(old, "= ", "== ", 1) + line()
			default:
				for range r.Intn(4) {
					nw += line() + "\n"
				}
			}
			if nw == old {
				continue
			}
			after, at := dfPreview(file, old, nw)
			if nw != "" && strings.Index(after, nw) != strings.Index(file, old) {
				continue // the answer named another place
			}
			if strings.TrimSpace(after) == "" {
				break
			}
			if kind == 0 || kind == 2 && r.Intn(2) == 0 {
				at = diffAt{line: at.line, patch: dfPatch(file, after)}
				if at.patch == "" {
					continue
				}
			}
			changes = append(changes, hdcChange{old: old, new: nw, at: at})
			file = after
		}
		if len(changes) == 0 {
			continue
		}
		f, ok := diffCompose(changes)
		if !ok {
			if kind == 0 {
				t.Fatalf("seed %d: diffs with every number given don't fit together: %+v", seed, changes)
			}
			continue // a preview doesn't always tell
		}
		exact := true // the first and last line of an edit whose ends aren't known
		for _, h := range f.hunks {
			for _, l := range append(h.old[:len(h.old):len(h.old)], h.new...) {
				exact = exact && !l.cut
			}
		}
		if !exact {
			continue
		}
		whole++
		dfHolds(t, fmt.Sprintf("seed %d", seed), artDiffSplit(start), artDiffSplit(file), f.rows(seed%2 == 0))
		if t.Failed() {
			for _, ch := range changes {
				t.Logf("%q → %q at %+v", ch.old, ch.new, ch.at)
			}
			t.Fatalf("from\n%s\nto\n%s", start, file)
		}
	}
	if whole < 2500 {
		t.Errorf("only %d of 4000 files were put together", whole)
	}
}

func TestDiffMarkWords(t *testing.T) {
	marks := func(old, nw string) string {
		rows := w6DiffWalk(artDiffSplit(old), artDiffSplit(nw), 1, 1)
		diffMarkWords(rows)
		var b strings.Builder
		for _, l := range rows {
			text, at := artExpandTabs(l.text), 0
			b.WriteByte(l.op)
			for _, m := range l.mark {
				b.WriteString(text[at:m.from] + "[" + text[m.from:m.to] + "]")
				at = m.to
			}
			b.WriteString(text[at:] + "\n")
		}
		return b.String()
	}
	for _, tc := range []struct{ name, old, nw, want string }{
		{"a number", "\tlet a = now() + 9000;", "\tlet a = now() + 4000;", "-        let a = now() + [9000];\n+        let a = now() + [4000];\n"},
		{"Chinese", "夜里写的一封信，没有寄出。", "夜里写的一封长信，没有寄出。", "-夜里写的一封信，没有寄出。\n+夜里写的一封[长]信，没有寄出。\n"},
		{"other lines", "alpha beta gamma", "one two three", "-alpha beta gamma\n+one two three\n"},
		{"the line it became", "a := foo(x)\nreturn a", "// say why\na := foo(x, y)\nreturn a", "-a := foo(x)\n+// say why\n+a := foo(x[, y])\n return a\n"},
	} {
		if got := marks(tc.old, tc.nw); got != tc.want {
			t.Errorf("%s:\n%swant\n%s", tc.name, got, tc.want)
		}
	}
	// The colours stay, cut where the marks are.
	ink, kw := ui.Hex("#111111"), ui.Hex("#c678dd")
	got := diffMarkSpans([]ui.Span{{Text: "let ", Color: kw}, {Text: "a = 9000;", Color: ink}}, []diffMark{{2, 5}, {8, 12}}, ui.Hex("#ff0000"))
	var b strings.Builder
	for _, s := range got {
		fmt.Fprintf(&b, "%q:%v:%v ", s.Text, s.Color == kw, s.Background.A > 0)
	}
	if want := `"le":true:false "t ":true:true "a":false:true " = ":false:false "9000":false:true ";":false:false `; b.String() != want {
		t.Errorf("spans %s", b.String())
	}
}

// The reply of the screenshot: two files, several edits in one.
func TestChangedFilesRealDiff(t *testing.T) {
	js := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	edit := func(id, path, file, old, nw string, diff bool) (string, string) {
		after, at := dfPreview(file, old, nw)
		out := fmt.Sprintf(`{"file_path":%q,"replacements":1,"changed":true,"start_line":%d,"preview":%s}`, path, at.line, js(at.near))
		if diff {
			out = fmt.Sprintf(`{"file_path":%q,"replacements":1,"changed":true,"start_line":%d,"diff":%s}`, path, at.line, js(dfPatch(file, after)))
		}
		return after, fmt.Sprintf(`{"type":"tool-Edit","toolCallId":%q,"state":"output-available","input":{"file_path":%q,"old_string":%s,"new_string":%s},"output":%s}`, id, path, js(old), js(nw), out)
	}
	readme := "# Night letter\n\nA page that writes one letter a night.\n\n## Run it\n\nOpen `index.html` in a browser. Nothing to install.\n\n## Notes\n\nThe stars are drawn on a canvas, about 200 of them on a laptop screen, and a meteor crosses the sky every nine seconds or so while the letter is being written.\n\nMade for quiet evenings.\n"
	for _, diff := range []bool{false, true} {
		const rp, ip = "/work/app/README.md", "/work/app/index.html"
		_, p1 := edit("c1", rp, readme, "about 200 of them on a laptop screen, and a meteor crosses the sky every nine seconds or so", "about 300 of them on a laptop screen, and a meteor crosses the sky every four seconds or so", diff)
		f2, p2 := edit("c2", ip, dfPage, "performance.now() + 9000;", "performance.now() + 4000;", diff)
		_, p3 := edit("c3", ip, f2, "    requestAnimationFrame(draw);\n  }", "    if (meteor) meteor.draw(t);\n    requestAnimationFrame(draw);\n  }", diff)
		for _, dark := range []bool{false, true} {
			scheme := map[bool]string{false: "light", true: "dark"}[dark]
			a, _ := w5cApp(t, rfPart(t, p1), rfPart(t, p2), rfPart(t, p3))
			a.settingsTree = map[string]any{"general": map[string]any{"theme": scheme}}
			a.themeSetting = scheme
			tt := ui.NewTester(a.View, 1100, 900)
			tt.SetScale(2)
			tt.SetDark(dark)
			rfFrames(tt, 30)
			for _, f := range []string{"README.md", "index.html"} {
				if err := tt.Click(f); err != nil {
					t.Fatal(err)
				}
				rfFrames(tt, 20)
			}
			for _, want := range []string{"+3", "−2", "11 -", "11 +", "5 -", "5 +", "15 +", "17  ", "⋯", "  function draw(t) {"} {
				if !tt.HasText(want) {
					t.Errorf("%s: no %q: %q", scheme, want, tt.Texts())
				}
			}
			if n := len(tt.FindAll("⋯")); n != 1 {
				t.Errorf("%s: %d gaps", scheme, n)
			}
			rfSave(t, tt, fmt.Sprintf("real-diff-%s-%v", scheme, diff))
		}
	}
}
