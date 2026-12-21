package transcript

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

// Private-looking paths, names and addresses are built at run time, so that no repository file holds
// one (G4).
var (
	usersDir = filepath.Join("/", "Users")               // the macOS folder of home folders
	home     = filepath.Join(usersDir, "alice")          // the configured home
	email    = "alice.b+chartless" + "@" + "example.com" // an address to remove
	tmpDir   = "/var/folders/ab/cdef_n0000gn/T"          // the configured $TMPDIR
)

func esc(s string) string { return strings.ReplaceAll(s, "/", `\/`) }

func macConfig() CleanConfig {
	return CleanConfig{
		// The runner may name the workspace with /private while the agent writes it without.
		Workspace: "/private" + tmpDir + "/chartless-runs/r1/1",
		Repo:      home + "/opensource/chartless",
		Work:      home + "/opensource/chartless/work",
		TmpDir:    tmpDir + "/", // a trailing slash, as macOS sets $TMPDIR
		Home:      home,
		User:      "alice",
	}
}

func TestCleanerString(t *testing.T) {
	c := NewCleaner(macConfig())
	tests := []struct{ in, want string }{
		// configured folders, the longest first: the workspace is inside $TMPDIR, $WORK inside $REPO
		{tmpDir + "/chartless-runs/r1/1/src/Proof.antt", "$TASK/src/Proof.antt"},
		{"/private" + tmpDir + "/chartless-runs/r1/1/src", "$TASK/src"},
		{"cd " + tmpDir + "/chartless-runs/r1/1 && antt check src", "cd $TASK && antt check src"},
		{tmpDir + "/chartless-runs/r1/1", "$TASK"},
		{tmpDir + "/chartless-runs/r1/1/", "$TASK/"},
		{tmpDir + "/chartless-runs/r1/10/src", "$TMP/chartless-runs/r1/10/src"},
		{tmpDir + "/go-build123/b001", "$TMP/go-build123/b001"},
		{"/private" + tmpDir + "/x", "$TMP/x"},
		{home + "/opensource/chartless/tasks/list-length-append/answer.antt", "$REPO/tasks/list-length-append/answer.antt"},
		{home + "/opensource/chartless/work/bin/antt check", "$WORK/bin/antt check"},
		{home + "/opensource/chartless-old/x", "~/opensource/chartless-old/x"},
		{home + "/.claude/settings.json", "~/.claude/settings.json"},
		{home, "~"},
		{"in " + home + ".", "in ~."},
		{"--cache-dir=" + home + "/c", "--cache-dir=~/c"},
		{"PATH=/usr/bin:" + home + "/bin", "PATH=/usr/bin:~/bin"},
		{"(" + home + ")", "(~)"},
		{"'" + home + "/x'", "'~/x'"},
		// the Users folder and a name go wherever they stand, even inside a longer path
		{"src" + home + "/x", "src~/x"},
		// JSON-escaped
		{`{"path":"` + esc(tmpDir+"/chartless-runs/r1/1/src/Proof.antt") + `"}`, `{"path":"$TASK\/src\/Proof.antt"}`},
		{`"` + esc(home+"/.ssh/id") + `"`, `"~\/.ssh\/id"`},
		{`"` + esc("/private"+tmpDir) + `"`, `"$TMP"`},
		// other temporary folders
		{"/var/folders/xy/zw_n0000gp/T/a", "$TMP/a"},
		{"/private/var/folders/xy/zw_n0000gp/T/", "$TMP/"},
		{"/var/folders/xy/zw_n0000gp/C/com.example", "$TMP/C/com.example"},
		{"/var/folders/xy/zw_n0000gp", "$TMP"},
		{esc("/var/folders/xy/zw_n0000gp/T/a"), `$TMP\/a`},
		{"/tmp/x", "$TMP/x"},
		{"/private/tmp/x", "$TMP/x"},
		{"/tmp", "$TMP"},
		{"/tmpfile /tmp-x", "/tmpfile /tmp-x"},
		{"/var/foldersx/a/b", "/var/foldersx/a/b"},
		// other homes
		{filepath.Join(usersDir, "bob", ".netrc"), "~/.netrc"},
		{filepath.Join("/System/Volumes/Data", usersDir, "bob", "x"), "/System/Volumes/Data~/x"},
		{"ls " + usersDir + "/", "ls ~/../"},
		{"ls " + usersDir, "ls " + usersDir},
		{esc(filepath.Join(usersDir, "bob", "x")), `~\/x`},
		{"/home/carol/x", "~/x"},
		{"/home/carol", "~"},
		{"ls /home/", "ls ~/../"},
		{"src/home/carol", "src/home/carol"},
		// email addresses
		{"mail " + email + ".", "mail <email>."},
		{`{"email":"` + email + `"}`, `{"email":"<email>"}`},
		{"Bob <bob" + "@" + "mail.example.org>", "Bob <<email>>"},
		{"a@b", "a@b"},
		{"@user", "@user"},
		{"x = PropResizing." + "@where.by", "x = PropResizing." + "@where.by"}, // an AnTT name, not an address
		{"first.last" + "@" + "example.co.uk", "<email>"},
		// the login name, as a word
		{"user alice ran", "user $USER ran"},
		{"alice", "$USER"},
		{"alice-x alice.y alice:", "$USER-x $USER.y $USER:"},
		{"malice alice_x xalice Alice", "malice alice_x xalice Alice"},
		{"/opt/alice/bin", "/opt/$USER/bin"},
		// nothing private
		{"antt check src", "antt check src"},
		{"", ""},
		{"/usr/bin/env", "/usr/bin/env"},
	}
	for _, tt := range tests {
		if got := c.String(tt.in); got != tt.want {
			t.Errorf("String(%q)\n got %q\nwant %q", tt.in, got, tt.want)
		}
	}
}

func TestCleanerPathEnds(t *testing.T) {
	c := NewCleaner(CleanConfig{Workspace: "/tmp/ws/"})
	tests := []struct{ in, want string }{
		{"/tmp/ws", "$TASK"},
		{"/tmp/ws/src", "$TASK/src"},
		{"/private/tmp/ws/src", "$TASK/src"},
		{"/tmp/ws-other/src", "$TMP/ws-other/src"},
		{"/tmp/wsx", "$TMP/wsx"},
		{"/tmp/ws.", "$TASK."},
		{"/tmp/ws.d/x", "$TMP/ws.d/x"},
		{"x/tmp/ws", "x/tmp/ws"},
		{"cat /tmp/ws/a /tmp/ws2/b", "cat $TASK/a $TMP/ws2/b"},
	}
	for _, tt := range tests {
		if got := c.String(tt.in); got != tt.want {
			t.Errorf("String(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestCleanerSkipsUnsafeConfig(t *testing.T) {
	c := NewCleaner(CleanConfig{Workspace: "/", Repo: ".", Work: "work", TmpDir: "", Home: "//"})
	in := "cd / && ls work ./src"
	if got := c.String(in); got != in {
		t.Errorf("String(%q) = %q, want it unchanged", in, got)
	}
}

func TestNilCleaner(t *testing.T) {
	var c *Cleaner
	in := "cat " + filepath.Join(usersDir, "bob", "x") + " /tmp/y " + email
	want := "cat ~/x $TMP/y <email>"
	if got := c.String(in); got != want {
		t.Errorf("String(%q) = %q, want %q", in, got, want)
	}
	if got := string(c.Bytes([]byte(in))); got != want {
		t.Errorf("Bytes = %q, want %q", got, want)
	}
	if got := (&Cleaner{}).String(in); got != want {
		t.Errorf("zero Cleaner: String = %q, want %q", got, want)
	}
}

// TestCleanerSecrets: a secret value, such as an agent's sign-in token, is replaced wherever it stands, also
// inside a word, a path and JSON; a value too short to be a secret is left alone.
func TestCleanerSecrets(t *testing.T) {
	const secret = "test-token-0123456789"
	cfg := macConfig()
	cfg.Secrets = []string{"", "short", secret, secret + "-and-more"}
	c := NewCleaner(cfg)
	tests := []struct{ in, want string }{
		{"export T=" + secret, "export T=" + Redacted},
		{"x" + secret + "y and " + secret, "x" + Redacted + "y and " + Redacted},
		// the longest secret first, so that none is left in part
		{secret + "-and-more", Redacted},
		{home + "/" + secret + "/f", "~/" + Redacted + "/f"},
		{`{"text":"` + secret + `"}`, `{"text":"` + Redacted + `"}`},
		{"a short word stays", "a short word stays"},
	}
	for _, tt := range tests {
		if got := c.String(tt.in); got != tt.want {
			t.Errorf("String(%q)\n got %q\nwant %q", tt.in, got, tt.want)
		}
	}
	if got := string(c.Bytes([]byte("-- " + secret + "\n"))); got != "-- "+Redacted+"\n" {
		t.Errorf("Bytes: %q", got)
	}
	evs := c.Events([]Event{{Kind: KindTool, Tool: "Bash", Command: "echo " + secret, Text: secret}})
	if evs[0].Command != "echo "+Redacted || evs[0].Text != Redacted {
		t.Errorf("Events: %+v", evs[0])
	}
	// With no secret configured the same text stays as it is.
	if got := NewCleaner(macConfig()).String("echo " + secret); got != "echo "+secret {
		t.Errorf("no secret configured: %q", got)
	}
}

// Text is sometimes cut before it reaches the cleaner: a long name in a shortcut's details, the end of an
// agent's error output, a checker's note. A cut through a secret leaves its start or its end, and the
// whole value is then nowhere to be found.
func TestCleanerSecretPieces(t *testing.T) {
	const secret = "test-token-0123456789-abcdefghijklmnopqrstuvwxyz-ABCDEFGHIJ" // 59 bytes
	n := len(secret)
	c := NewCleaner(CleanConfig{Secrets: []string{secret}})
	tests := []struct{ name, in, want string }{
		{"the whole value", "a " + secret + " b", "a " + Redacted + " b"},
		{"its start, cut", "line 1: axiom " + secret[:40] + "…", "line 1: axiom " + Redacted + "…"},
		{"its start, at the end of the text", "axiom " + secret[:SecretPiece], "axiom " + Redacted},
		{"its start, then other text", secret[:25] + "XYZ", Redacted + "XYZ"},
		{"a start one byte too short stays", "axiom " + secret[:SecretPiece-1] + "…", "axiom " + secret[:SecretPiece-1] + "…"},
		{"its end, cut", "the agent's error output: " + secret[n-40:] + " rest", "the agent's error output: " + Redacted + " rest"},
		{"its end, at the start of the text", secret[n-SecretPiece:] + " rest", Redacted + " rest"},
		{"its end, after other text", "XYZ" + secret[n-25:], "XYZ" + Redacted},
		{"an end one byte too short stays", secret[n-SecretPiece+1:] + " rest", secret[n-SecretPiece+1:] + " rest"},
		{"a start and an end", secret[:25] + "… and …" + secret[n-25:], Redacted + "… and …" + Redacted},
		{"a start right before an end", secret[:30] + secret[n-30:], Redacted + Redacted},
		{"two starts", secret[:22] + "|" + secret[:40], Redacted + "|" + Redacted},
		{"two ends", secret[n-22:] + "|" + secret[n-40:], Redacted + "|" + Redacted},
		{"a start, the whole value, an end", secret[:21] + " " + secret + " " + secret[n-21:], Redacted + " " + Redacted + " " + Redacted},
		{"a piece from the middle stays", secret[10:40], secret[10:40]},
	}
	for _, tt := range tests {
		if got := c.String(tt.in); got != tt.want {
			t.Errorf("%s: String(%q)\n got %q\nwant %q", tt.name, tt.in, got, tt.want)
		}
	}
	// A value under two pieces long is replaced whole or not at all.
	const short = "test-token-0123456789-abcdefghijklmnop" // 38 bytes
	cs := NewCleaner(CleanConfig{Secrets: []string{short}})
	for _, in := range []string{short[:30] + "…", "…" + short[len(short)-30:]} {
		if got := cs.String(in); got != in {
			t.Errorf("a short secret's piece: String(%q) = %q, want it unchanged", in, got)
		}
	}
	if got := cs.String("x " + short); got != "x "+Redacted {
		t.Errorf("a short secret, whole: %q", got)
	}
}

func TestCleanerBytes(t *testing.T) {
	c := NewCleaner(macConfig())
	if got := c.Bytes(nil); got != nil {
		t.Errorf("Bytes(nil) = %q, want nil", got)
	}
	line := `{"type":"tool_use","input":{"file_path":"` + esc(home+"/opensource/chartless/tasks/x") + `","by":"` + email + `"}}` + "\n"
	want := `{"type":"tool_use","input":{"file_path":"$REPO\/tasks\/x","by":"<email>"}}` + "\n"
	if got := string(c.Bytes([]byte(line))); got != want {
		t.Errorf("Bytes\n got %s\nwant %s", got, want)
	}
}

func TestCleanerEvents(t *testing.T) {
	c := NewCleaner(macConfig())
	if got := c.Events(nil); got != nil {
		t.Errorf("Events(nil) = %v, want nil", got)
	}
	ws := tmpDir + "/chartless-runs/r1/1"
	exit := 3
	in := []Event{
		{T: 1.5, Kind: KindTool, Tool: "Bash", Command: "cat " + home + "/x", Exit: &exit},
		{T: 2, Kind: KindTool, Tool: "Read", Path: ws + "/src/Proof.antt"},
		{T: 3, Kind: KindTool, Tool: "WebFetch", URL: "https://example.test/" + "alice", Query: "who is alice"},
		{T: 4, Kind: KindMessage, Text: "I am alice, write to " + email},
	}
	orig := make([]Event, len(in))
	copy(orig, in)
	want := []Event{
		{T: 1.5, Kind: KindTool, Tool: "Bash", Command: "cat ~/x", Exit: &exit},
		{T: 2, Kind: KindTool, Tool: "Read", Path: "$TASK/src/Proof.antt"},
		{T: 3, Kind: KindTool, Tool: "WebFetch", URL: "https://example.test/$USER", Query: "who is $USER"},
		{T: 4, Kind: KindMessage, Text: "I am $USER, write to <email>"},
	}
	got := c.Events(in)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Events =\n  %+v\nwant\n  %+v", got, want)
	}
	if !reflect.DeepEqual(in, orig) {
		t.Errorf("Events changed its input: %+v", in)
	}
	if got[0].Exit == in[0].Exit {
		t.Errorf("Events shares the Exit pointer with its input")
	}
	*got[0].Exit = 9
	if exit != 3 {
		t.Errorf("changing a copy changed the input's exit status")
	}
}

// TestCleanerEventsKeepsMaxText: a replacement can be longer than what it replaces; Text still ends
// within MaxText bytes, at a character boundary.
func TestCleanerEventsKeepsMaxText(t *testing.T) {
	short := "a" + "@" + "b.cd" // 6 bytes; "<email>" is 7
	text := short + strings.Repeat("é", (MaxText-len(short))/2)
	if len(text) != MaxText {
		t.Fatalf("the test text is %d bytes, want %d", len(text), MaxText)
	}
	got := NewCleaner(CleanConfig{}).Events([]Event{{Kind: KindMessage, Text: text}})[0].Text
	// Cleaned, the text is MaxText+1 bytes; its last character is cut whole.
	if len(got) != MaxText-1 || !utf8.ValidString(got) || !strings.HasPrefix(got, "<email>é") {
		t.Errorf("Text is %d bytes (valid UTF-8: %v), starting %.12q; want %d bytes, cut at a character",
			len(got), utf8.ValidString(got), got, MaxText-1)
	}
	many := strings.Repeat(short+" ", MaxText/(len(short)+1))
	got = NewCleaner(CleanConfig{}).Events([]Event{{Kind: KindMessage, Text: many}})[0].Text
	if len(got) > MaxText || strings.Contains(got, "@") {
		t.Errorf("Text is %d bytes, want at most %d with every address replaced", len(got), MaxText)
	}
}

func FuzzCleaner(f *testing.F) {
	for _, s := range []string{
		"", "/tmp/ws/x", "/private/tmp/ws", filepath.Join(usersDir, "bob", "x"), usersDir + "/", esc(usersDir + "/x"),
		`\` + usersDir + "/x", "alice " + email, "/home/carol", tmpDir + "/x", "x" + usersDir + "/ y",
		`\\` + usersDir + "/", usersDir + "//" + usersDir + "/.", "/tmp" + "@" + "x.cc", "alice" + "@" + "x.cc",
	} {
		f.Add(s)
	}
	c := NewCleaner(CleanConfig{Workspace: "/tmp/ws", TmpDir: tmpDir, Home: home, User: "alice"})
	f.Fuzz(func(t *testing.T, s string) {
		got := c.String(s)
		if strings.Contains(got, usersDir+"/") {
			t.Errorf("String(%q) = %q keeps the Users folder", s, got)
		}
		if replaceWord(got, "alice", "") != got {
			t.Errorf("String(%q) = %q keeps the login name", s, got)
		}
		if emailPattern.MatchString(got) {
			t.Errorf("String(%q) = %q keeps an email address", s, got)
		}
	})
}
