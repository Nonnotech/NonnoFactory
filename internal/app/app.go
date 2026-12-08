// Package app holds the operations shared by the CLI and the MCP server, so
// that both expose exactly the same behaviour and authority.
package app

import (
	"context"
	"crypto/ed25519"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/Nonnotech/NonnoFactory/internal/evidence"
	"github.com/Nonnotech/NonnoFactory/internal/factory"
	"github.com/Nonnotech/NonnoFactory/internal/fixture"
	"github.com/Nonnotech/NonnoFactory/internal/workspace"
)

// Version is set at build time with -ldflags "-X …/internal/app.Version=…".
var Version = "0.0.1-dev"

// DemoFixture is the fixture used by the demo.
const DemoFixture = "slugify"

// StateDir returns the directory for local state such as the signing key.
// NONNOFACTORY_HOME overrides the per-user default.
func StateDir() (string, error) {
	if d := os.Getenv("NONNOFACTORY_HOME"); d != "" {
		return d, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "nonnofactory"), nil
}

func signingKey() (ed25519.PrivateKey, error) {
	dir, err := StateDir()
	if err != nil {
		return nil, err
	}
	return evidence.LoadOrCreateKey(filepath.Join(dir, "keys", "signing.key"))
}

// Doctor checks the environment and reports whether the demo can run.
func Doctor(w io.Writer) bool {
	ok := true
	line := func(good, required bool, name, detail string) {
		mark := "ok  "
		if !good {
			mark = "warn"
			if required {
				mark = "FAIL"
				ok = false
			}
		}
		fmt.Fprintf(w, "[%s] %-14s %s\n", mark, name, detail)
	}
	line(true, true, "nonnofactory", fmt.Sprintf("%s %s/%s", Version, runtime.GOOS, runtime.GOARCH))

	if path, err := exec.LookPath("go"); err != nil {
		line(false, true, "go toolchain", "not found on PATH; the demo fixture runs `go test` (https://go.dev/dl/)")
	} else if out, err := exec.Command(path, "version").Output(); err != nil {
		line(false, true, "go toolchain", "found but `go version` failed: "+err.Error())
	} else {
		line(true, true, "go toolchain", strings.TrimSpace(string(out)))
	}

	if _, err := exec.LookPath("git"); err != nil {
		line(false, false, "git", "not found; not needed for the demo")
	} else {
		line(true, false, "git", "found")
	}

	if dir, err := os.MkdirTemp("", "nonnofactory-doctor-"); err != nil {
		line(false, true, "temp dir", err.Error())
	} else {
		fx, _ := fixture.Get(DemoFixture)
		tree := ""
		if err := fx.Materialize(dir); err == nil {
			tree, _ = workspace.Digest(dir)
		}
		os.RemoveAll(dir)
		line(true, true, "temp dir", "writable")
		line(tree == fx.BaseTree, true, "fixture pin", fmt.Sprintf("%s %s", DemoFixture, tree))
	}

	if dir, err := StateDir(); err != nil {
		line(false, true, "state dir", err.Error())
	} else {
		line(true, true, "state dir", dir)
	}
	fmt.Fprintf(w, "[note] isolation      %s: checks run in a temporary copy, not in a sandbox\n", factory.Isolation)
	return ok
}

// Demo runs the fixture flow and writes a bundle under outDir.
func Demo(ctx context.Context, outDir string, w io.Writer) (*factory.Result, error) {
	fx, err := fixture.Get(DemoFixture)
	if err != nil {
		return nil, err
	}
	key, err := signingKey()
	if err != nil {
		return nil, err
	}
	if outDir == "" {
		outDir = filepath.Join(".nonnofactory", "evidence")
	}
	outDir, err = filepath.Abs(outDir)
	if err != nil {
		return nil, err
	}
	return factory.Run(ctx, factory.Options{
		Fixture: fx, OutDir: outDir, Key: key, Version: Version, Log: w,
	})
}

// Verify checks a bundle offline and optionally replays its checks.
func Verify(ctx context.Context, bundle, trustedKey string, replay bool, w io.Writer) (*evidence.Report, error) {
	rep, err := evidence.Verify(bundle, evidence.Options{TrustedKey: trustedKey})
	if err != nil {
		return nil, err
	}
	m := rep.Manifest
	fmt.Fprintf(w, "integrity  ok: %d artifacts, policy, scope and check set\n", len(m.Artifacts))
	if rep.SignerPinned {
		fmt.Fprintf(w, "signer     trusted key %s\n", rep.KeyID)
	} else {
		fmt.Fprintf(w, "signer     NOT PINNED: %s proves integrity, not origin (use --trusted-key)\n", rep.KeyID)
	}
	fmt.Fprintf(w, "class      %s evidence, adapter %s\n", m.EvidenceClass, m.Adapter.Name)
	fmt.Fprintf(w, "candidate  %s\n", m.Candidate.Tree)
	if replay {
		fmt.Fprintln(w, "replay     rebuilding the candidate and re-running checks from local policy")
		if err := factory.Replay(ctx, bundle, m, w); err != nil {
			return nil, fmt.Errorf("replay: %w", err)
		}
		fmt.Fprintln(w, "replay     ok: same candidate tree, same outcome")
	}
	fmt.Fprintf(w, "verdict    %s\n", m.Verdict)
	return rep, nil
}
