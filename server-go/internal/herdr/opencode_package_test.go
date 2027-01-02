package herdr

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// npmOpencode lays an npm prefix out as npm does, with the old package in
// it, and gives the folder that goes on PATH.
func npmOpencode(t *testing.T, goos string) (prefix, bin string) {
	t.Helper()
	prefix, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	write := func(p, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if goos == "windows" {
		write(filepath.Join(prefix, "node_modules", "opencode-ai", "bin", "opencode.exe"), "x")
		write(filepath.Join(prefix, "opencode.cmd"), "@ECHO off\r\n\"%dp0%\\node_modules\\opencode-ai\\bin\\opencode.exe\"   %*\r\n")
		write(filepath.Join(prefix, "npm.cmd"), "x")
		return prefix, prefix
	}
	write(filepath.Join(prefix, "lib", "node_modules", "opencode-ai", "bin", "opencode.exe"), "x")
	write(filepath.Join(prefix, "bin", "npm"), "x")
	if err := os.Symlink("../lib/node_modules/opencode-ai/bin/opencode.exe", filepath.Join(prefix, "bin", "opencode")); err != nil {
		t.Skip("no links here:", err)
	}
	return prefix, filepath.Join(prefix, "bin")
}

// Update on an OpenCode 1.x that npm installed changes the package: its own
// updater can't leave 1.x (GitHub: #1797).
func TestOpencodeChangesItsPackage(t *testing.T) {
	for _, goos := range []string{"darwin", "windows"} {
		t.Run(goos, func(t *testing.T) {
			if goos != "windows" && runtime.GOOS == "windows" {
				t.Skip("no executable bit here")
			}
			prefix, bin := npmOpencode(t, goos)
			r := newUpdatesRig(t, map[string]string{"opencode": "1.19.6"}, nil)
			r.latest["opencode"] = "2.7.0"
			r.u.o.GOOS = goos
			r.u.o.Env = func(context.Context) []string { return []string{"PATH=" + bin} }
			broken := false
			r.u.o.Run = func(_ context.Context, _ []string, file string, args []string, log func(string)) error {
				name := strings.TrimSuffix(filepath.Base(file), ".cmd")
				r.mu.Lock()
				defer r.mu.Unlock()
				if args[0] == "--version" {
					log(r.version[name] + "\n")
					return nil
				}
				r.runs = append(r.runs, name+" "+strings.Join(args, " "))
				switch {
				case broken:
					log("npm error code E404\nnpm error 404 Not Found - GET https://registry.example/@opencode%2fcli\n")
					return errors.New("exit status 1")
				case args[0] == "uninstall":
					r.version[name] = ""
				case args[0] == "install":
					r.version["opencode"] = "2.7.0"
				}
				return nil
			}
			r.line(t, "opencode")

			// A registry that doesn't have it: what worked stays, and the
			// reason is shown.
			broken = true
			r.u.Start([]string{"opencode"})
			r.wait(t, "the failure", func() bool { return r.line(t, "opencode").Phase == "failed" })
			if l := r.line(t, "opencode"); l.Version != "1.19.6" || !strings.Contains(l.Log, "$ npm install -g") || !strings.Contains(l.Error, "404") {
				t.Errorf("after a failed download: %+v", l)
			}
			r.lock(func() { broken = false; r.runs = nil })

			r.u.Start([]string{"opencode"})
			r.wait(t, "2.7.0", func() bool { l := r.line(t, "opencode"); return l.Phase == "" && l.Version == "2.7.0" })
			if l := r.line(t, "opencode"); l.Update {
				t.Errorf("still offered: %+v", l)
			}
			in := "npm install -g --force --allow-scripts=@opencode/cli --prefix " + prefix + " @opencode/cli@latest"
			if want := []string{in, "npm uninstall -g --prefix " + prefix + " opencode-ai", in}; !slices.Equal(r.runs, want) {
				t.Errorf("ran\n%s\nwant\n%s", strings.Join(r.runs, "\n"), strings.Join(want, "\n"))
			}
		})
	}
}

// An OpenCode that isn't npm's old package is updated by its own command.
func TestOpencodeOldPackage(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) string {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	for _, c := range []struct {
		what, file, goos string
		old              bool
	}{
		{"the installer's own", write("opencode", "\x7fELF"), "linux", false},
		{"npm's new package on Windows", write("new/opencode.cmd", `"%dp0%\node_modules\@opencode\cli\bin\opencode.exe" %*`), "windows", false},
		{"pnpm's on Windows", write("pnpm/opencode.CMD", `"%~dp0\global\5\node_modules\opencode-ai\bin\opencode.exe" %*`), "windows", true},
		{"pnpm's", write("pnpm/opencode", "#!/bin/sh\nexec \"$basedir/global/5/node_modules/opencode-ai/bin/opencode.exe\" \"$@\"\n"), "darwin", true},
		{"none", filepath.Join(dir, "nothing"), "linux", false},
	} {
		if old, prefix := opencodeOld(c.file, c.goos); old != c.old || prefix != "" {
			t.Errorf("%s: %v %q", c.what, old, prefix)
		}
	}
}

// The real packages from npm, in a prefix of their own:
// ALMA_REAL_NPM=1 go test -run TestRealOpencodeMove
func TestRealOpencodeMove(t *testing.T) {
	npm, err := exec.LookPath("npm")
	if os.Getenv("ALMA_REAL_NPM") == "" || err != nil {
		t.Skip("ALMA_REAL_NPM=1 and npm")
	}
	prefix, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	if out, err := exec.CommandContext(ctx, npm, "install", "-g", "--allow-scripts=opencode-ai", "--prefix", prefix, "opencode-ai@latest").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	bin := filepath.Join(prefix, "bin")
	if runtime.GOOS == "windows" {
		bin = prefix
	}
	env := envWith(os.Environ(), "PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	u := NewAgentUpdates(AgentUpdatesOptions{
		GOOS: runtime.GOOS, Arch: runtime.GOARCH,
		Installed: func() []string { return []string{"opencode"} },
		Env:       func(context.Context) []string { return env },
	})
	line := func() AgentLine { return u.Lines(ctx, false)[0] }
	if l := line(); !strings.HasPrefix(l.Version, "1.") || !l.Update {
		t.Fatalf("before: %+v", l)
	}
	u.Start([]string{"opencode"})
	for l := line(); l.Phase != "" || !strings.HasPrefix(l.Version, "2."); l = line() {
		if l.Phase == "failed" || ctx.Err() != nil {
			t.Fatalf("%+v", l)
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Logf("%+v", line())
}
