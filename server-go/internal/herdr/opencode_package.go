package herdr

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// OpenCode 2 is another npm package: opencode-ai stays at 1.x for good and
// @opencode/cli carries the new ones. The updater inside a 1.x that npm
// installed asks for opencode-ai's newest, so Update ended well and the
// version stayed (GitHub: #1797). Alma changes the package itself there.

const (
	opencodeOldPackage = "opencode-ai"
	opencodePackage    = "@opencode/cli"
)

// opencodeMoved is what a failed change of package says when npm didn't put
// the old one there, so Alma doesn't know how to take it away.
const opencodeMoved = "OpenCode 2 is a new package, " + opencodePackage + ": remove " + opencodeOldPackage + " with what installed it, then install " + opencodePackage

// opencodeOld says whether file is the opencode of the old package, and the
// npm prefix it is under, "" when something else than npm keeps it.
func opencodeOld(file, goos string) (old bool, prefix string) {
	const inside = "/node_modules/" + opencodeOldPackage + "/"
	if goos != "windows" {
		if real, err := filepath.EvalSymlinks(file); err == nil {
			if before, _, ok := strings.Cut(filepath.ToSlash(real), inside); ok {
				lib, isNpm := strings.CutSuffix(before, "/lib")
				if !isNpm {
					lib = ""
				}
				return true, lib
			}
		}
	}
	// npm's on Windows and pnpm's are small scripts that name the file they
	// run; npm's lie next to its node_modules.
	st, err := os.Stat(file)
	if err != nil || st.Size() > 16<<10 {
		return false, ""
	}
	b, err := os.ReadFile(file)
	if err != nil || !strings.Contains(strings.ReplaceAll(string(b), `\`, "/"), inside) {
		return false, ""
	}
	if dir := filepath.Dir(file); goos == "windows" && isDir(filepath.Join(dir, "node_modules", opencodeOldPackage)) {
		return true, dir
	}
	return true, ""
}

// moveOpencode puts the new package in place of the old one. The new one
// goes in first, over the old one's command: a download that fails leaves
// the 1.x that worked. Taking the old one out takes the command too, so the
// new one is put in once more, from npm's cache. (npm 12 runs no install
// script it wasn't told about, and without its own OpenCode doesn't start;
// older ones don't know the option and say so.)
func (u *AgentUpdates) moveOpencode(ctx context.Context, env []string, npm, prefix string, log *LogTail) error {
	run := func(args ...string) error {
		log.Push("$ npm " + strings.Join(args, " "))
		return u.o.Run(ctx, env, npm, args, func(s string) { log.Write("out", s) })
	}
	install := []string{"install", "-g", "--force", "--allow-scripts=" + opencodePackage, "--prefix", prefix, opencodePackage + "@latest"}
	if err := run(install...); err != nil {
		return err
	}
	// One that is running can't be taken away on Windows; the new one is
	// there all the same.
	_ = run("uninstall", "-g", "--prefix", prefix, opencodeOldPackage)
	if err := run(install...); err != nil {
		return err
	}
	if u.readVersion(ctx, env, "opencode") == "" {
		return errors.New("OpenCode doesn't start after the update")
	}
	return nil
}
