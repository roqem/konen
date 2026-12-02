package app

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/roqem/konen/internal/config"
	"github.com/roqem/konen/internal/execx"
)

type repositoryTestRunner struct {
	execx.OSRunner
	miseCalls []string
}

func (r *repositoryTestRunner) LookPath(name string) (string, error) {
	if name == "mise" {
		return "/test/mise", nil
	}
	return r.OSRunner.LookPath(name)
}

func (r *repositoryTestRunner) Run(ctx context.Context, dir, name string, args ...string) error {
	if name == "/test/mise" {
		r.miseCalls = append(r.miseCalls, strings.Join(args, " "))
		return nil
	}
	return r.OSRunner.Run(ctx, dir, name, args...)
}

func (r *repositoryTestRunner) RunEnv(ctx context.Context, dir string, env []string, name string, args ...string) error {
	if name == "/test/mise" {
		r.miseCalls = append(r.miseCalls, strings.Join(args, " "))
		return nil
	}
	return r.OSRunner.RunEnv(ctx, dir, env, name, args...)
}

func (r *repositoryTestRunner) OutputEnv(ctx context.Context, dir string, env []string, name string, args ...string) (string, error) {
	if name == "/test/mise" {
		return `{}`, nil
	}
	return r.OSRunner.OutputEnv(ctx, dir, env, name, args...)
}

type repositoryFixture struct {
	app    *App
	runner *repositoryTestRunner
	root   string
	state  string
	remote string
	out    *bytes.Buffer
}

func repositoryGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	command := exec.Command("git", args...)
	command.Dir = dir
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, output)
	}
	return strings.TrimSpace(string(output))
}

func repositoryWrite(t *testing.T, path, value string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(value), 0o644); err != nil {
		t.Fatal(err)
	}
}

func newRepositoryFixture(t *testing.T) repositoryFixture {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_AUTHOR_NAME", "Test")
	t.Setenv("GIT_AUTHOR_EMAIL", "test@example.invalid")
	t.Setenv("GIT_COMMITTER_NAME", "Test")
	t.Setenv("GIT_COMMITTER_EMAIL", "test@example.invalid")
	root := t.TempDir()
	stateDir := filepath.Join(root, "state")
	remote := filepath.Join(root, "remote.git")
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		t.Fatal(err)
	}
	repositoryGit(t, stateDir, "init", "--initial-branch=main")
	repositoryWrite(t, filepath.Join(stateDir, "mise.toml"), "[settings]\ndotfiles.root = 'home'\ndotfiles.default_mode = 'copy'\n[dotfiles]\n'~/.zshrc' = { mode = 'copy' }\n")
	repositoryWrite(t, filepath.Join(stateDir, "home", ".zshrc"), "export EDITOR=nvim\n")
	repositoryWrite(t, filepath.Join(root, ".zshrc"), "export EDITOR=nvim\n")
	repositoryGit(t, stateDir, "add", ".")
	repositoryGit(t, stateDir, "commit", "-m", "initial")
	repositoryGit(t, root, "init", "--bare", "--initial-branch=main", remote)
	repositoryGit(t, stateDir, "remote", "add", "origin", remote)
	repositoryGit(t, stateDir, "push", "-u", "origin", "main")
	var out bytes.Buffer
	runner := &repositoryTestRunner{OSRunner: execx.OSRunner{Out: &out, Err: &out}}
	configPath := filepath.Join(root, "config", "config.toml")
	if err := config.Save(configPath, config.Config{StateDir: stateDir}); err != nil {
		t.Fatal(err)
	}
	application := New(Options{
		ConfigPath: configPath, HomeDir: root, WorkDir: root,
		Out: &out, Err: &out, Runner: runner, Prompter: unusedPrompter{},
	})
	return repositoryFixture{app: application, runner: runner, root: root, state: stateDir, remote: remote, out: &out}
}

func (f repositoryFixture) remoteChange(t *testing.T, value string) string {
	t.Helper()
	other := filepath.Join(f.root, "other")
	repositoryGit(t, f.root, "clone", f.remote, other)
	repositoryWrite(t, filepath.Join(other, "remote-note"), value)
	repositoryGit(t, other, "add", ".")
	repositoryGit(t, other, "commit", "-m", "remote change")
	repositoryGit(t, other, "push", "origin", "main")
	return repositoryGit(t, other, "rev-parse", "HEAD")
}

func TestBackupCapturesAndPushesCopyDotfiles(t *testing.T) {
	f := newRepositoryFixture(t)
	repositoryWrite(t, filepath.Join(f.root, ".zshrc"), "export EDITOR=vim\n")
	if err := f.app.Run(context.Background(), []string{"backup", "--yes"}); err != nil {
		t.Fatalf("backup: %v\n%s", err, f.out)
	}
	if got := repositoryGit(t, f.remote, "show", "main:home/.zshrc"); got != "export EDITOR=vim" {
		t.Fatalf("remote dotfile = %q", got)
	}
	if got := repositoryGit(t, f.state, "status", "--porcelain"); got != "" {
		t.Fatalf("backup left changes: %s", got)
	}
	if strings.Contains(strings.Join(f.runner.miseCalls, " "), "bootstrap") {
		t.Fatal("backup applied machine state")
	}
}

func TestBackupCreatesFirstCommitWithoutRemoteWhenLocal(t *testing.T) {
	f := newRepositoryFixture(t)
	if err := os.RemoveAll(filepath.Join(f.state, ".git")); err != nil {
		t.Fatal(err)
	}
	repositoryGit(t, f.state, "init", "--initial-branch=main")
	if err := f.app.Run(context.Background(), []string{"backup", "--yes", "--local"}); err != nil {
		t.Fatalf("first backup: %v\n%s", err, f.out)
	}
	if got := repositoryGit(t, f.state, "rev-list", "--count", "HEAD"); got != "1" {
		t.Fatalf("first backup commit count = %q", got)
	}
}

type backupReviewPrompter struct {
	unusedPrompter
	confirm func() bool
}

func (p backupReviewPrompter) Confirm(string) (bool, error) {
	return p.confirm(), nil
}

func TestBackupDeclinedCommitKeepsApprovedCaptureWithoutStaging(t *testing.T) {
	f := newRepositoryFixture(t)
	head := repositoryGit(t, f.state, "rev-parse", "HEAD")
	repositoryWrite(t, filepath.Join(f.root, ".zshrc"), "captured config\n")
	confirmations := 0
	f.app.options.Interactive = true
	f.app.options.Prompter = backupReviewPrompter{confirm: func() bool {
		confirmations++
		return confirmations == 1
	}}
	if err := f.app.Run(context.Background(), []string{"backup"}); err != nil {
		t.Fatal(err)
	}
	contents, _ := os.ReadFile(filepath.Join(f.state, "home", ".zshrc"))
	if string(contents) != "captured config\n" || head != repositoryGit(t, f.state, "rev-parse", "HEAD") {
		t.Fatal("approved capture lost or declined commit created")
	}
	if staged := repositoryGit(t, f.state, "diff", "--cached", "--name-only"); staged != "" {
		t.Fatal("declined commit changed the index")
	}
}

func TestBackupDetectsFilesChangedDuringCommitReview(t *testing.T) {
	f := newRepositoryFixture(t)
	head := repositoryGit(t, f.state, "rev-parse", "HEAD")
	repositoryWrite(t, filepath.Join(f.state, "note"), "reviewed config\n")
	f.app.options.Interactive = true
	f.app.options.Prompter = backupReviewPrompter{confirm: func() bool {
		repositoryWrite(t, filepath.Join(f.state, "note"), "changed after review\n")
		return true
	}}
	err := f.app.Run(context.Background(), []string{"backup"})
	if err == nil || !strings.Contains(err.Error(), "mudaram") {
		t.Fatalf("unreviewed change accepted: %v", err)
	}
	if head != repositoryGit(t, f.state, "rev-parse", "HEAD") {
		t.Fatal("unreviewed change committed")
	}
}

func TestBackupDryRunPreservesFilesIndexAndHistory(t *testing.T) {
	f := newRepositoryFixture(t)
	repositoryWrite(t, filepath.Join(f.root, ".zshrc"), "export EDITOR=vim\n")
	head := repositoryGit(t, f.state, "rev-parse", "HEAD")
	index, err := os.ReadFile(filepath.Join(f.state, ".git", "index"))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.app.Run(context.Background(), []string{"backup", "--dry-run"}); err != nil {
		t.Fatal(err)
	}
	currentIndex, _ := os.ReadFile(filepath.Join(f.state, ".git", "index"))
	if !bytes.Equal(index, currentIndex) || head != repositoryGit(t, f.state, "rev-parse", "HEAD") {
		t.Fatal("dry run changed index or history")
	}
	if got := repositoryGit(t, f.state, "diff"); got != "" {
		t.Fatalf("dry run captured files: %s", got)
	}
	if !strings.Contains(f.out.String(), "EDITOR=vim") {
		t.Fatal("capture preview omitted current config")
	}
}

func TestBackupCancellationDoesNotCaptureOrStage(t *testing.T) {
	f := newRepositoryFixture(t)
	f.app.options.Interactive = true
	f.app.options.Prompter = toolPrompter{confirmed: false}
	repositoryWrite(t, filepath.Join(f.root, ".zshrc"), "changed\n")
	if err := f.app.Run(context.Background(), []string{"backup"}); err != nil {
		t.Fatal(err)
	}
	if got := repositoryGit(t, f.state, "status", "--porcelain"); got != "" {
		t.Fatalf("cancellation changed state: %s", got)
	}
}

func TestBackupRefusesExistingStagingBeforeCapture(t *testing.T) {
	f := newRepositoryFixture(t)
	repositoryWrite(t, filepath.Join(f.state, "note"), "staged")
	repositoryGit(t, f.state, "add", "note")
	repositoryWrite(t, filepath.Join(f.root, ".zshrc"), "changed\n")
	if err := f.app.Run(context.Background(), []string{"backup", "--yes"}); err == nil || !strings.Contains(err.Error(), "index") {
		t.Fatalf("staged files not protected: %v", err)
	}
	if got := repositoryGit(t, f.state, "diff", "--", "home/.zshrc"); got != "" {
		t.Fatal("capture ran before checking staging")
	}
}

func TestBackupRefusesSecretBeforePrintingIt(t *testing.T) {
	f := newRepositoryFixture(t)
	secret := "-----BEGIN OPENSSH PRIVATE KEY-----"
	repositoryWrite(t, filepath.Join(f.root, ".zshrc"), secret)
	if err := f.app.Run(context.Background(), []string{"backup", "--yes"}); err == nil || !strings.Contains(err.Error(), "segredo") {
		t.Fatalf("secret accepted: %v", err)
	}
	if strings.Contains(f.out.String(), secret) {
		t.Fatal("secret printed in preview")
	}
}

func TestBackupRejectsLinkedParents(t *testing.T) {
	f := newRepositoryFixture(t)
	if err := os.Remove(filepath.Join(f.state, "home", ".zshrc")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(f.state, "home")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(f.root, filepath.Join(f.state, "home")); err != nil {
		t.Fatal(err)
	}
	if err := f.app.Run(context.Background(), []string{"backup", "--yes"}); err == nil || !strings.Contains(err.Error(), "simbólicos") {
		t.Fatalf("linked parent accepted: %v", err)
	}
}

func TestBackupPreservesLocalCommitWhenRemoteRejectsPush(t *testing.T) {
	f := newRepositoryFixture(t)
	f.remoteChange(t, "remote content")
	repositoryWrite(t, filepath.Join(f.root, ".zshrc"), "local config\n")
	err := f.app.Run(context.Background(), []string{"backup", "--yes"})
	if err == nil || !strings.Contains(err.Error(), "envio falhou") {
		t.Fatalf("push rejection not reported: %v", err)
	}
	if got := repositoryGit(t, f.state, "show", "HEAD:home/.zshrc"); got != "local config" {
		t.Fatal("local backup lost after push failure")
	}
	if got := repositoryGit(t, f.remote, "show", "main:home/.zshrc"); got != "export EDITOR=nvim" {
		t.Fatal("remote history was overwritten")
	}
}

func TestSyncFastForwardsReviewsTrustsAndApplies(t *testing.T) {
	f := newRepositoryFixture(t)
	head := f.remoteChange(t, "new state")
	if err := f.app.Run(context.Background(), []string{"sync", "--yes", "--only", "dotfiles"}); err != nil {
		t.Fatalf("sync: %v\n%s", err, f.out)
	}
	if got := repositoryGit(t, f.state, "rev-parse", "HEAD"); got != head {
		t.Fatalf("sync head = %s, want %s", got, head)
	}
	if trusted, err := f.app.stateTrust().IsTrusted(f.state); err != nil || !trusted {
		t.Fatalf("state trust = %v, %v", trusted, err)
	}
	calls := strings.Join(f.runner.miseCalls, "\n")
	if !strings.Contains(calls, "trust ") || !strings.Contains(calls, "bootstrap --only dotfiles --dry-run") || !strings.Contains(calls, "bootstrap --only dotfiles --yes") {
		t.Fatalf("sync omitted trust, plan or apply: %s", calls)
	}
}

func TestSyncDryRunAndCancellationLeaveHeadAndTrustUntouched(t *testing.T) {
	for _, dryRun := range []bool{true, false} {
		t.Run(map[bool]string{true: "preview", false: "cancel"}[dryRun], func(t *testing.T) {
			f := newRepositoryFixture(t)
			head := repositoryGit(t, f.state, "rev-parse", "HEAD")
			f.remoteChange(t, "new state")
			f.app.options.Interactive = true
			f.app.options.Prompter = toolPrompter{confirmed: false}
			args := []string{"sync"}
			if dryRun {
				args = append(args, "--dry-run")
			}
			if err := f.app.Run(context.Background(), args); err != nil {
				t.Fatal(err)
			}
			if got := repositoryGit(t, f.state, "rev-parse", "HEAD"); got != head || len(f.runner.miseCalls) != 0 {
				t.Fatal("preview/cancellation changed head or invoked mise")
			}
			if trusted, _ := f.app.stateTrust().IsTrusted(f.state); trusted {
				t.Fatal("preview/cancellation approved state")
			}
		})
	}
}

func TestSyncRefusesDirtyAndDivergentStates(t *testing.T) {
	for _, divergent := range []bool{false, true} {
		t.Run(map[bool]string{true: "divergent", false: "dirty"}[divergent], func(t *testing.T) {
			f := newRepositoryFixture(t)
			f.remoteChange(t, "remote")
			repositoryWrite(t, filepath.Join(f.state, "local"), "local")
			want := "alterações locais"
			if divergent {
				repositoryGit(t, f.state, "add", ".")
				repositoryGit(t, f.state, "commit", "-m", "local")
				want = "commits diferentes"
			}
			head := repositoryGit(t, f.state, "rev-parse", "HEAD")
			err := f.app.Run(context.Background(), []string{"sync", "--yes"})
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("unsafe sync allowed: %v", err)
			}
			if got := repositoryGit(t, f.state, "rev-parse", "HEAD"); got != head || len(f.runner.miseCalls) != 0 {
				t.Fatal("failed sync mutated history or ran mise")
			}
		})
	}
}

func TestStateFetchReportsFreshRemoteCounts(t *testing.T) {
	f := newRepositoryFixture(t)
	f.remoteChange(t, "new state")
	if err := f.app.Run(context.Background(), []string{"state", "--fetch"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.out.String(), "para receber: 1") {
		t.Fatalf("remote count missing: %s", f.out)
	}
}

func TestSyncRejectsChangesIntroducedDuringReview(t *testing.T) {
	f := newRepositoryFixture(t)
	f.remoteChange(t, "new state")
	f.app.options.Interactive = true
	f.app.options.Prompter = mutateConfirmPrompter{mutate: func() {
		repositoryWrite(t, filepath.Join(f.state, "mise.toml"), "[tasks.bootstrap]\nrun='unexpected'\n")
	}}
	err := f.app.Run(context.Background(), []string{"sync"})
	if err == nil || !strings.Contains(err.Error(), "mudaram") {
		t.Fatalf("changed state approved: %v", err)
	}
	if len(f.runner.miseCalls) != 0 {
		t.Fatal("unreviewed state executed")
	}
}

func TestGitHubStateTransferFallsBackToScopedHTTPS(t *testing.T) {
	var out bytes.Buffer
	runner := &fakeRunner{
		paths: map[string]string{"gh": "/bin/gh"},
		outputHook: func(call runCall) (string, error) {
			if strings.Contains(strings.Join(call.args, " "), "remote get-url origin") {
				return "git@github.com:owner/home.git", nil
			}
			if call.name == "/bin/gh" {
				return "{}", nil
			}
			return "", errors.New("unexpected output")
		},
		runHook: func(call runCall) error {
			if len(call.args) > 0 && call.args[0] == "fetch" {
				return errors.New("SSH denied")
			}
			return nil
		},
	}
	a := New(Options{Runner: runner, Out: &out, Err: &out, Interactive: true})
	r := stateRepository{app: a, git: "/bin/git", dir: "/state", remote: "origin", branch: "main", remoteBranch: "main"}
	if err := r.network(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	last := runner.runs[len(runner.runs)-1]
	args := strings.Join(last.args, " ")
	if !strings.Contains(args, "credential.helper= -c credential.https://github.com.helper=") || !strings.Contains(args, "fetch --no-tags https://github.com/owner/home.git refs/heads/main:refs/remotes/origin/main") {
		t.Fatalf("unsafe or missing credential fallback: %#v", last)
	}
}
