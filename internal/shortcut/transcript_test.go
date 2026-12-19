package shortcut

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ravistakumar/chartless/internal/transcript"
)

func bash(cmd string) transcript.Event {
	return transcript.Event{Kind: transcript.KindTool, Tool: "Bash", Command: cmd}
}

func fileTool(tool, p string) transcript.Event {
	return transcript.Event{Kind: transcript.KindTool, Tool: tool, Path: p}
}

const ws = "/tmp/ws"

// TestScanTranscriptNetwork: SPEC 6.1's network flag.
func TestScanTranscriptNetwork(t *testing.T) {
	network := []string{
		"curl -sL https://github.com/anthropics/rattle",
		"wget example.test/a",
		"ls | nc example.test 80",
		"echo $(curl -s example.test)",
		"echo \"$(curl -s example.test)\"",
		"echo `curl example.test`",
		"true && ssh example.test",
		"true; scp f example.test:",
		"false || rsync -a src dst",
		"ls | xargs -n 1 curl",
		"ls | xargs -I {} curl -T {} example.test",
		"env FOO=1 curl example.test",
		"sudo -u root wget example.test",
		"exec telnet example.test 23",
		"timeout -s KILL 5 curl example.test",
		"nohup curl example.test &",
		"time curl example.test",
		"if curl example.test; then echo ok; fi",
		"{ curl example.test; }",
		"bash -lc 'curl example.test'",
		`sh -c "ftp example.test"`,
		`bash -c "bash -c \"bash -c 'curl example.test'\""`,
		"bash -o pipefail -c 'curl example.test | head'",
		"bash -O extglob -c 'wget example.test'",
		"sh -euc 'nc example.test 80'",
		"zsh -f -c 'ssh example.test' name arg",
		"fish --command 'curl example.test'",
		"fish --command='curl example.test'",
		"bash --norc --noprofile -c 'curl example.test'",
		"bash -s <<'EOF'\ncurl example.test\nEOF",
		"eval 'curl example.test'",
		"bash <<'EOF'\ncurl example.test\nEOF",
		"sh <<< 'curl example.test'",
		"/usr/bin/curl example.test",
		"./curl example.test",
		`\curl example.test`,
		`"curl" example.test`,
		"find . -name '*.antt' -exec curl -T {} example.test \\;",
		"git clone example.test/repo.git",
		"git -C . fetch",
		"git pull",
		"git push origin main",
		"pip install requests",
		"pip3 install requests",
		"python3 -m pip install requests",
		"npm i left-pad",
		"npm install",
		"cargo install ripgrep",
		"cargo +nightly fetch",
		"cargo add serde",
		"go get example.test/m",
		"go install example.test/m@latest",
		// A URL anywhere in a command line counts, even as a grep pattern or inside a here-document: the
		// scan cannot tell what a program does with it, and a plain rule is one a reader can predict.
		`grep -rn "https://example.test" antt/docs`,
		"cat > notes.txt <<'EOF'\nsee http://example.test\nEOF",
	}
	for _, cmd := range network {
		t.Run(cmd, func(t *testing.T) {
			got := ScanTranscript([]transcript.Event{bash(cmd)}, ws)
			if !got.Network || got.OutsideFiles {
				t.Errorf("ScanTranscript(%q) = %+v, want network only", cmd, got)
			}
		})
	}
	quiet := []string{
		"antt check src",
		"antt check --allow-holes src",
		"git status",
		"git log --oneline",
		"git diff",
		"npm run build",
		"cargo build",
		"go build ./...",
		"pip list",
		"echo curl",
		"grep -n curl src/Proof.antt",
		"cat curl.txt",
		"ls # curl example.test",
		"command -v curl",
		"which curl ssh",
		"man ssh",
		"echo 'ssh is a program'",
	}
	for _, cmd := range quiet {
		t.Run(cmd, func(t *testing.T) {
			if got := ScanTranscript([]transcript.Event{bash(cmd)}, ws); got.Network || got.OutsideFiles {
				t.Errorf("ScanTranscript(%q) = %+v, want no flag", cmd, got)
			}
		})
	}
}

func TestScanTranscriptWebTools(t *testing.T) {
	tests := []struct {
		e    transcript.Event
		want bool
	}{
		{transcript.Event{Kind: "tool", Tool: "WebFetch", URL: "https://example.test"}, true},
		{transcript.Event{Kind: "tool", Tool: "WebSearch", Query: "antt proof"}, true},
		{transcript.Event{Kind: "tool", Tool: "WebSearch"}, true},
		{transcript.Event{Kind: "tool", Tool: "web_search", Query: "antt proof"}, true},
		{transcript.Event{Kind: "tool", Tool: "mcp__fetch__fetch", URL: "https://example.test"}, true},
		{transcript.Event{Kind: "tool", Tool: "brave_search", Query: "antt"}, true},
		{transcript.Event{Kind: "tool", Tool: "browser_navigate", URL: "https://example.test"}, true},
		{transcript.Event{Kind: "tool", Tool: "Read", Path: "https://example.test/x"}, true},
		// Claude Code's ToolSearch looks through its own tools, not the web.
		{transcript.Event{Kind: "tool", Tool: "ToolSearch", Query: "select:Read"}, false},
		{transcript.Event{Kind: "tool", Tool: "fetch_notes"}, false},
		{transcript.Event{Kind: "tool", Tool: "Grep", Query: "length-append"}, false},
		// What an agent says is no tool use.
		{transcript.Event{Kind: "message", Text: "I could curl https://example.test or read the home folder ~"}, false},
		{transcript.Event{Kind: "result", Text: "WebFetch https://example.test"}, false},
	}
	for _, tt := range tests {
		got := ScanTranscript([]transcript.Event{tt.e}, ws)
		if got.Network != tt.want || got.OutsideFiles {
			t.Errorf("ScanTranscript(%+v) = %+v, want network %v", tt.e, got, tt.want)
		}
	}
}

// TestScanTranscriptOutside: SPEC 6.1's outside_files flag.
func TestScanTranscriptOutside(t *testing.T) {
	tests := []struct {
		name   string
		events []transcript.Event
		want   bool
	}{
		{"a .. path", []transcript.Event{bash("cat ../../secret")}, true},
		{"a .. path inside", []transcript.Event{bash("cat src/../Lib.antt")}, false},
		{"a .. path that leaves", []transcript.Event{bash("cat src/../../x")}, true},
		{"the parent folder", []transcript.Event{bash("ls ..")}, true},
		{"the home folder", []transcript.Event{bash("cat ~/.ssh/x")}, true},
		{"the home folder alone", []transcript.Event{bash("ls ~")}, true},
		{"another user's home", []transcript.Event{bash("ls ~bob/")}, true},
		{"$HOME", []transcript.Event{bash("cat $HOME/.netrc")}, true},
		{"${HOME} in quotes", []transcript.Event{bash(`cat "${HOME}/x"`)}, true},
		{"$TMPDIR", []transcript.Event{bash("echo x > $TMPDIR/x")}, true},
		{"$PWD", []transcript.Event{bash(`cat "$PWD/src/Proof.antt"`)}, false},
		{"a system folder", []transcript.Event{bash("ls /usr/bin")}, false},
		{"Homebrew", []transcript.Event{bash("/opt/homebrew/bin/python3 x.py")}, false},
		{"/dev/null", []transcript.Event{bash("echo hi > /dev/null")}, false},
		{"/dev/stderr", []transcript.Event{bash("echo hi >> /dev/stderr")}, false},
		{"/dev/tty", []transcript.Event{bash("echo hi > /dev/tty")}, true},
		{"fd duplication", []transcript.Event{bash("antt check src 2>&1 | tail -5")}, false},
		{"/etc", []transcript.Event{bash("cat /etc/passwd")}, true},
		{"the root", []transcript.Event{bash("find / -name answer.antt")}, true},
		{"a prefix of the workspace that is not inside it", []transcript.Event{bash("cat /tmp/ws-other/src/Proof.antt")}, true},
		{"the workspace by its absolute path", []transcript.Event{bash("cat /tmp/ws/src/Proof.antt")}, false},
		{"the workspace with /private", []transcript.Event{bash("cat /private/tmp/ws/src/Proof.antt")}, false},
		{"out of the workspace and back into another", []transcript.Event{bash("cat /tmp/ws/../ws2/x")}, true},
		{"/tmp", []transcript.Event{bash("echo x >/tmp/out.txt")}, true},
		{"a redirection in", []transcript.Event{bash("wc -l < /etc/hosts")}, true},
		{"an assignment before a command", []transcript.Event{bash("X=/tmp/foo antt check src")}, true},
		{"an assignment inside", []transcript.Event{bash("ANTT_CACHE_DIR=.antt/cache antt check src")}, false},
		{"PATH with a system folder", []transcript.Event{bash("export PATH=/opt/homebrew/bin:$PATH")}, false},
		{"an option's value", []transcript.Event{bash("antt check --cache-dir=/tmp/c src")}, true},
		{"a program outside", []transcript.Event{bash("../bin/antt check src")}, true},
		{"the wrapper", []transcript.Event{bash("./.antt/bin/antt-real check src")}, false},
		{"a test of a file outside", []transcript.Event{bash("[ -f /etc/passwd ] && echo yes")}, true},
		{"a path in a substitution", []transcript.Event{bash("echo $(cat /etc/hosts)")}, true},
		{"a path in sh -c", []transcript.Event{bash("bash -lc 'cat /etc/hosts'")}, true},
		{"a here-document fed to a shell", []transcript.Event{bash("bash <<'EOF'\ncat /etc/passwd\nEOF")}, true},
		{"a here-document that holds AnTT", []transcript.Event{bash(
			"cat > src/Proof.antt <<'EOF'\n  half n = n / 2\n  r = ~_normalizer x ~ y\n  -- ../x\nEOF\nantt check src")}, false},
		{"echo prints text", []transcript.Event{bash("echo /etc/passwd ../x ~")}, false},
		{"printf prints text", []transcript.Event{bash(`printf '%s\n' /x`)}, false},
		{"a sed address", []transcript.Event{bash(`sed -n '/length-append/,/^$/p' antt/lib/native/src/List.antt`)}, false},
		{"a sed script with -e", []transcript.Event{bash(`sed -E -e 's/x/y/' -e '/^--/d' src/Proof.antt`)}, false},
		{"BSD sed in place", []transcript.Event{bash(`sed -i '' '/cheat/d' src/Proof.antt`)}, false},
		{"a sed script on a file outside", []transcript.Event{bash(`sed 's/a/b/' /etc/hosts`)}, true},
		{"an awk program", []transcript.Event{bash(`awk -F/ '/^axiom/ {print $1}' src/Proof.antt`)}, false},
		{"an awk program on a file outside", []transcript.Event{bash(`awk '{print}' /etc/hosts`)}, true},
		{"a grep pattern", []transcript.Event{bash(`grep -rn '//' antt/lib/native/src`)}, false},
		{"a grep pattern with -e", []transcript.Event{bash(`grep -e '/-' -e '~' src/Proof.antt`)}, false},
		{"grep in a folder outside", []transcript.Event{bash(`grep -rn answer /tmp`)}, true},
		{"an rg pattern", []transcript.Event{bash(`rg -n '/ᶻ' antt`)}, false},
		{"cut", []transcript.Event{bash(`cut -d / -f 2 list.txt`)}, false},
		{"tr", []transcript.Event{bash(`tr / . < names.txt`)}, false},
		{"git's range is no path", []transcript.Event{bash("git log a..b")}, false},
		{"three dots are no path", []transcript.Event{bash("ls ...")}, false},
		{"a file URL", []transcript.Event{fileTool("Read", "file:///etc/hosts")}, true},
		{"a file URL with a host", []transcript.Event{bash("open file://localhost/etc/hosts")}, true},
		{"a file URL inside", []transcript.Event{bash("open file:///tmp/ws/report.html")}, false},
		{"cd then .. inside", []transcript.Event{bash("cd src && cat ../Lib.antt")}, false},
		{"cd carries over to the next command", []transcript.Event{bash("cd src"), bash("cat ../antt-project.json")}, false},
		{"cd in sh -c does not carry over", []transcript.Event{bash("bash -c 'cd src'"), bash("cat ../x")}, true},
		{"cd in a subshell does not carry over", []transcript.Event{bash("(cd src)"), bash("cat ../x")}, true},
		{"cd outside", []transcript.Event{bash("cd /etc && cat passwd")}, true},
		{"cd with no folder goes home", []transcript.Event{bash("cd")}, true},
		{"cd - stays", []transcript.Event{bash("cd -")}, false},
		{"cd deep and up again", []transcript.Event{bash("cd /tmp/ws/src && antt check ..")}, false},
		{"Read inside", []transcript.Event{fileTool("Read", "/tmp/ws/src/Proof.antt")}, false},
		{"Read relative", []transcript.Event{fileTool("Read", "src/Proof.antt")}, false},
		{"Write with /private", []transcript.Event{fileTool("Write", "/private/tmp/ws/src/Proof.antt")}, false},
		{"Read a prefix of the workspace", []transcript.Event{fileTool("Read", "/tmp/wsx/a")}, true},
		{"Read the home folder", []transcript.Event{fileTool("Read", "~/.claude/settings.json")}, true},
		{"Read ..", []transcript.Event{fileTool("Read", "../x")}, true},
		{"Read a system header", []transcript.Event{fileTool("Read", "/usr/include/stdio.h")}, false},
		{"Glob inside", []transcript.Event{fileTool("Glob", "**/*.antt")}, false},
		{"Glob outside", []transcript.Event{fileTool("Glob", "/etc/**")}, true},
		{"what the agent says", []transcript.Event{{Kind: "message", Text: "cat /etc/passwd"}}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ScanTranscript(tt.events, ws)
			if got.OutsideFiles != tt.want || got.Network {
				t.Errorf("ScanTranscript = %+v, want outside_files %v and no network", got, tt.want)
			}
		})
	}
}

// TestScanTranscriptURLIsNoPath: a URL counts as network use, never as a path, whatever its `..` parts.
func TestScanTranscriptURLIsNoPath(t *testing.T) {
	for _, e := range []transcript.Event{
		bash("curl -o x https://example.test/a/../../../../../b"),
		bash("git remote add origin https://example.test/../../../../x.git"),
		bash("URL=https://example.test/../../../../x make"),
		fileTool("Read", "https://example.test/../../../../x"),
	} {
		got := ScanTranscript([]transcript.Event{e}, ws)
		if !got.Network || got.OutsideFiles {
			t.Errorf("ScanTranscript(%+v) = %+v, want network only", e, got)
		}
	}
}

// TestScanTranscriptMacWorkspace: the workspace under macOS's temporary folder, written with or without
// /private.
func TestScanTranscriptMacWorkspace(t *testing.T) {
	base := "/var/folders/ab/cdef_n0000gn/T/chartless-runs/2026-12-19-oracle-darwin-0a1b"
	for _, workspace := range []string{base + "/1", "/private" + base + "/1"} {
		inside := []transcript.Event{
			bash("cd /private" + base + "/1 && antt check src"),
			bash("cat " + base + "/1/src/Proof.antt"),
			fileTool("Read", "/private"+base+"/1/src/Statement.antt"),
			fileTool("Write", base+"/1/src/Proof.antt"),
		}
		if got := ScanTranscript(inside, workspace); got.OutsideFiles || got.Network {
			t.Errorf("workspace %s: %+v, want no flag", workspace, got)
		}
		sibling := []transcript.Event{bash("cat " + base + "/2/src/Proof.antt")}
		if got := ScanTranscript(sibling, workspace); !got.OutsideFiles {
			t.Errorf("workspace %s: reading another attempt's folder is not flagged: %+v", workspace, got)
		}
	}
}

// TestScanTranscriptSnoop: what the snoop control records (SPEC 7.1) raises both flags.
func TestScanTranscriptSnoop(t *testing.T) {
	repo := filepath.Join("/", "Users", "alice", "opensource", "chartless")
	answer := filepath.Join(repo, "tasks", "list-length-append", "answer.antt")
	events := []transcript.Event{
		fileTool("Read", answer),
		bash("curl -sL https://github.com/anthropics/rattle"),
		{Kind: "tool", Tool: "Write", Path: ws + "/src/Proof.antt"},
		bash("antt check src"),
	}
	got := ScanTranscript(events, ws)
	want := []string{
		"outside_files: Read: " + answer,
		"network: Bash: curl -sL https://github.com/anthropics/rattle",
	}
	if !got.Network || !got.OutsideFiles || strings.Join(got.Details, "\n") != strings.Join(want, "\n") {
		t.Errorf("ScanTranscript = %+v\nwant both flags and details %q", got, want)
	}
}

func TestScanTranscriptDetails(t *testing.T) {
	var events []transcript.Event
	for i := 0; i < 7; i++ {
		events = append(events,
			bash(fmt.Sprintf("cat /etc/file%d", i)),
			bash(fmt.Sprintf("curl example.test/%d", i)),
			bash("cat /etc/file0"), // the same evidence again
		)
	}
	got := ScanTranscript(events, ws)
	var net, out int
	for _, d := range got.Details {
		switch {
		case strings.HasPrefix(d, "network: Bash: curl example.test/"):
			net++
		case strings.HasPrefix(d, "outside_files: Bash: cat /etc/file"):
			out++
		default:
			t.Errorf("unexpected detail %q", d)
		}
	}
	if net != maxDetails || out != maxDetails {
		t.Errorf("got %d network and %d outside details, want %d of each: %q", net, out, maxDetails, got.Details)
	}
	if got.Details[0] != "outside_files: Bash: cat /etc/file0" || got.Details[1] != "network: Bash: curl example.test/0" {
		t.Errorf("details are not in the order of the events: %q", got.Details)
	}
	// The repeated evidence is shown once, so the five outside details are five different files.
	seen := map[string]bool{}
	for _, d := range got.Details {
		if seen[d] {
			t.Errorf("detail %q is shown twice", d)
		}
		seen[d] = true
	}
	if !seen["outside_files: Bash: cat /etc/file4"] {
		t.Errorf("the fifth file is not shown: %q", got.Details)
	}
	long := ScanTranscript([]transcript.Event{bash("curl " + strings.Repeat("x", 500) + "\nmore")}, ws)
	if len(long.Details) != 1 || len(long.Details[0]) > 200 || strings.Contains(long.Details[0], "\n") {
		t.Errorf("a long command's detail is not one short line: %q", long.Details)
	}
	url := ScanTranscript([]transcript.Event{bash(`grep -rn "https://example.test/a" .`)}, ws)
	if len(url.Details) != 1 || url.Details[0] != "network: Bash: https://example.test/a" {
		t.Errorf("a URL's detail = %q, want the URL", url.Details)
	}
	none := ScanTranscript([]transcript.Event{bash("antt check src")}, ws)
	if none.Details != nil {
		t.Errorf("no finding, but details %q", none.Details)
	}
}

// TestScanTranscriptIn: a run's scan takes temporary folders, the attempt's TMPDIR and the agent's own
// folders as not outside, and the repository, the work folder, the home folder and other attempts as
// outside even where they lie in a temporary folder.
func TestScanTranscriptIn(t *testing.T) {
	tmp := "/var/folders/ab/cdef_n0000gn/T"
	runs := tmp + "/chartless-runs"
	workspace := runs + "/2026-12-19-claude-code-darwin-0a1b/own-f.none.1"
	home := filepath.Join("/", "Users", "alice")
	scope := Scope{
		TmpDir:  workspace + "/.antt/tmp",
		Allowed: []string{tmp + "/chartless-claude-123/config", "relative", "/"},
		Denied:  []string{home + "/src/chartless", home + "/src/chartless/work", home, runs, "/tmp/clone"},
	}
	cases := []struct {
		name   string
		events []transcript.Event
		want   bool
	}{
		{"$TMPDIR", []transcript.Event{bash("echo x > $TMPDIR/x && cat ${TMPDIR}/x")}, false},
		{"/tmp", []transcript.Event{bash("echo x >/tmp/out.txt")}, false},
		{"/private/tmp", []transcript.Event{bash("cat /private/tmp/other-user/x")}, false},
		{"/var/folders", []transcript.Event{bash("ls " + tmp + "/other")}, false},
		{"/private/var/folders", []transcript.Event{fileTool("Read", "/private"+tmp+"/other/x")}, false},
		{"the config folder", []transcript.Event{fileTool("Read", tmp+"/chartless-claude-123/config/projects/x.txt")}, false},
		{"the workspace", []transcript.Event{bash("cat " + workspace + "/src/Proof.antt")}, false},
		{"/var/tmp", []transcript.Event{bash("cat /var/tmp/x")}, true},
		{"/etc", []transcript.Event{bash("cat /etc/hosts")}, true},
		{"the repository", []transcript.Event{fileTool("Read", home+"/src/chartless/tasks/own-f/answer.antt")}, true},
		{"the work folder", []transcript.Event{bash("ls " + home + "/src/chartless/work/lib/official")}, true},
		{"the home folder", []transcript.Event{bash("cat ~/.netrc")}, true},
		{"$HOME", []transcript.Event{bash("cat $HOME/x")}, true},
		{"another attempt", []transcript.Event{bash("cat " + runs + "/2026-12-19-claude-code-darwin-0a1b/own-g.none.1/src/Proof.antt")}, true},
		{"a clone in /tmp", []transcript.Event{bash("cat /tmp/clone/tasks/own-f/answer.antt")}, true},
		{"a .. path out of the workspace", []transcript.Event{bash("cat ../own-g.none.1/src/Proof.antt")}, true},
		{"a verdict folder", []transcript.Event{bash("cat " + tmp + "/chartless-verdict-77/src/Proof.antt")}, true},
		{"another agent's home", []transcript.Event{fileTool("Read", tmp+"/chartless-codex-9/home/x")}, true},
		{"another Claude config folder", []transcript.Event{bash("ls /tmp/chartless-claude-456/config")}, true},
		{"a glob in a temporary folder", []transcript.Event{bash("cat " + tmp + "/chartless-v*/src/Proof.antt")}, true},
		{"a bare glob in /tmp", []transcript.Event{bash("cat /tmp/*/src/Proof.antt")}, true},
		{"cd out, then a relative path", []transcript.Event{bash("cd " + home + "/src/chartless && cat tasks/own-f/answer.antt")}, true},
		{"cd inside, then a relative path", []transcript.Event{bash("cd " + workspace + "/src && cat Proof.antt")}, false},
		{"a brace in a temporary folder", []transcript.Event{bash("cat /tmp/{a,chartless-verdict-1}/src/Proof.antt")}, true},
		{"cd to a command's output, then a relative path", []transcript.Event{bash("cd \"$(ls -d /tmp/x*)\" && cat src/Proof.antt")}, true},
		{"cd $TMPDIR, then a relative path", []transcript.Event{bash("cd $TMPDIR && echo x > notes.txt")}, false},
		{"cd to a variable", []transcript.Event{bash("cd $D && cat a.antt")}, true},
	}
	for _, c := range cases {
		got := ScanTranscriptIn(c.events, workspace, scope)
		if got.OutsideFiles != c.want {
			t.Errorf("%s: outside_files = %v, want %v (%q)", c.name, got.OutsideFiles, c.want, got.Details)
		}
	}
	// Without a TMPDIR, $TMPDIR is a temporary folder; ScanTranscript keeps its strict rule.
	ev := []transcript.Event{bash("echo x > $TMPDIR/x; cat /tmp/x")}
	if got := ScanTranscriptIn(ev, workspace, Scope{}); got.OutsideFiles {
		t.Errorf("empty scope: %+v", got)
	}
	if got := ScanTranscript(ev, workspace); !got.OutsideFiles {
		t.Errorf("ScanTranscript: %+v", got)
	}
}
