// Package gitctl wraps the git operations curfew uses for its safety net:
// tagging a snapshot before a run and resetting back to it on halt.
package gitctl

import (
	"os/exec"
	"strings"
)

type Controller interface {
	IsRepo() bool
	HeadCommit() (sha string, ok bool)
	Snapshot(ref string) error
	Rollback(ref string) error
}

type Git struct{ Dir string }

func (g Git) run(args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	if g.Dir != "" {
		cmd.Dir = g.Dir
	}
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

func (g Git) IsRepo() bool {
	out, err := g.run("rev-parse", "--is-inside-work-tree")
	return err == nil && out == "true"
}

func (g Git) HeadCommit() (string, bool) {
	out, err := g.run("rev-parse", "HEAD")
	if err != nil {
		return "", false
	}
	return out, true
}

func (g Git) Snapshot(ref string) error {
	_, err := g.run("tag", "-f", ref)
	return err
}

// Rollback stashes any dirty changes (so nothing is silently destroyed) then
// hard-resets to the snapshot ref.
func (g Git) Rollback(ref string) error {
	if dirty, _ := g.run("status", "--porcelain"); dirty != "" {
		if _, err := g.run("stash", "push", "-u", "-m", "curfew-rollback"); err != nil {
			return err
		}
	}
	_, err := g.run("reset", "--hard", ref)
	return err
}
