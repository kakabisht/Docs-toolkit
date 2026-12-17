// Package gitref checks git revisions that come from people or agents before
// they reach a git command line.
package gitref

import (
	"bytes"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
)

var commitID = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// Resolve returns the commit id that ref names in the repository at root.
// Callers pass the id to git, never ref itself, so nothing an MCP client or
// a flag sends can be read as a git option: a ref such as --output=FILE
// would make git diff write FILE. Refs that start with "-" are refused, so
// rev-parse never sees one either.
func Resolve(root, ref string) (string, error) {
	if ref == "" {
		return "", fmt.Errorf("empty git ref")
	}
	if strings.HasPrefix(ref, "-") {
		return "", fmt.Errorf("git ref %q starts with \"-\": refs can't, and git would read it as an option", ref)
	}
	var stderr bytes.Buffer
	cmd := exec.Command("git", "-C", root, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return "", fmt.Errorf("git ref %q: %s", ref, msg)
		}
		return "", fmt.Errorf("git ref %q: no such commit in %s", ref, root)
	}
	id := strings.TrimSpace(string(out))
	if !commitID.MatchString(id) {
		return "", fmt.Errorf("git ref %q: rev-parse gave %q, not a commit id", ref, id)
	}
	return id, nil
}

// Dirty reports whether the working tree at root has changes to tracked files
// that HEAD doesn't have. It is false when git can't tell.
func Dirty(root string) bool {
	out, err := exec.Command("git", "-C", root, "status", "--porcelain", "--untracked-files=no").Output()
	return err == nil && len(bytes.TrimSpace(out)) > 0
}
