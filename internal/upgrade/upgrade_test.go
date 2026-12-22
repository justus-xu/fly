package upgrade

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// runGit runs git with the user's global configuration ignored so the test
// does not depend on this machine's init.defaultBranch or credentials.
func runGit(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", errors.New(strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

func mustGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := runGit(dir, args...)
	if err != nil {
		t.Fatalf("git %s: %v", strings.Join(args, " "), err)
	}
	return out
}

func commit(t *testing.T, dir, message string) {
	t.Helper()
	mustGit(t, dir, "add", ".")
	mustGit(t, dir, "-c", "user.name=test", "-c", "user.email=test@example.invalid", "commit", "--quiet", "-m", message)
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// newRepo makes a bare origin and a clone whose master tracks it, with one commit.
func newRepo(t *testing.T) (work, origin string) {
	t.Helper()
	base := t.TempDir()
	origin = filepath.Join(base, "origin.git")
	mustGit(t, base, "init", "--bare", "--quiet", "-b", "master", origin)
	work = filepath.Join(base, "work")
	mustGit(t, base, "clone", "--quiet", origin, work)
	write(t, filepath.Join(work, "go.mod"), "module fly\n")
	commit(t, work, "init")
	mustGit(t, work, "branch", "-M", "master")
	mustGit(t, work, "push", "--quiet", "-u", "origin", "master")
	return work, origin
}

// pushUpstream advances origin from a second clone, the way another machine would.
func pushUpstream(t *testing.T, origin, content string) {
	t.Helper()
	base := t.TempDir()
	other := filepath.Join(base, "other")
	mustGit(t, base, "clone", "--quiet", origin, other)
	write(t, filepath.Join(other, "go.mod"), content)
	commit(t, other, "upstream change")
	mustGit(t, other, "push", "--quiet", "origin", "master")
}

// fakeBuild writes a script that passes verify for whatever HEAD the checkout has.
func fakeBuild(ctx context.Context, dir, out string) error {
	head, err := runGit(dir, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	script := "#!/bin/sh\necho \"fly 0.0.0（" + head[:8] + "）\"\n"
	return os.WriteFile(out, []byte(script), 0o755)
}

// testOptions points an upgrade at the checkout and at a throwaway "installed" binary.
func testOptions(t *testing.T, work string) Options {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in binaries are shell scripts")
	}
	install := filepath.Join(t.TempDir(), "fly")
	write(t, install, "old binary")
	if err := os.Chmod(install, 0o755); err != nil {
		t.Fatal(err)
	}
	return Options{Dir: work, Install: install, Build: fakeBuild}
}

func TestCheckReportsBehindAndDirty(t *testing.T) {
	work, origin := newRepo(t)
	o := testOptions(t, work)
	ctx := context.Background()

	fresh, err := o.Check(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if fresh.Behind != 0 || fresh.Ahead != 0 || fresh.Dirty || fresh.Upstream != "origin/master" {
		t.Fatalf("unexpected fresh status: %+v", fresh)
	}

	pushUpstream(t, origin, "module fly\n// changed upstream\n")
	write(t, filepath.Join(work, "go.mod"), "module fly\n// local edit\n")
	status, err := o.Check(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if status.Behind != 1 || !status.Dirty {
		t.Fatalf("want 1 behind and dirty, got %+v", status)
	}
	if status.UpstreamRef == status.Head {
		t.Fatal("upstream should differ from HEAD")
	}
}

func TestRunRefusesDirtyCheckout(t *testing.T) {
	work, origin := newRepo(t)
	o := testOptions(t, work)
	pushUpstream(t, origin, "module fly\n// changed upstream\n")
	write(t, filepath.Join(work, "go.mod"), "module fly\n// local edit\n")
	status, err := o.Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	built := false
	o.Build = func(ctx context.Context, dir, out string) error { built = true; return nil }
	if _, err = o.Run(context.Background(), status); err == nil || !strings.Contains(err.Error(), "未提交") {
		t.Fatalf("want a dirty-checkout refusal, got %v", err)
	}
	if built {
		t.Fatal("a dirty checkout must not build")
	}
	if content, _ := os.ReadFile(o.Install); string(content) != "old binary" {
		t.Fatal("the installed binary must stay untouched")
	}
}

func TestRunRefusesDivergedHistory(t *testing.T) {
	work, origin := newRepo(t)
	o := testOptions(t, work)
	pushUpstream(t, origin, "module fly\n// changed upstream\n")
	write(t, filepath.Join(work, "go.mod"), "module fly\n// local commit\n")
	commit(t, work, "local change")
	local := mustGit(t, work, "rev-parse", "HEAD")
	status, err := o.Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if status.Ahead != 1 || status.Behind != 1 {
		t.Fatalf("want diverged history, got %+v", status)
	}
	if _, err = o.Run(context.Background(), status); err == nil || !strings.Contains(err.Error(), "分叉") {
		t.Fatalf("want a divergence refusal, got %v", err)
	}
	if head := mustGit(t, work, "rev-parse", "HEAD"); head != local {
		t.Fatalf("a refused merge must leave HEAD at %s, got %s", local, head)
	}
}

func TestRunFastForwardsBuildsAndInstalls(t *testing.T) {
	work, origin := newRepo(t)
	o := testOptions(t, work)
	pushUpstream(t, origin, "module fly\n// changed upstream\n")
	status, err := o.Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	status.Built.Revision = "0000000000000000000000000000000000000000"
	installed, err := o.Run(context.Background(), status)
	if err != nil {
		t.Fatal(err)
	}
	if installed != o.Install {
		t.Fatalf("installed %s, want %s", installed, o.Install)
	}
	if head := mustGit(t, work, "rev-parse", "HEAD"); head != status.UpstreamRef {
		t.Fatalf("HEAD %s was not fast-forwarded to %s", head, status.UpstreamRef)
	}
	if content, _ := os.ReadFile(o.Install); !strings.Contains(string(content), status.UpstreamRef[:8]) {
		t.Fatalf("installed binary is not the new build: %q", content)
	}
	if backup, _ := os.ReadFile(o.Install + ".bak"); string(backup) != "old binary" {
		t.Fatalf("the previous binary must be kept as .bak, got %q", backup)
	}
	if info, err := os.Stat(o.Install); err != nil || info.Mode().Perm() != 0o755 {
		t.Fatalf("installed binary must be executable: %v %v", info, err)
	}
	if _, err := os.Stat(filepath.Join(work, "fly.new")); !os.IsNotExist(err) {
		t.Fatal("the build artifact must not linger in the checkout")
	}
}

func TestRunRebuildsWhenOnlyTheBinaryIsStale(t *testing.T) {
	work, _ := newRepo(t)
	o := testOptions(t, work)
	status, err := o.Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	status.Built.Revision = "0000000000000000000000000000000000000000"
	if status.Current() {
		t.Fatal("a stale binary must not count as current")
	}
	if _, err = o.Run(context.Background(), status); err != nil {
		t.Fatal(err)
	}
	if content, _ := os.ReadFile(o.Install); !strings.Contains(string(content), status.Head[:8]) {
		t.Fatalf("installed binary is not the new build: %q", content)
	}
}

func TestRunLeavesABuildFailureUninstalled(t *testing.T) {
	work, _ := newRepo(t)
	o := testOptions(t, work)
	status, err := o.Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	status.Built.Revision = "0000000000000000000000000000000000000000"
	o.Build = func(ctx context.Context, dir, out string) error { return errors.New("compiler said no") }
	if _, err = o.Run(context.Background(), status); err == nil || !strings.Contains(err.Error(), "compiler said no") {
		t.Fatalf("want the build error, got %v", err)
	}
	if content, _ := os.ReadFile(o.Install); string(content) != "old binary" {
		t.Fatal("a failed build must leave the installed binary alone")
	}
}

func TestVerifyRejectsABinaryReportingAnotherCommit(t *testing.T) {
	work, _ := newRepo(t)
	o := testOptions(t, work)
	status, err := o.Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	status.Built.Revision = "0000000000000000000000000000000000000000"
	o.Build = func(ctx context.Context, dir, out string) error {
		return os.WriteFile(out, []byte("#!/bin/sh\necho \"fly 0.0.0（deadbeef）\"\n"), 0o755)
	}
	_, err = o.Run(context.Background(), status)
	if err == nil || !strings.Contains(err.Error(), "自检失败") {
		t.Fatalf("want a self-check failure, got %v", err)
	}
	if content, _ := os.ReadFile(o.Install); string(content) != "old binary" {
		t.Fatal("a failed self-check must leave the installed binary alone")
	}
}

func TestSourceDir(t *testing.T) {
	if _, err := SourceDir(t.TempDir()); err == nil || !strings.Contains(err.Error(), "module fly") {
		t.Fatalf("want a not-a-source error, got %v", err)
	}
	t.Setenv("FLY_SOURCE_DIR", t.TempDir())
	// The compiled-in path still finds the checkout this test was built from.
	if dir, err := SourceDir(""); err != nil || !isSource(dir) {
		t.Fatalf("the checkout should be detected, got %q %v", dir, err)
	}
}

func TestDefaultInstallDirIsAbsoluteOrEmpty(t *testing.T) {
	if dir := DefaultInstallDir(); dir != "" && !filepath.IsAbs(dir) {
		t.Fatalf("install directory %q must be absolute", dir)
	}
}

func TestBuiltStampIsWellFormed(t *testing.T) {
	stamp := Built()
	if stamp.Revision != "" && len(stamp.Revision) != 40 {
		t.Fatalf("revision %q is not a full hash", stamp.Revision)
	}
	if stamp.Revision == "" && stamp.String() != "无构建信息" {
		t.Fatalf("an unstamped build must say so, got %q", stamp.String())
	}
}
