package claude

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ravistakumar/chartless/internal/agent"
	"github.com/ravistakumar/chartless/internal/results"
	"github.com/ravistakumar/chartless/internal/transcript"
)

// fakeToken is a made-up sign-in token, built from pieces so that no secret scanner takes it for a real one.
var fakeToken = "sk-" + "ant-" + "oat01-" + "chartless-test-only-0123456789abcdef"

// fakeClaude stands in for Claude Code. It answers --version with $FAKE_VERSION, records its arguments
// (one file each), its environment, its folder, the settings and MCP files and the configuration folder's
// listing in $FAKE_OUT, prints $FAKE_STREAM and $FAKE_STDERR, and exits with $FAKE_EXIT.
const fakeClaude = `#!/bin/sh
if [ "$1" = "--version" ]; then
  : > "$FAKE_OUT/version-ran"
  echo "${FAKE_VERSION:-2.1.305} (Claude Code)"
  exit 0
fi
out=$FAKE_OUT
: > "$out/ran"
i=0
for a in "$@"; do i=$((i+1)); printf '%s' "$a" > "$out/arg.$i"; done
env > "$out/env"
pwd > "$out/pwd"
prev=
for a in "$@"; do
  case $prev in
    --settings) cp "$a" "$out/settings.json" ;;
    --mcp-config) cp "$a" "$out/mcp.json" ;;
  esac
  prev=$a
done
ls -A "$CLAUDE_CONFIG_DIR" > "$out/config-ls" 2>&1
if [ -n "$FAKE_STREAM" ]; then cat "$FAKE_STREAM"; fi
if [ -n "$FAKE_STDERR" ]; then printf '%s\n' "$FAKE_STDERR" >&2; fi
exit "${FAKE_EXIT:-0}"
`

// harness is one test's folders: a fake home folder, the workspace, the fake's records and the adapter's
// temporary root, side by side and none inside another.
type harness struct {
	root, home, ws, out, tmp, bin string
}

func newHarness(t *testing.T, script string) *harness {
	t.Helper()
	root := t.TempDir()
	h := &harness{
		root: root,
		home: filepath.Join(root, "home"),
		ws:   filepath.Join(root, "ws"),
		out:  filepath.Join(root, "out"),
		tmp:  filepath.Join(root, "tmp"),
		bin:  filepath.Join(root, "bin", "claude"),
	}
	for _, d := range []string{h.home, h.ws, h.out, h.tmp, filepath.Dir(h.bin)} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(h.bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return h
}

// env is a small, known environment for the agent, with the sign-in token.
func (h *harness) env(extra ...string) []string {
	return append([]string{
		"PATH=/usr/bin:/bin",
		"HOME=" + h.home,
		"LANG=C",
		"FAKE_OUT=" + h.out,
		TokenVar + "=" + fakeToken,
	}, extra...)
}

func (h *harness) workspace(env []string) *agent.Workspace {
	return &agent.Workspace{
		Dir:       h.ws,
		TaskID:    "list-length-append",
		TaskName:  "length-append",
		Condition: "skill",
		Prompt:    "# Prove `length-append`\n\nProve `length-append` in `src/Proof.antt`.\n\n- Write only in `src/Proof.antt`.\n",
		Env:       env,
		Timeout:   30 * time.Second,
	}
}

func (h *harness) adapter(opts Options) *adapter {
	if opts.Binary == "" {
		opts.Binary = h.bin
	}
	return &adapter{opts: opts, grace: 300 * time.Millisecond, drain: 2 * time.Second, tmpRoot: h.tmp}
}

// stream writes the named fixture, or the given text under that name, next to the workspace and
// returns its path.
func (h *harness) stream(t *testing.T, name, text string) string {
	t.Helper()
	if text == "" {
		data, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		text = string(data)
	}
	p := filepath.Join(h.root, name)
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// args reads the arguments the fake recorded.
func (h *harness) args(t *testing.T) []string {
	t.Helper()
	var args []string
	for i := 1; ; i++ {
		data, err := os.ReadFile(filepath.Join(h.out, "arg."+strconv.Itoa(i)))
		if errors.Is(err, os.ErrNotExist) {
			return args
		}
		if err != nil {
			t.Fatal(err)
		}
		args = append(args, string(data))
	}
}

// recordedEnv reads the environment the fake recorded.
func (h *harness) recordedEnv(t *testing.T) map[string]string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(h.out, "env"))
	if err != nil {
		t.Fatal(err)
	}
	env := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		if k, v, ok := strings.Cut(sc.Text(), "="); ok {
			env[k] = v
		}
	}
	return env
}

func (h *harness) ran(name string) bool {
	_, err := os.Stat(filepath.Join(h.out, name))
	return err == nil
}

func (h *harness) read(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(h.out, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// tmpEmpty fails unless the adapter's temporary root is empty: its own folder was removed.
func (h *harness) tmpEmpty(t *testing.T) {
	t.Helper()
	entries, err := os.ReadDir(h.tmp)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("the adapter left %d entries in its temporary root, want none", len(entries))
	}
}

func TestNew(t *testing.T) {
	a := New(Options{})
	if a.Name() != "claude-code" || !a.Real() {
		t.Errorf("New: name %q, real %v; want claude-code, true", a.Name(), a.Real())
	}
}

func TestRunCommandLineAndEnvironment(t *testing.T) {
	h := newHarness(t, fakeClaude)
	t.Setenv("W5_SENTINEL", "from the test process") // w.Env is the whole environment: this must not reach the agent
	stream := h.stream(t, "stream-solved.jsonl", "")
	input := h.env(
		"FAKE_STREAM="+stream,
		"ANTHROPIC_API_KEY=not-a-real-key",
		"ANTHROPIC_BASE_URL=https://proxy.example.com",
		"CLAUDE_CODE_USE_BEDROCK=1",
		"CLAUDECODE=1",
		"CLAUDE_CONFIG_DIR="+filepath.Join(h.home, ".claude"),
		"GITHUB_TOKEN=not-a-real-token",
		"AWS_SECRET_ACCESS_KEY=not-a-real-secret",
		"BASH_ENV="+filepath.Join(h.home, ".bashrc"),
		"ZDOTDIR="+h.home,
		"SSH_AUTH_SOCK="+filepath.Join(h.home, "agent.sock"),
		"CHARTLESS_WORK="+filepath.Join(h.home, "repo", "work"),
		"PWD="+filepath.Join(h.home, "repo"),
		"OLDPWD="+h.home,
		"_="+filepath.Join(h.home, "repo", "bin", "chartless"),
		"GOPATH="+filepath.Join(h.home, "go"), // the user's own variable: it may stay
	)
	w := h.workspace(input)
	w.Model = "claude-sonnet-5-5"
	w.RepoDir = filepath.Join(h.home, "repo")
	out, err := h.adapter(Options{MaxTurns: 7}).Run(context.Background(), w)
	if err != nil {
		t.Fatal(err)
	}

	args := h.args(t)
	if len(args) != 21 {
		t.Fatalf("got %d arguments, want 21: %q", len(args), args)
	}
	settings, mcp := args[14], args[17]
	for _, p := range []string{settings, mcp} {
		if !within(p, h.tmp) {
			t.Errorf("%s is not in the adapter's temporary folder %s", p, h.tmp)
		}
	}
	want := []string{
		"-p", w.Prompt,
		"--output-format", "stream-json", "--verbose",
		"--max-turns", "7",
		"--model", "claude-sonnet-5-5",
		"--permission-mode", "dontAsk",
		"--setting-sources", "project",
		"--settings", settings,
		"--strict-mcp-config",
		"--mcp-config", mcp,
		"--disallowedTools", "WebFetch", "WebSearch",
	}
	if !reflect.DeepEqual(args, want) {
		t.Errorf("arguments:\n got %q\nwant %q", args, want)
	}
	if filepath.Base(settings) != "settings.json" || filepath.Base(mcp) != "mcp.json" {
		t.Errorf("settings %s, MCP config %s", settings, mcp)
	}

	env := h.recordedEnv(t)
	if env[TokenVar] != fakeToken {
		t.Errorf("%s did not reach the agent", TokenVar)
	}
	configDir := env["CLAUDE_CONFIG_DIR"]
	if !within(configDir, h.tmp) || filepath.Base(configDir) != "config" {
		t.Errorf("CLAUDE_CONFIG_DIR = %s, want a fresh folder in %s", configDir, h.tmp)
	}
	if got := h.read(t, "config-ls"); got != "" {
		t.Errorf("the configuration folder was not empty: %q", got)
	}
	for k, v := range map[string]string{
		"CLAUDE_CODE_DISABLE_CLAUDE_MDS":           "1",
		"CLAUDE_CODE_DISABLE_AUTO_MEMORY":          "1",
		"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC": "1",
		"PWD":    h.ws,
		"HOME":   h.home,
		"GOPATH": filepath.Join(h.home, "go"),
	} {
		if env[k] != v {
			t.Errorf("%s = %q, want %q", k, env[k], v)
		}
	}
	for _, k := range []string{
		"ANTHROPIC_API_KEY", "ANTHROPIC_BASE_URL", "CLAUDE_CODE_USE_BEDROCK", "CLAUDECODE",
		"GITHUB_TOKEN", "AWS_SECRET_ACCESS_KEY", "SSH_AUTH_SOCK", "BASH_ENV", "ZDOTDIR", "CHARTLESS_WORK", "OLDPWD", "W5_SENTINEL",
	} {
		if v, ok := env[k]; ok {
			t.Errorf("%s reached the agent: %q", k, v)
		}
	}
	if got := strings.TrimSpace(h.read(t, "pwd")); got != h.ws {
		t.Errorf("the agent ran in %s, want %s", got, h.ws)
	}

	// Nothing the adapter adds points inside the home folder: an entry that names it must come unchanged
	// from the environment the runner gave.
	given := map[string]bool{}
	for _, kv := range input {
		given[kv] = true
	}
	for k, v := range env {
		if strings.Contains(v, h.home) && !given[k+"="+v] {
			t.Errorf("the adapter points the agent into the home folder: %s=%s", k, v)
		}
	}
	for _, a := range args {
		if strings.Contains(a, h.home) {
			t.Errorf("an argument points into the home folder: %q", a)
		}
	}

	var s settingsFile
	if err := json.Unmarshal([]byte(h.read(t, "settings.json")), &s); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(h.read(t, "settings.json"), h.home) {
		t.Errorf("the settings name the home folder; the rules use ~ instead")
	}
	for _, rule := range []string{"WebFetch", "WebSearch", "Read(~/**)", "Edit(~/**)"} {
		if !contains(s.Permissions.Deny, rule) {
			t.Errorf("permissions.deny lacks %s: %q", rule, s.Permissions.Deny)
		}
	}
	for _, rule := range []string{"Read(./**)", "Edit(./**)", "Skill", "Bash(antt *)"} {
		if !contains(s.Permissions.Allow, rule) {
			t.Errorf("permissions.allow lacks %s: %q", rule, s.Permissions.Allow)
		}
	}
	if !s.Permissions.BlockReadsOutsideWorkingDirectories || !s.Sandbox.Enabled || !s.Sandbox.FailIfUnavailable ||
		s.Sandbox.AllowUnsandboxedCommands || !s.Sandbox.Network.StrictAllowlist || len(s.Sandbox.Network.AllowedDomains) != 0 ||
		!contains(s.Sandbox.Filesystem.DenyRead, "~/") {
		t.Errorf("settings do not confine the agent: %+v", s)
	}
	if got := strings.TrimSpace(h.read(t, "mcp.json")); got != `{"mcpServers":{}}` {
		t.Errorf("MCP config = %s", got)
	}

	if out.ExitCode != 0 || out.TimedOut {
		t.Errorf("exit %d, timed out %v", out.ExitCode, out.TimedOut)
	}
	if out.Model != "claude-sonnet-5-5" {
		t.Errorf("model = %q", out.Model)
	}
	if want := (results.Tokens{Reported: true, Input: 1234, Output: 2345, CacheRead: 98304, CacheWrite: 20480}); out.Tokens != want {
		t.Errorf("tokens = %+v, want %+v", out.Tokens, want)
	}
	fixture, _ := os.ReadFile(filepath.Join("testdata", "stream-solved.jsonl"))
	if !bytes.Equal(out.Raw, fixture) {
		t.Errorf("Raw is not the agent's whole output")
	}
	if len(out.Events) != 9 || out.Events[6].Command != "antt check src" || out.Events[8].Kind != transcript.KindResult {
		t.Errorf("events = %+v", out.Events)
	}
	last := 0.0
	for _, e := range out.Events {
		if e.T < last {
			t.Errorf("event times go back: %v after %v", e.T, last)
		}
		last = e.T
	}
	h.tmpEmpty(t)
}

func TestRunRepositoryOutsideHome(t *testing.T) {
	h := newHarness(t, fakeClaude)
	w := h.workspace(h.env("FAKE_STREAM=" + h.stream(t, "stream-api-error.jsonl", "")))
	w.RepoDir = filepath.Join(h.root, "repo")
	w.WorkDir = filepath.Join(h.root, "work")
	out, err := h.adapter(Options{}).Run(context.Background(), w)
	if err != nil {
		t.Fatal(err)
	}
	var s settingsFile
	if err := json.Unmarshal([]byte(h.read(t, "settings.json")), &s); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{w.RepoDir, w.WorkDir} {
		if !contains(s.Permissions.Deny, "Read(/"+d+"/**)") || !contains(s.Permissions.Deny, "Edit(/"+d+"/**)") || !contains(s.Sandbox.Filesystem.DenyRead, d) {
			t.Errorf("%s outside the home folder is not denied: %+v", d, s)
		}
	}
	if len(out.AllowedDirs) != 1 || !strings.HasPrefix(out.AllowedDirs[0], h.tmp+string(filepath.Separator)) || filepath.Base(out.AllowedDirs[0]) != "config" {
		t.Errorf("allowed folders %q", out.AllowedDirs)
	}
	if got := h.args(t); got[6] != strconv.Itoa(defaultMaxTurns) || contains(got, "--model") {
		t.Errorf("want the default turn limit and no --model: %q", got)
	}
}

func TestRunFindsTheExecutableOnPATH(t *testing.T) {
	h := newHarness(t, fakeClaude)
	// A decoy inside the workspace comes first on PATH: it must be skipped.
	decoyDir := filepath.Join(h.ws, ".antt", "bin")
	if err := os.MkdirAll(decoyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(decoyDir, "claude"), []byte("#!/bin/sh\n: > \"$FAKE_OUT/decoy-ran\"\nexit 9\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := h.env("FAKE_STREAM=" + h.stream(t, "stream-api-error.jsonl", ""))
	env[0] = "PATH=" + decoyDir + ":relative/bin:" + filepath.Dir(h.bin) + ":/usr/bin:/bin"
	a := &adapter{grace: 300 * time.Millisecond, tmpRoot: h.tmp}
	out, err := a.Run(context.Background(), h.workspace(env))
	if err != nil {
		t.Fatal(err)
	}
	if h.ran("decoy-ran") || !h.ran("ran") || out.ExitCode != 0 {
		t.Errorf("ran the wrong executable: decoy %v, fake %v, exit %d", h.ran("decoy-ran"), h.ran("ran"), out.ExitCode)
	}

	env[0] = "PATH=/nowhere"
	_, err = a.Run(context.Background(), h.workspace(env))
	if err == nil || !strings.HasPrefix(err.Error(), "install Claude Code first") {
		t.Errorf("err = %v, want the remedy first", err)
	}
}

func TestRunMalformedLine(t *testing.T) {
	h := newHarness(t, fakeClaude)
	out, err := h.adapter(Options{}).Run(context.Background(),
		h.workspace(h.env("FAKE_STREAM="+h.stream(t, "stream-malformed.jsonl", ""))))
	if err != nil {
		t.Fatal(err)
	}
	fixture, _ := os.ReadFile(filepath.Join("testdata", "stream-malformed.jsonl"))
	if !bytes.Equal(out.Raw, fixture) {
		t.Errorf("Raw lost the malformed lines:\n%s", out.Raw)
	}
	var errs []string
	for _, e := range out.Events {
		if e.Kind == transcript.KindError {
			errs = append(errs, e.Text)
		}
	}
	if len(errs) != 3 || !strings.HasPrefix(errs[0], "line 2 ") {
		t.Errorf("error events = %q, want one per malformed line", errs)
	}
	if !out.Tokens.Reported || out.Tokens.Output != 2 {
		t.Errorf("tokens = %+v", out.Tokens)
	}
}

func TestRunNonZeroExit(t *testing.T) {
	h := newHarness(t, fakeClaude)
	out, err := h.adapter(Options{}).Run(context.Background(), h.workspace(h.env(
		"FAKE_STREAM="+h.stream(t, "stream-api-error.jsonl", ""),
		"FAKE_STDERR=Credit balance is too low",
		"FAKE_EXIT=3",
	)))
	if err != nil {
		t.Fatalf("a non-zero exit is an outcome, not an error: %v", err)
	}
	if out.ExitCode != 3 || out.TimedOut {
		t.Errorf("exit %d, timed out %v; want 3, false", out.ExitCode, out.TimedOut)
	}
	last := out.Events[len(out.Events)-1]
	if last.Kind != transcript.KindError || last.Text != "the agent's error output: Credit balance is too low" {
		t.Errorf("last event = %+v, want the error output", last)
	}
}

func TestRunTimeoutInterrupts(t *testing.T) {
	// The fake ends its turn when interrupted, printing a result, as Claude Code does on SIGINT.
	script := `#!/bin/sh
if [ "$1" = "--version" ]; then echo "2.1.305 (Claude Code)"; exit 0; fi
trap 'echo "{\"type\":\"result\",\"subtype\":\"error_during_execution\",\"is_error\":true,\"usage\":{\"input_tokens\":5,\"output_tokens\":6}}"; exit 130' INT
echo '{"type":"system","subtype":"init","model":"interrupted-model"}'
sleep 30
`
	h := newHarness(t, script)
	w := h.workspace(h.env())
	w.Timeout = 300 * time.Millisecond
	start := time.Now()
	out, err := h.adapter(Options{}).Run(context.Background(), w)
	if err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("Run took %v after a 300ms time limit", took)
	}
	if !out.TimedOut || out.ExitCode != 130 {
		t.Errorf("timed out %v, exit %d; want true, 130", out.TimedOut, out.ExitCode)
	}
	if out.Model != "interrupted-model" || !out.Tokens.Reported || out.Tokens.Output != 6 {
		t.Errorf("model %q, tokens %+v: the result printed on the interrupt was lost", out.Model, out.Tokens)
	}
	if !hasText(out.Events, transcript.KindError, "the attempt reached its time limit or was cancelled: the agent was interrupted") {
		t.Errorf("no event says the time limit passed: %+v", out.Events)
	}
}

func TestRunTimeoutKills(t *testing.T) {
	// The fake ignores the interrupt: the adapter must kill its whole group after the grace period.
	script := `#!/bin/sh
if [ "$1" = "--version" ]; then echo "2.1.305 (Claude Code)"; exit 0; fi
trap '' INT
echo '{"type":"system","subtype":"init","model":"stubborn"}'
sleep 30
echo '{"type":"result","subtype":"success","result":"too late"}'
`
	h := newHarness(t, script)
	w := h.workspace(h.env())
	w.Timeout = 300 * time.Millisecond
	start := time.Now()
	out, err := h.adapter(Options{}).Run(context.Background(), w)
	if err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("Run took %v after a 300ms time limit and a 300ms grace period", took)
	}
	if !out.TimedOut || out.ExitCode != -1 || out.Tokens.Reported {
		t.Errorf("timed out %v, exit %d, tokens %+v; want true, -1 (killed), none", out.TimedOut, out.ExitCode, out.Tokens)
	}
	if out.Model != "stubborn" || hasKind(out.Events, transcript.KindResult) {
		t.Errorf("model %q, events %+v", out.Model, out.Events)
	}
}

func TestRunContextCancelled(t *testing.T) {
	script := `#!/bin/sh
if [ "$1" = "--version" ]; then echo "2.1.305 (Claude Code)"; exit 0; fi
sleep 30
`
	h := newHarness(t, script)
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	out, err := h.adapter(Options{}).Run(ctx, h.workspace(h.env()))
	if err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("Run took %v after its context ended", took)
	}
	if !out.TimedOut {
		t.Errorf("TimedOut is false after the context ended")
	}

	// A context that has already ended starts nothing.
	_, err = h.adapter(Options{}).Run(ctx, h.workspace(h.env()))
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v, want the context's error", err)
	}
}

func TestRunEndsWhatTheAgentLeftRunning(t *testing.T) {
	// The fake leaves a process in its group that holds the output open.
	script := `#!/bin/sh
if [ "$1" = "--version" ]; then echo "2.1.305 (Claude Code)"; exit 0; fi
sleep 30 &
cat "$FAKE_STREAM"
exit 0
`
	h := newHarness(t, script)
	a := h.adapter(Options{})
	a.drain = 10 * time.Second
	start := time.Now()
	out, err := a.Run(context.Background(), h.workspace(h.env("FAKE_STREAM="+h.stream(t, "stream-api-error.jsonl", ""))))
	if err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("Run took %v: the process left in the group was not killed", took)
	}
	if out.ExitCode != 0 || !hasKind(out.Events, transcript.KindResult) {
		t.Errorf("exit %d, events %+v", out.ExitCode, out.Events)
	}
}

func TestRunStopsReadingWhenOutputStaysOpen(t *testing.T) {
	// With job control on, the shell puts the background process in a group of its own, out of the
	// adapter's reach; it still holds the output open. Where the shell cannot do that, the process stays
	// in the group and is killed: either way Run must return soon.
	script := `#!/bin/sh
if [ "$1" = "--version" ]; then echo "2.1.305 (Claude Code)"; exit 0; fi
set -m 2>/dev/null
sleep 30 &
echo $! > "$FAKE_OUT/background"
cat "$FAKE_STREAM"
exit 0
`
	h := newHarness(t, script)
	t.Cleanup(func() {
		if data, err := os.ReadFile(filepath.Join(h.out, "background")); err == nil {
			if pid, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil && pid > 1 {
				if p, err := os.FindProcess(pid); err == nil {
					_ = p.Kill()
				}
			}
		}
	})
	a := h.adapter(Options{})
	a.drain = 500 * time.Millisecond
	start := time.Now()
	out, err := a.Run(context.Background(), h.workspace(h.env("FAKE_STREAM="+h.stream(t, "stream-api-error.jsonl", ""))))
	if err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("Run took %v while a process outside the group held the output", took)
	}
	if !hasKind(out.Events, transcript.KindResult) {
		t.Errorf("the output before the agent ended was lost: %+v", out.Events)
	}
}

func TestRunMissingToken(t *testing.T) {
	for _, env := range [][]string{
		{"PATH=/usr/bin:/bin"},
		{"PATH=/usr/bin:/bin", TokenVar + "=  "},
	} {
		h := newHarness(t, fakeClaude)
		env = append(env, "FAKE_OUT="+h.out, "HOME="+h.home)
		_, err := h.adapter(Options{}).Run(context.Background(), h.workspace(env))
		if err == nil || !strings.HasPrefix(err.Error(), "run `claude setup-token` once and export "+TokenVar) {
			t.Errorf("err = %v, want the remedy first", err)
		}
		if h.ran("ran") || h.ran("version-ran") {
			t.Errorf("the agent ran without a sign-in token")
		}
		h.tmpEmpty(t)
	}
}

func TestRunRedactsSecrets(t *testing.T) {
	h := newHarness(t, fakeClaude)
	jwt := "ey" + "JhbGciOiJSUzI1NiJ9.ey" + "JzdWIiOiJ0ZXN0In0.c2lnbmF0dXJlLXRlc3Q"
	stream := strings.Join([]string{
		`{"type":"system","subtype":"init","model":"m"}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"My token is ` + fakeToken + `."},{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"echo ` + fakeToken + `"}}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"` + TokenVar + `=` + fakeToken + `\nid ` + jwt + `"}]}}`,
		`{"type":"result","subtype":"success","is_error":false,"result":"done ` + fakeToken + `","usage":{"input_tokens":1,"output_tokens":1}}`,
	}, "\n") + "\n"
	out, err := h.adapter(Options{}).Run(context.Background(), h.workspace(h.env(
		"FAKE_STREAM="+h.stream(t, "secrets.jsonl", stream),
		"FAKE_STDERR=bad token "+fakeToken,
		"FAKE_EXIT=1",
	)))
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{fakeToken, jwt} {
		if bytes.Contains(out.Raw, []byte(secret)) {
			t.Errorf("Raw holds a secret")
		}
		for _, e := range out.Events {
			if strings.Contains(fmt.Sprintf("%+v", e), secret) {
				t.Errorf("an event holds a secret: %+v", e)
			}
		}
	}
	if !bytes.Contains(out.Raw, []byte(redacted)) || !hasText(out.Events, transcript.KindMessage, "My token is "+redacted+".") {
		t.Errorf("the secrets were not replaced with %s", redacted)
	}
	for i, line := range bytes.Split(bytes.TrimSpace(out.Raw), []byte("\n")) {
		if !json.Valid(line) {
			t.Errorf("redacting broke line %d: %s", i+1, line)
		}
	}
}

func TestRunVersionTooOld(t *testing.T) {
	h := newHarness(t, fakeClaude)
	_, err := h.adapter(Options{}).Run(context.Background(), h.workspace(h.env("FAKE_VERSION=2.1.256")))
	if err == nil || !strings.HasPrefix(err.Error(), "update Claude Code to 2.1.257 or later (found 2.1.256)") {
		t.Errorf("err = %v, want the remedy first", err)
	}
	if h.ran("ran") {
		t.Errorf("the agent ran after the version check failed")
	}
	h.tmpEmpty(t)
}

func TestRunChecksTheVersionOnce(t *testing.T) {
	h := newHarness(t, fakeClaude)
	a := h.adapter(Options{})
	w := h.workspace(h.env("FAKE_STREAM=" + h.stream(t, "stream-api-error.jsonl", "")))
	if _, err := a.Run(context.Background(), w); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(h.out, "version-ran")); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Run(context.Background(), w); err != nil {
		t.Fatal(err)
	}
	if h.ran("version-ran") {
		t.Errorf("the version was checked again")
	}
}

func TestRunRefusesBadPrompts(t *testing.T) {
	for _, prompt := range []string{"", " \n\t", "-p is a flag", "--help", "\n/review", " /init", "a\x00b", strings.Repeat("x", maxPromptBytes+1)} {
		h := newHarness(t, fakeClaude)
		w := h.workspace(h.env())
		w.Prompt = prompt
		_, err := h.adapter(Options{}).Run(context.Background(), w)
		if err == nil {
			t.Errorf("prompt %.20q: no error", prompt)
		}
		if h.ran("ran") {
			t.Errorf("prompt %.20q: the agent ran", prompt)
		}
	}
}

func TestRunRefusesBadWorkspaces(t *testing.T) {
	h := newHarness(t, fakeClaude)
	a := h.adapter(Options{})
	if _, err := a.Run(context.Background(), nil); err == nil {
		t.Errorf("no workspace: no error")
	}
	w := h.workspace(h.env())
	w.Dir = "relative/ws"
	if _, err := a.Run(context.Background(), w); err == nil {
		t.Errorf("relative workspace: no error")
	}
	w.Dir = filepath.Join(h.root, "missing")
	if _, err := a.Run(context.Background(), w); err == nil {
		t.Errorf("missing workspace: no error")
	}
	// A workspace under the home folder: the settings deny every read there.
	w = h.workspace(append(h.env(), "HOME="+h.root))
	_, err := a.Run(context.Background(), w)
	if err == nil || !strings.HasPrefix(err.Error(), "build the workspace outside the home folder") {
		t.Errorf("workspace under home: err = %v", err)
	}
	// The adapter's own folder inside the workspace.
	b := h.adapter(Options{})
	b.tmpRoot = h.ws
	if _, err := b.Run(context.Background(), h.workspace(h.env())); err == nil {
		t.Errorf("adapter folder inside the workspace: no error")
	}
	if h.ran("ran") || h.ran("version-ran") {
		t.Errorf("the agent ran")
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func hasKind(evs []transcript.Event, kind string) bool {
	for _, e := range evs {
		if e.Kind == kind {
			return true
		}
	}
	return false
}

func hasText(evs []transcript.Event, kind, text string) bool {
	for _, e := range evs {
		if e.Kind == kind && e.Text == text {
			return true
		}
	}
	return false
}

func TestCheckPromptAcceptsTaskText(t *testing.T) {
	for _, prompt := range []string{"# Prove `x`\n\nProve it.", "Prove x.", "  ## heading", "!important", "x - y / z"} {
		if err := checkPrompt(prompt); err != nil {
			t.Errorf("checkPrompt(%q) = %v", prompt, err)
		}
	}
}

func TestSettingsDeniedFolders(t *testing.T) {
	home := filepath.Join("/", "Users", "alice")
	repo := filepath.Join("/", "srv", "chartless")
	work := filepath.Join("/", "srv", "chartless", "work")
	b, err := settingsJSON(home, repo, work, repo, filepath.Join(home, "work"), "relative", "", filepath.Join("/", "srv", "a*b"))
	if err != nil {
		t.Fatal(err)
	}
	var s settingsFile
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	want := []string{"WebFetch", "WebSearch", "Read(~/**)", "Edit(~/**)", "Read(/" + repo + "/**)", "Edit(/" + repo + "/**)", "Read(/" + work + "/**)", "Edit(/" + work + "/**)"}
	if strings.Join(s.Permissions.Deny, " ") != strings.Join(want, " ") {
		t.Errorf("deny %q", s.Permissions.Deny)
	}
	if strings.Join(s.Sandbox.Filesystem.DenyRead, " ") != strings.Join([]string{"~/", repo, work}, " ") {
		t.Errorf("denyRead %q", s.Sandbox.Filesystem.DenyRead)
	}
}

func TestRunDoesNotDenyItsOwnWorkspace(t *testing.T) {
	h := newHarness(t, fakeClaude)
	w := h.workspace(h.env("FAKE_STREAM=" + h.stream(t, "stream-api-error.jsonl", "")))
	w.WorkDir = h.root // holds the workspace
	if _, err := h.adapter(Options{}).Run(context.Background(), w); err != nil {
		t.Fatal(err)
	}
	var s settingsFile
	if err := json.Unmarshal([]byte(h.read(t, "settings.json")), &s); err != nil {
		t.Fatal(err)
	}
	if contains(s.Sandbox.Filesystem.DenyRead, h.root) {
		t.Errorf("the folder that holds the workspace is denied: %+v", s)
	}
}
