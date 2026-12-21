package claude

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	// TokenVar is the environment variable that holds the user's sign-in token, made once with
	// `claude setup-token`. The runner reads it too, to keep the token out of everything it stores.
	TokenVar = "CLAUDE_CODE_OAUTH_TOKEN"
	// defaultMaxTurns matches the limit of the pilot's small run (docs/pilot.md).
	defaultMaxTurns = 60
	// minVersion is the first version that knows permissions.blockReadsOutsideWorkingDirectories.
	minVersion = "2.1.257"
	// maxPromptBytes keeps the prompt well under Linux's limit for one argument (128 KiB).
	maxPromptBytes = 100 << 10
)

// checkPrompt checks that the prompt can be passed as the one argument of -p. A prompt that starts with
// "-" would be read as an option, and one that starts with "/" as a slash command. TASK.md starts with a
// heading ("# Prove …"), which is plain text to claude -p (to check in the pilot's smoke run).
func checkPrompt(p string) error {
	start := strings.TrimLeft(p, " \t\r\n")
	switch {
	case start == "":
		return errors.New("write the task into the workspace's TASK.md: the prompt is empty")
	case len(p) > maxPromptBytes:
		return fmt.Errorf("shorten TASK.md to %d KiB or less: Claude Code takes the prompt as one argument", maxPromptBytes>>10)
	case strings.ContainsRune(p, 0):
		return errors.New("remove the NUL byte from TASK.md: a program argument cannot hold one")
	case start[0] == '-' || start[0] == '/':
		return fmt.Errorf("start TASK.md with a heading or a sentence: Claude Code would read a prompt that starts with %q as an option or a slash command", start[:1])
	}
	return nil
}

// layout is the adapter's own folder for one attempt, outside the workspace.
type layout struct {
	configDir string // CLAUDE_CONFIG_DIR: empty, so signed out and without the user's settings
	settings  string // the --settings file
	mcp       string // the --mcp-config file: no servers
}

// writeLayout makes the adapter's files in tmp.
func writeLayout(tmp string, settings []byte) (layout, error) {
	l := layout{
		configDir: filepath.Join(tmp, "config"),
		settings:  filepath.Join(tmp, "settings.json"),
		mcp:       filepath.Join(tmp, "mcp.json"),
	}
	if err := os.Mkdir(l.configDir, 0o700); err != nil {
		return l, err
	}
	if err := os.WriteFile(l.settings, settings, 0o600); err != nil {
		return l, err
	}
	if err := os.WriteFile(l.mcp, []byte("{\"mcpServers\":{}}\n"), 0o600); err != nil {
		return l, err
	}
	return l, nil
}

// The settings file. Keys are those of Claude Code's documentation; docs/adapters.md lists the ones whose
// effect is still to check in the pilot's smoke run.
type settingsFile struct {
	Permissions settingsPermissions `json:"permissions"`
	Sandbox     settingsSandbox     `json:"sandbox"`
}

type settingsPermissions struct {
	Allow                               []string `json:"allow"`
	Deny                                []string `json:"deny"`
	BlockReadsOutsideWorkingDirectories bool     `json:"blockReadsOutsideWorkingDirectories"`
}

type settingsSandbox struct {
	Enabled                  bool               `json:"enabled"`
	FailIfUnavailable        bool               `json:"failIfUnavailable"`
	AllowUnsandboxedCommands bool               `json:"allowUnsandboxedCommands"`
	AutoAllowBashIfSandboxed bool               `json:"autoAllowBashIfSandboxed"`
	Network                  settingsNetwork    `json:"network"`
	Filesystem               settingsFilesystem `json:"filesystem"`
}

type settingsNetwork struct {
	AllowedDomains  []string `json:"allowedDomains"`
	StrictAllowlist bool     `json:"strictAllowlist"`
}

type settingsFilesystem struct {
	DenyRead []string `json:"denyRead"`
}

// settingsJSON returns the settings for one attempt. The file tools may read and edit the workspace
// (the start folder) and nothing under the home folder; the skill tool may load the workspace's skill
// (in dontAsk mode a tool that would ask is denied, so it is allowed here); the web tools are denied;
// shell commands run in the sandbox with no network and may not read the home folder. The repository
// (where the answers are) and the work folder (the official library and the results) are each named on
// their own when they are outside the home folder.
func settingsJSON(home string, denied ...string) ([]byte, error) {
	s := settingsFile{
		Permissions: settingsPermissions{
			Allow:                               []string{"Read(./**)", "Edit(./**)", "Skill", "Bash(antt *)", "Bash(./.antt/bin/antt *)"},
			Deny:                                []string{"WebFetch", "WebSearch", "Read(~/**)", "Edit(~/**)"},
			BlockReadsOutsideWorkingDirectories: true,
		},
		Sandbox: settingsSandbox{
			Enabled:                  true,
			FailIfUnavailable:        true,
			AllowUnsandboxedCommands: false,
			AutoAllowBashIfSandboxed: true,
			Network:                  settingsNetwork{AllowedDomains: []string{}, StrictAllowlist: true},
			Filesystem:               settingsFilesystem{DenyRead: []string{"~/"}},
		},
	}
	seen := map[string]bool{}
	for _, dir := range denied {
		if dir == "" || !filepath.IsAbs(dir) || (home != "" && within(dir, home)) || strings.ContainsAny(dir, "()*?[]{}") {
			continue
		}
		dir = filepath.Clean(dir)
		if seen[dir] {
			continue
		}
		seen[dir] = true
		// Claude Code reads a rule path that starts with // as an absolute path.
		s.Permissions.Deny = append(s.Permissions.Deny, "Read(/"+dir+"/**)", "Edit(/"+dir+"/**)")
		s.Sandbox.Filesystem.DenyRead = append(s.Sandbox.Filesystem.DenyRead, dir)
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// buildArgs returns the arguments after the program's name. The prompt comes right after -p, before the
// options; --disallowedTools takes a list, so it comes last.
func buildArgs(prompt, model string, maxTurns int, l layout) []string {
	args := []string{
		"-p", prompt,
		"--output-format", "stream-json",
		"--verbose",
		"--max-turns", strconv.Itoa(maxTurns),
	}
	if model != "" {
		args = append(args, "--model", model)
	}
	return append(args,
		"--permission-mode", "dontAsk",
		"--setting-sources", "project",
		"--settings", l.settings,
		"--strict-mcp-config",
		"--mcp-config", l.mcp,
		"--disallowedTools", "WebFetch", "WebSearch",
	)
}

// buildEnv returns the agent's environment: the runner's, without the variables that could bill per use,
// switch the model provider or carry the user's own configuration (every ANTHROPIC_* and CLAUDE_CODE_*
// variable but the sign-in token, CLAUDECODE and CLAUDE_CONFIG_DIR) and without the variables every
// adapter removes (commonDrop); then the empty configuration folder, the switches that turn off
// CLAUDE.md files and auto memory, and the one that turns off what a run does not need: the
// self-update (which would change the agent between attempts), telemetry and error reports.
func buildEnv(base []string, dir, configDir string) []string {
	env := envWithout(base, func(name string) bool {
		if name == TokenVar {
			return false
		}
		upper := strings.ToUpper(name)
		if strings.HasPrefix(upper, "ANTHROPIC_") || strings.HasPrefix(upper, "CLAUDE_CODE_") ||
			upper == "CLAUDECODE" || upper == "CLAUDE_CONFIG_DIR" {
			return true
		}
		return commonDrop(name)
	})
	env = envSet(env, "PWD", dir)
	env = envSet(env, "CLAUDE_CONFIG_DIR", configDir)
	env = envSet(env, "CLAUDE_CODE_DISABLE_CLAUDE_MDS", "1")
	env = envSet(env, "CLAUDE_CODE_DISABLE_AUTO_MEMORY", "1")
	return envSet(env, "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC", "1")
}
