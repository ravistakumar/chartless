package codex

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	// pinnedVersion is the Codex CLI version whose documentation the adapter is built from.
	pinnedVersion = "0.143.0"
	// loginVar names a folder the user made for chartless and signed in to with
	// `CODEX_HOME=<folder> codex login`, using Codex's file credential store.
	loginVar = "CHARTLESS_CODEX_LOGIN_HOME"
	// authFile is the sign-in file of Codex's file credential store, in its CODEX_HOME.
	authFile = "auth.json"
)

// loginFolder returns the folder named by CHARTLESS_CODEX_LOGIN_HOME after checking, without opening
// it, that it holds a sign-in file. The adapter never reads or copies that file: it links to it.
func loginFolder(env []string, workspace string) (string, error) {
	dir, _ := envLookup(env, loginVar)
	remedy := "sign in to Codex for chartless once: make a folder outside the repository, put " +
		"`cli_auth_credentials_store = \"file\"` in its config.toml, run `CODEX_HOME=<folder> codex login`, " +
		"and export " + loginVar + "=<folder> (see docs/adapters.md)"
	switch {
	case strings.TrimSpace(dir) == "":
		return "", errors.New(remedy + ": " + loginVar + " is not set, and a fresh CODEX_HOME is signed out")
	case !filepath.IsAbs(dir):
		return "", fmt.Errorf("give %s as an absolute path: %q is not one", loginVar, dir)
	}
	dir = filepath.Clean(dir)
	if within(dir, workspace) || within(workspace, dir) {
		return "", fmt.Errorf("keep the sign-in folder and the workspace apart: %s and %s overlap", dir, workspace)
	}
	fi, err := os.Stat(filepath.Join(dir, authFile))
	if err != nil || !fi.Mode().IsRegular() {
		return "", errors.New(remedy + ": " + filepath.Join(dir, authFile) + " is not there")
	}
	return dir, nil
}

// layout is the adapter's own folder for one attempt, outside the workspace.
type layout struct {
	codexHome string // CODEX_HOME: fresh, holding only a link to the sign-in file
	home      string // HOME: fresh and empty, so that the user's skills and shell files stay out
	prompt    string // the prompt, given on standard input
}

// writeLayout makes the adapter's files in tmp.
func writeLayout(tmp, login, prompt string) (layout, error) {
	l := layout{
		codexHome: filepath.Join(tmp, "codex-home"),
		home:      filepath.Join(tmp, "home"),
		prompt:    filepath.Join(tmp, "prompt.md"),
	}
	for _, d := range []string{l.codexHome, l.home} {
		if err := os.Mkdir(d, 0o700); err != nil {
			return l, err
		}
	}
	if err := os.Symlink(filepath.Join(login, authFile), filepath.Join(l.codexHome, authFile)); err != nil {
		return l, err
	}
	if err := os.WriteFile(l.prompt, []byte(prompt), 0o600); err != nil {
		return l, err
	}
	return l, nil
}

// buildArgs returns the arguments after the program's name. approval_policy=never makes a command that
// the sandbox stops fail at once, instead of waiting for an approval nobody can give; it does not widen
// the sandbox. The trailing "-" reads the prompt from standard input.
func buildArgs(dir, model string) []string {
	args := []string{"exec", "--json", "-C", dir}
	if model != "" {
		args = append(args, "-m", model)
	}
	return append(args,
		"--sandbox", "workspace-write",
		"--skip-git-repo-check",
		"-c", "approval_policy=never",
		"-c", "web_search=disabled",
		"-c", "sandbox_workspace_write.network_access=false",
		"-c", "cli_auth_credentials_store=file",
		"-",
	)
}

// buildEnv returns the agent's environment: the runner's, without the variables that could bill per use
// or carry the user's own configuration (every OPENAI_* and CODEX_* variable, and the XDG folders, which
// would lead back into the real home folder) and without the variables every adapter removes
// (commonDrop); then the fresh CODEX_HOME and HOME.
func buildEnv(base []string, dir string, l layout) []string {
	env := envWithout(base, func(name string) bool {
		upper := strings.ToUpper(name)
		switch {
		case strings.HasPrefix(upper, "OPENAI_"), strings.HasPrefix(upper, "CODEX_"):
			return true
		case name == "XDG_CONFIG_HOME", name == "XDG_DATA_HOME", name == "XDG_STATE_HOME", name == "XDG_CACHE_HOME":
			return true
		}
		return commonDrop(name)
	})
	env = envSet(env, "PWD", dir)
	env = envSet(env, "CODEX_HOME", l.codexHome)
	return envSet(env, "HOME", l.home)
}
