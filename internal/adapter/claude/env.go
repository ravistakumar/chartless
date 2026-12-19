// This file is shared: internal/adapter/claude and internal/adapter/codex hold identical copies, but for
// the package line. TestSharedFiles in the claude package checks it. Change both.

package claude

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ravistakumar/chartless/internal/agent"
)

// checkWorkspace checks that w names an existing folder by its absolute path.
func checkWorkspace(w *agent.Workspace) error {
	if w == nil {
		return errors.New("give the adapter a workspace: it got none")
	}
	if !filepath.IsAbs(w.Dir) {
		return fmt.Errorf("give the workspace as an absolute path: %q is not one", w.Dir)
	}
	fi, err := os.Stat(w.Dir)
	if err != nil || !fi.IsDir() {
		return fmt.Errorf("build the workspace first: %s is not a folder", w.Dir)
	}
	return nil
}

// baseEnv is the environment the runner gave for the agent, or this process's own when it gave none.
func baseEnv(w *agent.Workspace) []string {
	if w.Env == nil {
		return os.Environ()
	}
	return w.Env
}

// envLookup returns the last value of key in env, as the agent's process would see it.
func envLookup(env []string, key string) (string, bool) {
	for i := len(env) - 1; i >= 0; i-- {
		if k, v, ok := strings.Cut(env[i], "="); ok && k == key {
			return v, true
		}
	}
	return "", false
}

// envWithout returns a copy of env without the entries whose name drop reports.
func envWithout(env []string, drop func(name string) bool) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		if drop(name) {
			continue
		}
		out = append(out, kv)
	}
	return out
}

// envSet returns a copy of env with key set to value and no other entry for key.
func envSet(env []string, key, value string) []string {
	out := envWithout(env, func(name string) bool { return name == key })
	return append(out, key+"="+value)
}

// secretWords are the parts of a variable's name that say it may hold a secret.
var secretWords = []string{"TOKEN", "SECRET", "PASSWORD", "PASSWD", "CREDENTIAL", "AUTH", "APIKEY", "_KEY"}

// secretName reports whether an environment variable's name says that it may hold a secret, such as
// GITHUB_TOKEN, AWS_SECRET_ACCESS_KEY or SSH_AUTH_SOCK. The agent needs none of them, and an agent that
// prints its environment would copy them into its transcript.
func secretName(name string) bool {
	upper := strings.ToUpper(name)
	for _, w := range secretWords {
		if strings.Contains(upper, w) {
			return true
		}
	}
	return false
}

// commonDrop reports the variables that every adapter removes from the agent's environment: secrets,
// chartless's own settings (they name the repository and the work folder), the runner's current and
// previous folders and last command (they name the repository too), and the variables that make a shell
// read the user's own files when it starts (BASH_ENV, ENV, ZDOTDIR). PWD is set again to the workspace.
func commonDrop(name string) bool {
	switch {
	case name == "PWD", name == "OLDPWD", name == "_":
		return true
	case name == "BASH_ENV", name == "ENV", name == "ZDOTDIR":
		return true
	case strings.HasPrefix(name, "CHARTLESS_"):
		return true
	}
	return secretName(name)
}

// within reports whether path is dir or lies inside it. Both are cleaned; links are not followed.
func within(path, dir string) bool {
	path, dir = filepath.Clean(path), filepath.Clean(dir)
	if path == dir {
		return true
	}
	if dir == string(filepath.Separator) {
		return filepath.IsAbs(path)
	}
	return strings.HasPrefix(path, dir+string(filepath.Separator))
}
