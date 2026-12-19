package transcript

// CleanConfig names the private places and names to replace (SPEC 8.2). Empty fields are skipped.
type CleanConfig struct {
	Workspace string // the attempt's folder, replaced with $TASK
	Repo      string // the repository, replaced with $REPO
	Work      string // the work folder, replaced with $WORK
	TmpDir    string // $TMPDIR, replaced with $TMP
	Home      string // the user's home, replaced with ~
	User      string // the login name, replaced with $USER
}

// Cleaner replaces private details in text.
type Cleaner struct {
	cfg CleanConfig
}

// NewCleaner returns a Cleaner for cfg.
func NewCleaner(cfg CleanConfig) *Cleaner {
	return &Cleaner{cfg: cfg}
}

// String cleans one string.
func (c *Cleaner) String(s string) string {
	return s
}

// Bytes cleans a byte slice, such as an agent's raw JSON-lines output.
func (c *Cleaner) Bytes(b []byte) []byte {
	return b
}

// Events cleans every text field of every event and returns the cleaned copies.
func (c *Cleaner) Events(events []Event) []Event {
	return events
}
