package herdr

import (
	"strings"
	"testing"
	"time"
)

// agyIdle is an agy screen at rest with box in its input box.
func agyIdle(box string) string {
	rule := strings.Repeat("─", 40)
	return strings.Join([]string{"● Done.", "", rule, "> " + box, rule, "  ? for shortcuts            Gemini 3 Pro"}, "\n")
}

// A command whose Enter agy's list of commands took stayed in its box, and the
// next went in behind it: "/compact/compact" (GitHub: #1791).
func TestAgyCommandGoesAloneAndGoes(t *testing.T) {
	run := func(text string, screens ...any) (typed []string, err error) {
		hc := &ccall2HC{
			terminals: []any{obj("address", "t1", "cols", 100.0, "rows", 30.0, "foreground", obj("name", "agy", "argv", []any{"agy"}))},
			screens:   obj("t1", screens),
			gets:      map[string]int{},
			step:      obj("send", obj("started", true)),
		}
		src := NewCoreSource(hc, CoreSourceOptions{Home: t.TempDir(), Sleep: func(int) {}, Go: func(f func()) { f() }})
		_, err = src.Call("agent.prompt", obj("target", "hc:t1", "text", text), time.Second)
		for _, c := range hc.calls {
			if l := asList(c); len(l) > 2 && l[0] == "type" {
				typed = append(typed, l[2].(string))
			}
		}
		return typed, err
	}
	clears := strings.Repeat("\x15", 6) + strings.Repeat("\x0b", 6)
	if typed, err := run("/compact", agyIdle("")); err != nil || len(typed) != 2 || typed[0] != "/compact" || typed[1] != "\r" {
		t.Errorf("an empty box: %q %v", typed, err)
	}
	// Left there by an earlier try, and out at once this time.
	if typed, err := run("/compact", agyIdle("/compact"), agyIdle("")); err != nil || len(typed) != 3 || typed[0] != clears || typed[1] != "/compact" {
		t.Errorf("one left in the box: %q %v", typed, err)
	}
	// The list of commands took the first Enter: a second sends it.
	stuck := []any{agyIdle("")}
	for range enterWatchMS/enterPollMS + 2 {
		stuck = append(stuck, agyIdle("/compact"))
	}
	if typed, err := run("/compact", append(stuck, agyIdle(""))...); err != nil || len(typed) != 3 || typed[2] != "\r" {
		t.Errorf("an Enter the list took: %q %v", typed, err)
	}
	// One that never goes says so.
	if _, err := run("/compact", agyIdle(""), agyIdle("/compact")); err == nil || err.(*RPCError).Code != "not_submitted" {
		t.Errorf("never sent: %v", err)
	}
	// A message takes the box for itself too.
	if typed, err := run("fix the bug", agyIdle("/compact")); err != nil || len(typed) != 1 || typed[0] != clears {
		t.Errorf("a message behind a command: %q %v", typed, err)
	}
}
