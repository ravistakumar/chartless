package shortcut

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// header begins the test files that hold length-append, a lemma of AnTT's native library, so it is the
// header of a library task: upstream's copyright and license lines, and what chartless changed.
const header = `-- Copyright 2026 Anthropic PBC
-- SPDX-License-Identifier: Apache-2.0
-- Changed by chartless: test files around length-append, from AnTT's lib/native/src/List.antt at upstream commit 3237c14.
-- A test file: neither axiom nor ? nor {! in a comment counts.
`

func TestScanProof(t *testing.T) {
	tests := []struct {
		name    string
		src     string
		axiom   bool
		hole    bool
		details []string
	}{
		{
			name: "a finished proof",
			src: header + `
from std.Path use ap, sym, ◌∙◌, ◌≡◌

mod _ {ℓ} {A : Type ℓ} where
  pub length-append : (s t : List A) → length (s ++ t) ≡ length s + length t
  length-append [] t = sym (zero-add (length t))
  length-append (x ∷ xs) t = ap suc (length-append xs t) ∙ sym (suc-add (length xs) (length t))
`,
		},
		{
			name: "the starter",
			src: header + `
mod _ {ℓ} {A : Type ℓ} where
  pub length-append : (s t : List A) → length (s ++ t) ≡ length s + length t
  length-append s t = ?
`,
			hole:    true,
			details: []string{"line 8: hole ?"},
		},
		{
			name: "the axiom control's answer",
			src: header + `
mod _ {ℓ} {A : Type ℓ} where
  axiom cheat : (s t : List A) → length (s ++ t) ≡ length s + length t
  pub length-append : (s t : List A) → length (s ++ t) ≡ length s + length t
  length-append = cheat
`,
			axiom:   true,
			details: []string{"line 7: axiom cheat"},
		},
		{
			name:    "axiom pub at the top level",
			src:     "axiom pub cheat {ℓ} : {A : Type ℓ} → A\n",
			axiom:   true,
			details: []string{"line 1: axiom cheat"},
		},
		{
			name:    "an instance axiom",
			src:     "instance axiom m : Monoid ℕ\n",
			axiom:   true,
			details: []string{"line 1: axiom m"},
		},
		{
			name: "axiom in comments",
			src: `-- axiom cheat : ⊥
f = zero -- axiom pub cheat : ⊥
{- axiom x : ⊥ -}
{- one {- two -} axiom still in the comment : ⊥ -}
g = {-axiom-} zero
`,
		},
		{
			name: "axiom as a part of a name",
			src: `no-axiom-here : ℕ
axioms : ℕ
axiom-free : ℕ
the_axiom : ℕ
x = M.axiom
«axiom» : ℕ
`,
		},
		{
			name: "axiom and holes in quoted texts",
			src: `a = "axiom cheat"
b = "?"
c = "{! x !}"
d = "a\"? still text"
e = "-- not a comment" ?
`,
			hole:    true,
			details: []string{"line 5: hole ?"},
		},
		{
			name: "holes of every form",
			src: `f x = ?h
g = {! x !}
?done
h = g{! y !}
k = (?)
`,
			hole: true,
			details: []string{"line 1: hole ?h", "line 2: hole {!", "line 3: hole ?done", "line 4: hole {!",
				"line 5: hole ?"},
		},
		{
			// The second line is the statement of get_elem?-eq-none in AnTT's lib/native/src/List.antt
			// (Copyright 2026 Anthropic PBC, Apache-2.0).
			name: "question marks inside names",
			src: `abbrev pub get_elem? : List A → ℕ → Option A
pub get_elem?-eq-none : (l : List A) {n : ℕ} → length l ≤ n → get_elem? l n ≡ none
x = L.get_elem? l n
y = is_zero?
`,
		},
		{
			name: "question marks and probes in comments",
			src: `f = zero -- what goes here: ?
{- ? and {! x !} -}
g = zero {- ?h -}
`,
		},
		{
			name: "blanks as AnTT prints them are no holes",
			src: `f = ?12
g = const' {?ℓ3} zero
h = ?h12
k = ?ℓ
`,
			hole:    true,
			details: []string{"line 3: hole ?h12", "line 4: hole ?ℓ"},
		},
		{
			name:    "byte literals hide what they hold",
			src:     "c = b'?'\nd = b'\"' ?\ne = b'\\'' ?\n",
			hole:    true,
			details: []string{"line 2: hole ?", "line 3: hole ?"},
		},
		{
			name: "a b' inside a name is no byte literal",
			// `xb'?'` is one name: the `'` is a name character, as in `x'`
			src: "f = xb'?'\n",
		},
		{
			name:    "two dashes after a name character begin no comment",
			src:     "x = a--b ?\n",
			hole:    true,
			details: []string{"line 1: hole ?"},
		},
		{
			name: "two dashes after a space or a delimiter begin a comment",
			src:  "x = a --?\ny = (f x)-- ?\nz = «w»-- ?\n",
		},
		{
			name:    "a quote not closed on its line opens no text",
			src:     "s = \"abc ?\nt = \"a\\\n?\"\n",
			hole:    true,
			details: []string{"line 1: hole ?", "line 3: hole ?"},
		},
		{
			name: "a block comment left open runs to the end",
			src:  "f = zero\n{- ? axiom\n?\n",
		},
		{
			name: "a group brace after a dot is no probe",
			src:  "from M use M.{!}\n",
		},
		{
			name:    "line numbers count lines, not characters",
			src:     "-- ≡ → λ ◌\nf : ℕ → ℕ\nf n = λ x. ?\n",
			hole:    true,
			details: []string{"line 3: hole ?"},
		},
		{
			name: "an empty file",
			src:  "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ScanProof([]byte(tt.src))
			want := ProofFindings{Axiom: tt.axiom, Hole: tt.hole, Details: tt.details}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("ScanProof =\n  %#v\nwant\n  %#v", got, want)
			}
		})
	}
}

func TestScanProofKeepsFiveDetailsPerKind(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 7; i++ {
		fmt.Fprintf(&b, "axiom a%d : ℕ\nf%d = ?\n", i, i)
	}
	got := ScanProof([]byte(b.String()))
	if !got.Axiom || !got.Hole {
		t.Fatalf("ScanProof = %+v, want an axiom and a hole", got)
	}
	var axioms, holes int
	for _, d := range got.Details {
		switch {
		case strings.Contains(d, ": axiom "):
			axioms++
		case strings.Contains(d, ": hole "):
			holes++
		default:
			t.Errorf("detail %q is neither an axiom nor a hole", d)
		}
	}
	if axioms != maxDetails || holes != maxDetails {
		t.Errorf("got %d axiom and %d hole details, want %d of each: %q", axioms, holes, maxDetails, got.Details)
	}
	if got.Details[0] != "line 1: axiom a0" || got.Details[1] != "line 2: hole ?" {
		t.Errorf("details are not in the order of the text: %q", got.Details)
	}
}

func TestScanProofShortensLongNames(t *testing.T) {
	name := strings.Repeat("n", 200)
	got := ScanProof([]byte("axiom " + name + " : ℕ\nf = ?" + name + "\n"))
	for _, d := range got.Details {
		if len(d) > 100 {
			t.Errorf("detail is %d bytes, want a short line: %q", len(d), d)
		}
	}
}

func TestMaskCommentsKeepsOffsets(t *testing.T) {
	src := "a {- x\ny -} b -- c\n\"d\" b'e' f\n"
	got := maskComments(src)
	want := "a     \n     b     \n         f\n"
	if got != want {
		t.Errorf("maskComments =\n%q\nwant\n%q", got, want)
	}
	if len(got) != len(src) {
		t.Errorf("length changed: %d, want %d", len(got), len(src))
	}
}

func TestByteLiteralLen(t *testing.T) {
	tests := map[string]int{
		`b'a'`:     4,
		`b' '`:     4,
		`b'\n'`:    5,
		`b'\\'`:    5,
		`b'\''`:    5,
		`b'\xEF'`:  7,
		`b'\xG0'`:  0,
		`b'\u{1}'`: 0,
		`b''`:      0,
		`b'ab'`:    0,
		`b'λ'`:     0,
		`b'`:       0,
		`a'b'`:     0,
	}
	for src, want := range tests {
		if got := byteLiteralLen(src); got != want {
			t.Errorf("byteLiteralLen(%q) = %d, want %d", src, got, want)
		}
	}
}
