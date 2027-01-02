package app

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/egoist/mygo"
)

// A file dialog of a settings page belongs to the Settings window: owned by
// the main one, Windows put that over Settings once a picture was picked
// (GitHub: alma-releases#1204).
func TestSettingsDialogsBelongToSettings(t *testing.T) {
	main, settings := new(mygo.Window), new(mygo.Window)
	a := &App{win: main}
	if a.settingsParent() != main {
		t.Fatal("no Settings window: the main one")
	}
	a.sw.win = settings
	if a.settingsParent() != settings {
		t.Fatal("Settings is open: its window")
	}

	files, err := filepath.Glob("settings*.go")
	if err != nil {
		t.Fatal(err)
	}
	mine := regexp.MustCompile(`(win|parent) :?= a\.win\b|Parent:\s*a\.win\b`)
	for _, f := range append(files, "bots_picture.go") {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(b), "\n") {
			if mine.MatchString(line) {
				t.Errorf("%s:%d: a settings page's dialog on the main window; use settingsParent: %s", f, i+1, strings.TrimSpace(line))
			}
		}
	}
}
