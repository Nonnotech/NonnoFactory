package factory

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Nonnotech/NonnoFactory/internal/evidence"
	"github.com/Nonnotech/NonnoFactory/internal/redact"
	"github.com/Nonnotech/NonnoFactory/internal/workspace"
)

// AttemptSuffix ends the name of the directory that keeps an agent's failed
// attempt, next to where its bundle would have been.
const AttemptSuffix = ".attempt"

// maxAttemptDiff bounds the diff kept for a failed attempt. The worker
// decides what it writes; the factory decides how much of it it keeps.
const maxAttemptDiff = 8 << 20

// keepAttempt writes what is left of an agent run that ended without a
// candidate: the reason, the worker's output and the difference between the
// base and the worker's tree. It is a diagnostic record, not evidence:
// nothing in it is signed or checked, it has no manifest, and neither
// verify nor apply accepts it. redactAll removes credentials and host paths,
// as it does for a bundle's logs.
func keepAttempt(j job, runID string, cause error, baseDir string, baseFiles map[string]string,
	workerDir string, workerLog []byte, redactAll func([]byte) []byte) (string, error) {
	workerFiles, err := workspace.Files(workerDir)
	if err != nil {
		return "", err
	}
	changes := diffTrees(baseFiles, workerFiles)
	sort.Slice(changes, func(a, b int) bool { return changes[a].Path < changes[b].Path })

	var diff, list strings.Builder
	omitted := 0
	for _, c := range changes {
		scope := "in scope"
		if err := j.policy.PathAllowed(c.Path); err != nil {
			scope = "OUTSIDE SCOPE: " + err.Error()
		}
		fmt.Fprintf(&list, "  %-8s %s (%s)\n", c.Status, c.Path, scope)
		before := readOrEmpty(filepath.Join(baseDir, filepath.FromSlash(c.Path)))
		after := ""
		if c.Status != "deleted" {
			after = readOrEmpty(filepath.Join(workerDir, filepath.FromSlash(c.Path)))
		}
		var d string
		if strings.IndexByte(before, 0) >= 0 || strings.IndexByte(after, 0) >= 0 {
			d = fmt.Sprintf("--- a/%s\n+++ b/%s\n(binary file, sha256 %s)\n", c.Path, c.Path, c.SHA256)
		} else {
			d = evidence.UnifiedDiff(c.Path, before, after)
		}
		if diff.Len()+len(d) > maxAttemptDiff {
			omitted++
			continue
		}
		diff.WriteString(d)
	}
	if omitted > 0 {
		fmt.Fprintf(&diff, "(%d more changed files omitted: the diff is limited to %d bytes)\n", omitted, maxAttemptDiff)
	}
	if len(changes) == 0 {
		list.WriteString("  (none)\n")
	}

	readme := fmt.Sprintf(`NonnoFactory run %s: failed attempt

This directory is NOT evidence. The agent ended without a candidate, so
nothing here was checked against the policy or signed. It is kept so that
the work and its cost are not lost; to use any of it, make it a commit and
judge that commit with "nonnofactory attest".

Task:    %s
Base:    %s
Reason:  %s

Files the agent changed (scope as the policy would judge it):
%s
worker.log   the agent's output, credentials and host paths removed
change.diff  the agent's tree against the base, credentials removed
`, runID, redact.Printable(j.task.Title), j.source.BaseTree, redact.Printable(cause.Error()), list.String())

	files := map[string][]byte{
		"ATTEMPT.txt": redactAll([]byte(readme)),
		"worker.log":  workerLog,
		"change.diff": redactAll([]byte(diff.String())),
	}
	// Same rule as for a bundle: the signing key never leaves in a file.
	for name, b := range files {
		for _, secret := range j.secrets() {
			if bytes.Contains(b, []byte(secret)) {
				return "", fmt.Errorf("%s would contain the signing key of this machine; nothing was kept", name)
			}
		}
	}

	dir := filepath.Join(j.OutDir, runID+AttemptSuffix)
	tmp := dir + ".partial"
	if err := os.MkdirAll(j.OutDir, 0o755); err != nil {
		return "", err
	}
	if err := os.RemoveAll(tmp); err != nil {
		return "", err
	}
	if err := os.Mkdir(tmp, 0o755); err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	for name, b := range files {
		if err := os.WriteFile(filepath.Join(tmp, name), b, 0o644); err != nil {
			return "", err
		}
	}
	if err := os.Rename(tmp, dir); err != nil {
		return "", err
	}
	return dir, nil
}
