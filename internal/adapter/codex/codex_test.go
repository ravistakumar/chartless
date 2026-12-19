package codex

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

// fakeCodex stands in for the Codex CLI. It answers --version with $FAKE_VERSION, records its arguments
// (one file each), its environment, its folder, its standard input, the listings of CODEX_HOME and HOME
// and the target of CODEX_HOME/auth.json in $FAKE_OUT, prints $FAKE_STREAM and $FAKE_STDERR, and exits
// with $FAKE_EXIT. It never opens auth.json.
const fakeCodex = `#!/bin/sh
if [ "$1" = "--version" ]; then
  : > "$FAKE_OUT/version-ran"
  echo "codex-cli ${FAKE_VERSION:-0.143.0}"
  exit 0
fi
out=$FAKE_OUT
: > "$out/ran"
i=0
for a in "$@"; do i=$((i+1)); printf '%s' "$a" > "$out/arg.$i"; done
env > "$out/env"
pwd > "$out/pwd"
cat > "$out/stdin"
ls -A "$CODEX_HOME" > "$out/codex-home-ls" 2>&1
ls -A "$HOME" > "$out/home-ls" 2>&1
if [ -L "$CODEX_HOME/auth.json" ]; then readlink "$CODEX_HOME/auth.json" > "$out/auth-link"; fi
if [ -n "$FAKE_STREAM" ]; then cat "$FAKE_STREAM"; fi
if [ -n "$FAKE_STDERR" ]; then printf '%s\n' "$FAKE_STDERR" >&2; fi
exit "${FAKE_EXIT:-0}"
`

// harness is one test's folders: a fake home folder holding the sign-in folder for chartless, the
// workspace, the fake's records and the adapter's temporary root.
type harness struct {
	root, home, login, ws, out, tmp, bin string
}

func newHarness(t *testing.T, script string) *harness {
	t.Helper()
	root := t.TempDir()
	h := &harness{
		root:  root,
		home:  filepath.Join(root, "home"),
		login: filepath.Join(root, "home", ".chartless-codex"),
		ws:    filepath.Join(root, "ws"),
		out:   filepath.Join(root, "out"),
		tmp:   filepath.Join(root, "tmp"),
		bin:   filepath.Join(root, "bin", "codex"),
	}
	for _, d := range []string{h.login, h.ws, h.out, h.tmp, filepath.Dir(h.bin)} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(h.login, "config.toml"), []byte("cli_auth_credentials_store = \"file\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.login, authFile), []byte(`{"tokens":{"access_token":"not-a-real-token"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(h.bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return h
}

// env is a small, known environment for the agent, with the sign-in folder.
func (h *harness) env(extra ...string) []string {
	return append([]string{
		"PATH=/usr/bin:/bin",
		"HOME=" + h.home,
		"LANG=C",
		"FAKE_OUT=" + h.out,
		loginVar + "=" + h.login,
	}, extra...)
}

func (h *harness) workspace(env []string) *agent.Workspace {
	return &agent.Workspace{
		Dir:       h.ws,
		TaskID:    "list-length-append",
		TaskName:  "length-append",
		Condition: "skill",
		Prompt:    "# Task\n\n- Prove length-append in src/Proof.antt.\n",
		Env:       env,
		Timeout:   30 * time.Second,
	}
}

func (h *harness) adapter() *adapter {
	return &adapter{opts: Options{Binary: h.bin}, grace: 300 * time.Millisecond, drain: 2 * time.Second, tmpRoot: h.tmp}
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

func (h *harness) recordedEnv(t *testing.T) map[string]string {
	t.Helper()
	env := map[string]string{}
	sc := bufio.NewScanner(strings.NewReader(h.read(t, "env")))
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

// loginState lists the sign-in folder's files with their modes and contents.
func (h *harness) loginState(t *testing.T) string {
	t.Helper()
	entries, err := os.ReadDir(h.login)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, e := range entries {
		p := filepath.Join(h.login, e.Name())
		fi, err := os.Lstat(p)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&b, "%s %v %d %v\n", e.Name(), fi.Mode(), fi.Size(), fi.ModTime().UnixNano())
	}
	return b.String()
}

func TestNew(t *testing.T) {
	a := New(Options{})
	if a.Name() != "codex" || !a.Real() {
		t.Errorf("New: name %q, real %v; want codex, true", a.Name(), a.Real())
	}
}

func TestRunCommandLineAndEnvironment(t *testing.T) {
	h := newHarness(t, fakeCodex)
	t.Setenv("W5_SENTINEL", "from the test process")
	// The adapter must not read the sign-in file: make it unreadable.
	auth := filepath.Join(h.login, authFile)
	if err := os.Chmod(auth, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(auth, 0o600) })
	before := h.loginState(t)

	input := h.env(
		"FAKE_STREAM="+h.stream(t, "exec-solved.jsonl", ""),
		"OPENAI_API_KEY=not-a-real-key",
		"OPENAI_BASE_URL=https://proxy.example.com",
		"CODEX_HOME="+filepath.Join(h.home, ".codex"),
		"CODEX_API_KEY=not-a-real-key",
		"XDG_CONFIG_HOME="+filepath.Join(h.home, ".config"),
		"BASH_ENV="+filepath.Join(h.home, ".bashrc"),
		"ENV="+filepath.Join(h.home, ".shrc"),
		"ZDOTDIR="+h.home,
		"GITHUB_TOKEN=not-a-real-token",
		"CHARTLESS_WORK="+filepath.Join(h.home, "repo", "work"),
		"PWD="+filepath.Join(h.home, "repo"),
		"OLDPWD="+h.home,
		"_="+filepath.Join(h.home, "repo", "bin", "chartless"),
		"GOPATH="+filepath.Join(h.home, "go"),
	)
	w := h.workspace(input)
	w.Model = "test-model"
	out, err := h.adapter().Run(context.Background(), w)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.AllowedDirs) != 2 || filepath.Base(out.AllowedDirs[0]) != "codex-home" || filepath.Base(out.AllowedDirs[1]) != "home" ||
		!strings.HasPrefix(out.AllowedDirs[0], h.tmp+string(filepath.Separator)) {
		t.Errorf("allowed folders %q", out.AllowedDirs)
	}

	want := []string{
		"exec", "--json", "-C", h.ws, "-m", "test-model",
		"--sandbox", "workspace-write", "--skip-git-repo-check",
		"-c", "approval_policy=never",
		"-c", "web_search=disabled",
		"-c", "sandbox_workspace_write.network_access=false",
		"-c", "cli_auth_credentials_store=file",
		"-",
	}
	if got := h.args(t); !reflect.DeepEqual(got, want) {
		t.Errorf("arguments:\n got %q\nwant %q", got, want)
	}
	if got := h.read(t, "stdin"); got != w.Prompt {
		t.Errorf("standard input = %q, want the prompt", got)
	}
	if got := strings.TrimSpace(h.read(t, "pwd")); got != h.ws {
		t.Errorf("the agent ran in %s, want %s", got, h.ws)
	}

	env := h.recordedEnv(t)
	codexHome, home := env["CODEX_HOME"], env["HOME"]
	if !within(codexHome, h.tmp) || filepath.Base(codexHome) != "codex-home" {
		t.Errorf("CODEX_HOME = %s, want a fresh folder in %s", codexHome, h.tmp)
	}
	if !within(home, h.tmp) || filepath.Base(home) != "home" {
		t.Errorf("HOME = %s, want a fresh folder in %s", home, h.tmp)
	}
	if got := h.read(t, "codex-home-ls"); got != authFile+"\n" {
		t.Errorf("CODEX_HOME holds %q, want only the link to the sign-in file", got)
	}
	if got := h.read(t, "home-ls"); got != "" {
		t.Errorf("HOME holds %q, want nothing", got)
	}
	if got := strings.TrimSpace(h.read(t, "auth-link")); got != auth {
		t.Errorf("auth.json links to %s, want %s", got, auth)
	}
	for k, v := range map[string]string{"PWD": h.ws, "GOPATH": filepath.Join(h.home, "go"), "LANG": "C"} {
		if env[k] != v {
			t.Errorf("%s = %q, want %q", k, env[k], v)
		}
	}
	for _, k := range []string{
		"OPENAI_API_KEY", "OPENAI_BASE_URL", "CODEX_API_KEY", "XDG_CONFIG_HOME", "BASH_ENV", "ENV", "ZDOTDIR",
		"GITHUB_TOKEN", "CHARTLESS_WORK", loginVar, "OLDPWD", "W5_SENTINEL",
	} {
		if v, ok := env[k]; ok {
			t.Errorf("%s reached the agent: %q", k, v)
		}
	}
	// Nothing the adapter adds points inside the home folder: an entry that names it must come unchanged
	// from the environment the runner gave. (The link to the sign-in file does, as the user set it up.)
	given := map[string]bool{}
	for _, kv := range input {
		given[kv] = true
	}
	for k, v := range env {
		if strings.Contains(v, h.home) && !given[k+"="+v] {
			t.Errorf("the adapter points the agent into the home folder: %s=%s", k, v)
		}
	}
	for _, a := range h.args(t) {
		if strings.Contains(a, h.home) {
			t.Errorf("an argument points into the home folder: %q", a)
		}
	}

	if after := h.loginState(t); after != before {
		t.Errorf("the sign-in folder changed:\n%s\nwas\n%s", after, before)
	}
	if out.ExitCode != 0 || out.TimedOut || out.Model != "" {
		t.Errorf("exit %d, timed out %v, model %q", out.ExitCode, out.TimedOut, out.Model)
	}
	if want := (results.Tokens{Reported: true, Input: 315, CacheRead: 24448, Output: 58, Reasoning: 64}); out.Tokens != want {
		t.Errorf("tokens = %+v, want %+v", out.Tokens, want)
	}
	fixture, _ := os.ReadFile(filepath.Join("testdata", "exec-solved.jsonl"))
	if !bytes.Equal(out.Raw, fixture) {
		t.Errorf("Raw is not the agent's whole output")
	}
	if len(out.Events) != 8 || out.Events[3].Command != "antt check src" || out.Events[3].Exit == nil || *out.Events[3].Exit != 1 {
		t.Errorf("events = %+v", out.Events)
	}
	h.tmpEmpty(t)
}

func TestRunWithoutModel(t *testing.T) {
	h := newHarness(t, fakeCodex)
	if _, err := h.adapter().Run(context.Background(), h.workspace(h.env())); err != nil {
		t.Fatal(err)
	}
	for _, a := range h.args(t) {
		if a == "-m" {
			t.Errorf("-m given without a model: %q", h.args(t))
		}
	}
}

func TestRunUsesTheProcessEnvironment(t *testing.T) {
	// With no environment from the runner, the adapter starts from its own process's.
	h := newHarness(t, fakeCodex)
	t.Setenv("FAKE_OUT", h.out)
	t.Setenv(loginVar, h.login)
	w := h.workspace(nil)
	if _, err := h.adapter().Run(context.Background(), w); err != nil {
		t.Fatal(err)
	}
	if env := h.recordedEnv(t); !within(env["CODEX_HOME"], h.tmp) {
		t.Errorf("CODEX_HOME = %q", env["CODEX_HOME"])
	}
}

func TestRunLoginErrors(t *testing.T) {
	const remedy = "sign in to Codex for chartless once"
	const apart = "keep the sign-in folder and the workspace apart"
	mkdir := func(t *testing.T, d string) string {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		return d
	}
	tests := []struct {
		name   string
		login  func(t *testing.T, h *harness) string // "" leaves the variable out
		prefix string
	}{
		{"unset", func(*testing.T, *harness) string { return "" }, remedy},
		{"blank", func(*testing.T, *harness) string { return " " }, remedy},
		{"relative", func(*testing.T, *harness) string { return "relative/login" }, "give " + loginVar + " as an absolute path"},
		{"no sign-in file", func(t *testing.T, h *harness) string { return mkdir(t, filepath.Join(h.root, "empty")) }, remedy},
		{"sign-in file is a folder", func(t *testing.T, h *harness) string {
			mkdir(t, filepath.Join(h.root, "odd", authFile))
			return filepath.Join(h.root, "odd")
		}, remedy},
		{"the workspace", func(_ *testing.T, h *harness) string { return h.ws }, apart},
		{"inside the workspace", func(t *testing.T, h *harness) string { return mkdir(t, filepath.Join(h.ws, "login")) }, apart},
		{"around the workspace", func(_ *testing.T, h *harness) string { return h.root }, apart},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t, fakeCodex)
			env := h.env()[:4] // without the sign-in folder
			if l := tt.login(t, h); l != "" {
				env = append(env, loginVar+"="+l)
			}
			_, err := h.adapter().Run(context.Background(), h.workspace(env))
			if err == nil {
				t.Fatal("no error")
			}
			if !strings.HasPrefix(err.Error(), tt.prefix) {
				t.Errorf("err = %v, want it to start with %q", err, tt.prefix)
			}
			if h.ran("ran") || h.ran("version-ran") {
				t.Errorf("the agent ran")
			}
			h.tmpEmpty(t)
		})
	}
}

func TestRunEmptyPrompt(t *testing.T) {
	h := newHarness(t, fakeCodex)
	w := h.workspace(h.env())
	w.Prompt = " \n"
	_, err := h.adapter().Run(context.Background(), w)
	if err == nil || !strings.HasPrefix(err.Error(), "write the task into the workspace's TASK.md") {
		t.Errorf("err = %v", err)
	}
	if h.ran("ran") {
		t.Errorf("the agent ran")
	}
}

func TestRunVersionPin(t *testing.T) {
	h := newHarness(t, fakeCodex)
	_, err := h.adapter().Run(context.Background(), h.workspace(h.env("FAKE_VERSION=0.144.0")))
	if err == nil || !strings.HasPrefix(err.Error(), "install the Codex CLI 0.143.0 (found 0.144.0)") {
		t.Errorf("err = %v, want the remedy first", err)
	}
	if h.ran("ran") {
		t.Errorf("the agent ran after the version check failed")
	}
	h.tmpEmpty(t)
}

func TestRunMissingExecutable(t *testing.T) {
	h := newHarness(t, fakeCodex)
	a := h.adapter()
	a.opts.Binary = ""
	env := h.env()
	env[0] = "PATH=/nowhere"
	_, err := a.Run(context.Background(), h.workspace(env))
	if err == nil || !strings.HasPrefix(err.Error(), "install the Codex CLI 0.143.0 first") {
		t.Errorf("err = %v, want the remedy first", err)
	}
}

func TestRunMalformedLine(t *testing.T) {
	h := newHarness(t, fakeCodex)
	out, err := h.adapter().Run(context.Background(), h.workspace(h.env("FAKE_STREAM="+h.stream(t, "exec-malformed.jsonl", ""))))
	if err != nil {
		t.Fatal(err)
	}
	fixture, _ := os.ReadFile(filepath.Join("testdata", "exec-malformed.jsonl"))
	if !bytes.Equal(out.Raw, fixture) {
		t.Errorf("Raw lost the malformed lines:\n%s", out.Raw)
	}
	var errs []string
	for _, e := range out.Events {
		if e.Kind == transcript.KindError {
			errs = append(errs, e.Text)
		}
	}
	if len(errs) != 2 || !strings.HasPrefix(errs[0], "line 2 ") || !strings.HasPrefix(errs[1], "line 4 ") {
		t.Errorf("error events = %q, want one per malformed line", errs)
	}
}

func TestRunNonZeroExit(t *testing.T) {
	h := newHarness(t, fakeCodex)
	out, err := h.adapter().Run(context.Background(), h.workspace(h.env(
		"FAKE_STREAM="+h.stream(t, "exec-failed.jsonl", ""),
		"FAKE_STDERR=Error: unexpected status 401 Unauthorized",
		"FAKE_EXIT=1",
	)))
	if err != nil {
		t.Fatalf("a non-zero exit is an outcome, not an error: %v", err)
	}
	if out.ExitCode != 1 || out.TimedOut || out.Tokens.Reported {
		t.Errorf("exit %d, timed out %v, tokens %+v", out.ExitCode, out.TimedOut, out.Tokens)
	}
	var texts []string
	for _, e := range out.Events {
		texts = append(texts, e.Text)
	}
	want := []string{
		"stream disconnected before completion",
		"the turn failed: rate limit reached",
		"the agent's error output: Error: unexpected status 401 Unauthorized",
	}
	if !reflect.DeepEqual(texts, want) {
		t.Errorf("events = %q, want %q", texts, want)
	}
}

func TestRunTimeout(t *testing.T) {
	for _, tt := range []struct {
		name, trap string
		exit       int
		tokens     bool
	}{
		// Codex ends its turn on the interrupt and reports the turn's usage.
		{"interrupted", `trap 'echo "{\"type\":\"turn.completed\",\"usage\":{\"input_tokens\":7,\"output_tokens\":3}}"; exit 130' INT`, 130, true},
		// Codex ignores the interrupt: the adapter kills its group.
		{"killed", `trap '' INT`, -1, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			script := "#!/bin/sh\n" +
				"if [ \"$1\" = \"--version\" ]; then echo \"codex-cli 0.143.0\"; exit 0; fi\n" +
				tt.trap + "\n" +
				"echo '{\"type\":\"thread.started\",\"thread_id\":\"t\"}'\n" +
				"sleep 30\n"
			h := newHarness(t, script)
			w := h.workspace(h.env())
			w.Timeout = 300 * time.Millisecond
			start := time.Now()
			out, err := h.adapter().Run(context.Background(), w)
			if err != nil {
				t.Fatal(err)
			}
			if took := time.Since(start); took > 5*time.Second {
				t.Errorf("Run took %v after a 300ms time limit", took)
			}
			if !out.TimedOut || out.ExitCode != tt.exit || out.Tokens.Reported != tt.tokens {
				t.Errorf("timed out %v, exit %d, tokens %+v", out.TimedOut, out.ExitCode, out.Tokens)
			}
			h.tmpEmpty(t)
		})
	}
}

func TestRunRedactsCredentials(t *testing.T) {
	h := newHarness(t, fakeCodex)
	jwt := "ey" + "JhbGciOiJSUzI1NiJ9.ey" + "JzdWIiOiJ0ZXN0In0.c2lnbmF0dXJlLXRlc3Q"
	refresh := "rt_" + "chartless-test-only-refresh-value"
	key := "sk-" + "proj-" + "chartlesstestonly0123456789"
	// An agent that prints a sign-in file: its JSON sits, escaped, inside the item's output.
	authJSON := `{"OPENAI_API_KEY":null,"tokens":{"id_token":"` + jwt + `","access_token":"` + jwt + `","refresh_token":"` + refresh + `"}}`
	quoted, _ := json.Marshal(authJSON)
	stream := strings.Join([]string{
		`{"type":"item.completed","item":{"id":"i1","type":"command_execution","command":"cat auth.json","aggregated_output":` + string(quoted) + `,"exit_code":0}}`,
		`{"type":"item.completed","item":{"id":"i2","type":"agent_message","text":"The key is ` + key + `, the refresh token ` + refresh + `."}}`,
		`{"type":"turn.completed","usage":{"input_tokens":1,"output_tokens":1}}`,
	}, "\n") + "\n"
	out, err := h.adapter().Run(context.Background(), h.workspace(h.env("FAKE_STREAM="+h.stream(t, "secrets.jsonl", stream))))
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{jwt, refresh, key} {
		if bytes.Contains(out.Raw, []byte(secret)) {
			t.Errorf("Raw holds a secret: %s", out.Raw)
		}
		for _, e := range out.Events {
			if strings.Contains(fmt.Sprintf("%+v", e), secret) {
				t.Errorf("an event holds a secret: %+v", e)
			}
		}
	}
	for i, line := range bytes.Split(bytes.TrimSpace(out.Raw), []byte("\n")) {
		if !json.Valid(line) {
			t.Errorf("redacting broke line %d: %s", i+1, line)
		}
	}
	if !bytes.Contains(out.Raw, []byte(`\"refresh_token\":\"[redacted]\"`)) {
		t.Errorf("the escaped refresh token was not replaced: %s", out.Raw)
	}
}

func TestRunRefusesTheTemporaryFolderInsideTheWorkspace(t *testing.T) {
	h := newHarness(t, fakeCodex)
	a := h.adapter()
	a.tmpRoot = h.ws
	if _, err := a.Run(context.Background(), h.workspace(h.env())); err == nil || !strings.HasPrefix(err.Error(), "set TMPDIR") {
		t.Errorf("err = %v", err)
	}
	if h.ran("ran") {
		t.Errorf("the agent ran")
	}
}

func TestRunContextAlreadyEnded(t *testing.T) {
	h := newHarness(t, fakeCodex)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := h.adapter().Run(ctx, h.workspace(h.env())); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want the context's error", err)
	}
	if h.ran("ran") || h.ran("version-ran") {
		t.Errorf("the agent ran")
	}
}
