// Package upgrade rebuilds and reinstalls fly from its git checkout.
// It only runs when the user asks for it; nothing here is scheduled in the background.
package upgrade

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"fly/internal/sub"
)

// Stamp is the commit the running binary was built from, as recorded by go build.
type Stamp struct {
	Revision string
	Time     string
	Modified bool // the build used a tree with uncommitted changes
}

// Built reads the build stamp of this binary. A binary built with -buildvcs=false has none.
func Built() Stamp {
	var s Stamp
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return s
	}
	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs.revision":
			s.Revision = setting.Value
		case "vcs.time":
			s.Time = setting.Value
		case "vcs.modified":
			s.Modified = setting.Value == "true"
		}
	}
	return s
}

func (s Stamp) String() string {
	if s.Revision == "" {
		return "无构建信息"
	}
	text := Short(s.Revision)
	if t, err := time.Parse(time.RFC3339, s.Time); err == nil {
		text += "，构建于 " + t.Local().Format("2006-01-02 15:04")
	}
	if s.Modified {
		text += "，含未提交改动"
	}
	return text
}

func Short(revision string) string {
	if len(revision) > 8 {
		return revision[:8]
	}
	return revision
}

// Status is what Check learned about the checkout and the running binary.
type Status struct {
	Dir         string
	Branch      string
	Upstream    string // remote-tracking branch, e.g. origin/master
	Head        string
	UpstreamRef string
	Ahead       int
	Behind      int
	Dirty       bool // tracked files have uncommitted changes
	Built       Stamp
}

// Current reports whether the running binary already is this commit of a clean tree.
func (s *Status) Current() bool { return s.Built.Revision == s.Head && !s.Built.Modified }

// Options controls one upgrade. Build is replaceable so tests can stand in for the Go toolchain.
type Options struct {
	Dir     string // checkout to use; empty means detect
	Install string // binary to replace; empty means the running executable
	Build   func(ctx context.Context, dir, out string) error
	Log     func(format string, args ...any)
}

var ErrNoSource = errors.New("找不到 fly 源码目录：请用 --dir 指定，或手动执行 make install")

// SourceDir locates the checkout. An explicit path wins, then FLY_SOURCE_DIR,
// then the directory this file was compiled from.
func SourceDir(explicit string) (string, error) {
	if explicit != "" {
		if !isSource(explicit) {
			return "", errors.New("指定的目录不是 fly 源码目录（go.mod 里需要 module fly）")
		}
		return filepath.Clean(explicit), nil
	}
	for _, candidate := range []string{os.Getenv("FLY_SOURCE_DIR"), compiledDir()} {
		if candidate != "" && isSource(candidate) {
			return filepath.Clean(candidate), nil
		}
	}
	return "", ErrNoSource
}

// compiledDir is the checkout this file was in when the binary was built: the
// nearest directory above the source file that holds fly's go.mod. The path is
// absolute for a normal go build and useless with -trimpath, which SourceDir then reports.
func compiledDir() string {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return ""
	}
	for dir := filepath.Dir(file); dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		if isSource(dir) {
			return dir
		}
	}
	return ""
}

func isSource(dir string) bool {
	b, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "module ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "module ")) == "fly"
		}
	}
	return false
}

// Check fetches the upstream and compares it with the checkout and the running binary.
func (o Options) Check(ctx context.Context) (*Status, error) {
	dir, err := SourceDir(o.Dir)
	if err != nil {
		return nil, err
	}
	upstream, err := git(ctx, dir, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{u}")
	if err != nil {
		return nil, errors.New("当前分支没有上游分支，无法比较版本；请手动 git pull 后 make install")
	}
	remote, _, _ := strings.Cut(upstream, "/")
	if _, err = git(ctx, dir, "fetch", "--quiet", remote); err != nil {
		return nil, fmt.Errorf("获取远端提交失败：%w", err)
	}
	st := &Status{Dir: dir, Upstream: upstream, Built: Built()}
	read := func(args ...string) (string, error) { return git(ctx, dir, args...) }
	if st.Branch, err = read("rev-parse", "--abbrev-ref", "HEAD"); err != nil {
		return nil, err
	}
	if st.Head, err = read("rev-parse", "HEAD"); err != nil {
		return nil, err
	}
	if st.UpstreamRef, err = read("rev-parse", upstream); err != nil {
		return nil, err
	}
	counts, err := read("rev-list", "--left-right", "--count", "HEAD..."+upstream)
	if err != nil {
		return nil, err
	}
	fields := strings.Fields(counts)
	if len(fields) != 2 {
		return nil, fmt.Errorf("无法比较本地与上游提交")
	}
	if st.Ahead, err = strconv.Atoi(fields[0]); err != nil {
		return nil, err
	}
	if st.Behind, err = strconv.Atoi(fields[1]); err != nil {
		return nil, err
	}
	status, err := read("status", "--porcelain", "--untracked-files=no")
	if err != nil {
		return nil, err
	}
	st.Dirty = status != ""
	return st, nil
}

// Run fast-forwards the checkout to its upstream and installs a binary built from it.
// A failure after the fast-forward leaves the installed binary untouched.
func (o Options) Run(ctx context.Context, st *Status) (installed string, err error) {
	if st.Dirty {
		return "", errors.New("源码目录有未提交的改动；请先提交或暂存（git stash）。开发中的版本请用 make install")
	}
	if st.Behind > 0 {
		before := st.Head
		if _, err = git(ctx, st.Dir, "merge", "--ff-only", "--quiet", st.Upstream); err != nil {
			return "", fmt.Errorf("无法快进到上游，本地与上游可能已分叉；请手动处理后 make install：%w", err)
		}
		o.log("代码已更新：%s → %s（%d 个提交）", Short(before), Short(st.UpstreamRef), st.Behind)
		st.Head, st.Ahead, st.Behind = st.UpstreamRef, 0, 0
	}
	out := filepath.Join(st.Dir, "fly.new")
	defer os.Remove(out)
	build := o.Build
	if build == nil {
		build = goBuild
	}
	o.log("正在构建 %s，首次可能需要几分钟…", Short(st.Head))
	if err = build(ctx, st.Dir, out); err != nil {
		return "", err
	}
	if err = verify(ctx, out, st.Head); err != nil {
		return "", fmt.Errorf("新版本自检失败，未安装：%w", err)
	}
	target, err := o.target()
	if err != nil {
		return "", err
	}
	if err = replace(out, target); err != nil {
		return "", err
	}
	return target, nil
}

func (o Options) log(format string, args ...any) {
	if o.Log != nil {
		o.Log(format, args...)
	}
}

func goBuild(ctx context.Context, dir, out string) error {
	cmd := exec.CommandContext(ctx, "go", "build", "-o", out, ".")
	cmd.Dir = dir
	output, err := cmd.CombinedOutput()
	if err == nil {
		return nil
	}
	if errors.Is(err, exec.ErrNotFound) {
		return errors.New("未找到 go 命令：fly upgrade 需要 Go 工具链，或手动 make install")
	}
	return fmt.Errorf("构建失败：%v%s", sub.Redact(err.Error()), detail(output))
}

// verify runs the fresh binary and insists it reports the commit that was just built.
func verify(ctx context.Context, bin, revision string) error {
	output, err := exec.CommandContext(ctx, bin, "version").CombinedOutput()
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return errors.New("构建产物不存在")
		}
		return fmt.Errorf("%v%s", err, detail(output))
	}
	if !strings.Contains(string(output), Short(revision)) {
		return fmt.Errorf("版本输出里没有提交 %s：%s", Short(revision), firstLine(output))
	}
	return nil
}

func (o Options) target() (string, error) {
	if o.Install != "" {
		return o.Install, nil
	}
	if exe, err := os.Executable(); err == nil && regular(exe) && writable(exe) && writableDir(filepath.Dir(exe)) {
		return exe, nil
	}
	dir := DefaultInstallDir()
	if dir == "" {
		return "", errors.New("找不到可写的安装目录：请手动 make install，或用 make install DEST=... 指定")
	}
	return filepath.Join(dir, "fly"), nil
}

// DefaultInstallDir mirrors the Makefile: Homebrew's bin when writable, else GOPATH/bin.
func DefaultInstallDir() string {
	if info, err := os.Stat("/opt/homebrew/bin"); err == nil && info.IsDir() && writableDir("/opt/homebrew/bin") {
		return "/opt/homebrew/bin"
	}
	if out, err := exec.Command("go", "env", "GOPATH").Output(); err == nil {
		if path := strings.TrimSpace(string(out)); filepath.IsAbs(path) {
			return filepath.Join(path, "bin")
		}
	}
	return ""
}

// replace installs the build over target and keeps the previous binary as target.bak.
// The final step is a rename inside target's directory, so target is never half-written.
func replace(source, target string) error {
	tmp, err := os.CreateTemp(filepath.Dir(target), ".fly-install-*")
	if err != nil {
		return fmt.Errorf("无法写入安装目录：%w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	in, err := os.Open(source)
	if err != nil {
		tmp.Close()
		return err
	}
	_, err = io.Copy(tmp, in)
	in.Close()
	if err == nil {
		err = tmp.Chmod(0o755)
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("写入新版本失败：%w", err)
	}
	backup := target + ".bak"
	if regular(target) {
		_ = os.Remove(backup)
		if err = os.Rename(target, backup); err != nil {
			return fmt.Errorf("无法备份旧版本：%w", err)
		}
	}
	if err = os.Rename(tmpName, target); err != nil {
		if regular(backup) {
			_ = os.Rename(backup, target)
		}
		return fmt.Errorf("无法安装到 %s：%w", target, err)
	}
	return nil
}

func regular(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func writable(path string) bool {
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return false
	}
	return f.Close() == nil
}

func writableDir(dir string) bool {
	f, err := os.CreateTemp(dir, ".fly-probe-*")
	if err != nil {
		return false
	}
	name := f.Name()
	f.Close()
	return os.Remove(name) == nil
}

func git(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		// Remote addresses can carry credentials.
		return "", fmt.Errorf("git %s 失败：%v%s", args[0], sub.Redact(err.Error()), detail(output))
	}
	return strings.TrimSpace(string(output)), nil
}

func detail(output []byte) string {
	text := strings.TrimSpace(string(output))
	if text == "" {
		return ""
	}
	if len(text) > 2000 {
		text = "…" + text[len(text)-2000:]
	}
	return "：" + sub.Redact(text)
}

func firstLine(output []byte) string {
	line, _, _ := strings.Cut(strings.TrimSpace(string(output)), "\n")
	return line
}
