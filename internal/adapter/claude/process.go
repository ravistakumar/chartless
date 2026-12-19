// This file is shared: internal/adapter/claude and internal/adapter/codex hold identical copies, but for
// the package line. TestSharedFiles in the claude package checks it. Change both.

package claude

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/ravistakumar/chartless/internal/transcript"
)

const (
	defaultGrace   = 10 * time.Second // from the interrupt at the time limit to the kill
	defaultDrain   = 3 * time.Second  // how long to wait for the last output once the agent has ended
	versionTimeout = 30 * time.Second // for `--version`
	rawLimit       = 64 << 20         // the most bytes of the agent's output kept in Outcome.Raw
	stderrKeep     = 64 << 10         // the most bytes of the agent's error output kept
)

// procSpec says how to run the agent's process.
type procSpec struct {
	path     string        // absolute path of the executable
	args     []string      // arguments, without the program's name
	dir      string        // the working folder
	env      []string      // the whole environment
	stdin    string        // a file to give as standard input; "" for none (the null device)
	timeout  time.Duration // 0 for no time limit
	grace    time.Duration // 0 for defaultGrace
	drain    time.Duration // 0 for defaultDrain
	rawLimit int           // 0 for rawLimit

	// onLine is called for each line of standard output, in order, from one goroutine, with the line
	// (without its line end) and the seconds since the process started.
	onLine func(t float64, line []byte)
}

// procResult is what runProcess saw.
type procResult struct {
	exitCode int     // -1 when a signal ended the process
	timedOut bool    // the time limit passed or the context ended
	seconds  float64 // from the start to the end of the output
	raw      []byte  // standard output, whole lines, up to the limit
	rawCut   bool    // lines were left out of raw
	stderr   []byte  // the end of the error output
}

// runProcess runs the agent in its own process group and reads its output. At the time limit, or when
// ctx ends, it interrupts the group, waits the grace period, then kills the group. Once the agent has
// ended it kills whatever is left of the group, so that nothing the agent started keeps running.
// It returns an error only when the process cannot start.
func runProcess(ctx context.Context, s procSpec) (*procResult, error) {
	grace, drain, limit := s.grace, s.drain, s.rawLimit
	if grace <= 0 {
		grace = defaultGrace
	}
	if drain <= 0 {
		drain = defaultDrain
	}
	if limit <= 0 {
		limit = rawLimit
	}

	cmd := exec.Command(s.path, s.args...)
	cmd.Dir = s.dir
	cmd.Env = s.env
	ownGroup(cmd)
	if s.stdin != "" {
		f, err := os.Open(s.stdin)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		cmd.Stdin = f
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		outR.Close()
		outW.Close()
		return nil, err
	}
	cmd.Stdout = outW
	cmd.Stderr = errW

	start := time.Now()
	if err := cmd.Start(); err != nil {
		outR.Close()
		outW.Close()
		errR.Close()
		errW.Close()
		return nil, err
	}
	// The child holds its own copies of the write ends: close ours, so that the reads end when it does.
	outW.Close()
	errW.Close()

	res := &procResult{}
	var stderr []byte
	var readers sync.WaitGroup
	readers.Add(2)
	go func() {
		defer readers.Done()
		br := bufio.NewReaderSize(outR, 64<<10)
		for {
			line, err := br.ReadBytes('\n')
			if len(line) > 0 {
				if !res.rawCut && len(res.raw)+len(line) <= limit {
					res.raw = append(res.raw, line...)
				} else {
					res.rawCut = true
				}
				if s.onLine != nil {
					s.onLine(seconds(time.Since(start)), bytes.TrimRight(line, "\r\n"))
				}
			}
			if err != nil {
				return
			}
		}
	}()
	go func() {
		defer readers.Done()
		stderr = readTail(errR, stderrKeep)
	}()

	waited := make(chan struct{})
	go func() {
		_ = cmd.Wait() // the exit status is read from cmd.ProcessState below
		close(waited)
	}()

	var limitC <-chan time.Time
	if s.timeout > 0 {
		timer := time.NewTimer(s.timeout)
		defer timer.Stop()
		limitC = timer.C
	}
	select {
	case <-waited:
	case <-limitC:
		res.timedOut = true
	case <-ctx.Done():
		res.timedOut = true
	}
	if res.timedOut {
		interruptGroup(cmd)
		select {
		case <-waited:
		case <-time.After(grace):
			killGroup(cmd)
			<-waited
		}
	}
	// Whatever the agent left running in its group ends with it.
	killGroup(cmd)

	done := make(chan struct{})
	go func() {
		readers.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(drain):
		// A process outside the group still holds the output open: stop reading.
		outR.Close()
		errR.Close()
		<-done
	}
	outR.Close()
	errR.Close()

	res.seconds = seconds(time.Since(start))
	res.exitCode = cmd.ProcessState.ExitCode()
	res.stderr = stderr
	return res, nil
}

// readTail reads r to its end and returns the last limit bytes.
func readTail(r io.Reader, limit int) []byte {
	var keep []byte
	buf := make([]byte, 32<<10)
	for {
		n, err := r.Read(buf)
		keep = append(keep, buf[:n]...)
		if len(keep) > limit {
			keep = append([]byte(nil), keep[len(keep)-limit:]...)
		}
		if err != nil {
			return keep
		}
	}
}

// seconds returns d in seconds, rounded to the millisecond.
func seconds(d time.Duration) float64 {
	return math.Round(d.Seconds()*1000) / 1000
}

// procEvents are the events the adapter adds from what it saw of the process itself.
func procEvents(r *procResult) []transcript.Event {
	var evs []transcript.Event
	if r.rawCut {
		evs = append(evs, transcript.Event{T: r.seconds, Kind: transcript.KindError,
			Text: "the agent's output passed the size limit: later lines are left out of the raw output"})
	}
	if r.timedOut {
		evs = append(evs, transcript.Event{T: r.seconds, Kind: transcript.KindError,
			Text: "the attempt reached its time limit or was cancelled: the agent was interrupted"})
	}
	if text := strings.TrimSpace(string(r.stderr)); text != "" && (r.exitCode != 0 || r.timedOut) {
		const prefix = "the agent's error output: "
		evs = append(evs, transcript.Event{T: r.seconds, Kind: transcript.KindError,
			Text: prefix + cutTextEnd(text, transcript.MaxText-len(prefix))})
	}
	return evs
}

// finishEvents returns copies of evs with every secret removed from every text field, and message text
// cut to transcript.MaxText bytes.
func finishEvents(evs []transcript.Event, red *redactor) []transcript.Event {
	out := make([]transcript.Event, len(evs))
	for i, ev := range evs {
		ev.Tool = red.string(ev.Tool)
		ev.Command = red.string(ev.Command)
		ev.Path = red.string(ev.Path)
		ev.URL = red.string(ev.URL)
		ev.Query = red.string(ev.Query)
		ev.Text = cutText(red.string(ev.Text), transcript.MaxText)
		out[i] = ev
	}
	return out
}

// cutText returns the first n bytes of s or fewer, ending at a character boundary.
func cutText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// cutTextEnd returns the last n bytes of s or fewer, starting at a character boundary.
func cutTextEnd(s string, n int) string {
	if len(s) <= n {
		return s
	}
	i := len(s) - n
	for i < len(s) && !utf8.RuneStart(s[i]) {
		i++
	}
	return s[i:]
}

// lookPath finds the agent's executable. A name with a slash is used as given, made absolute. Any other
// name is looked up in the PATH of env, skipping relative entries and folders inside skip (the workspace:
// nothing there may stand in for the agent).
func lookPath(name string, env []string, skip string) (string, error) {
	if strings.Contains(name, "/") {
		abs, err := filepath.Abs(name)
		if err != nil {
			return "", err
		}
		if !executable(abs) {
			return "", fmt.Errorf("%s is not an executable file", abs)
		}
		return abs, nil
	}
	path, _ := envLookup(env, "PATH")
	for _, dir := range filepath.SplitList(path) {
		if !filepath.IsAbs(dir) || (skip != "" && within(dir, skip)) {
			continue
		}
		if p := filepath.Join(dir, name); executable(p) {
			return p, nil
		}
	}
	return "", fmt.Errorf("%s is not on PATH", name)
}

// executable reports whether p is a regular file that someone may run.
func executable(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular() && fi.Mode().Perm()&0o111 != 0
}

// versionPattern matches a version number such as 2.1.305 or 0.143.0-alpha.2.
var versionPattern = regexp.MustCompile(`\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?`)

// toolVersion runs `path --version` in dir and returns the first version number it prints.
func toolVersion(ctx context.Context, path string, env []string, dir string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, versionTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "--version")
	cmd.Env = env
	cmd.Dir = dir
	ownGroup(cmd)
	cmd.Cancel = func() error {
		killGroup(cmd)
		return nil
	}
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("%s --version failed: %w", path, err)
	}
	v := versionPattern.FindString(string(out))
	if v == "" {
		return "", fmt.Errorf("%s --version printed no version number", path)
	}
	return v, nil
}

// compareVersions compares the numbers major.minor.patch of two versions; anything after them is
// ignored. It returns -1, 0 or 1.
func compareVersions(a, b string) int {
	pa, pb := versionParts(a), versionParts(b)
	for i := range pa {
		switch {
		case pa[i] < pb[i]:
			return -1
		case pa[i] > pb[i]:
			return 1
		}
	}
	return 0
}

// versionParts returns the first three numbers of a version; missing or unreadable parts are 0.
func versionParts(v string) [3]int {
	var p [3]int
	core, _, _ := strings.Cut(v, "-")
	for i, s := range strings.SplitN(core, ".", 3) {
		n, err := strconv.Atoi(s)
		if err == nil {
			p[i] = n
		}
	}
	return p
}
