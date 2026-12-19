package library

import (
	"reflect"
	"strings"
	"testing"
)

func TestSplitSourceComments(t *testing.T) {
	src := strings.Join([]string{
		"f = a--b -- a comment",
		"g = \"-- not a comment\" -- but this is",
		"h = «x -- y» {- one {- nested -} still -} k",
		"{- open",
		"   still -} m = n",
		"   -- only a comment",
		"",
		"end = x",
	}, "\n") + "\n"
	ls := splitSource(src)
	var got []string
	for _, l := range ls {
		got = append(got, collapse(l.code))
	}
	want := []string{"f = a--b", "g = \"-- not a comment\"", "h = «x -- y» k", "", "m = n", "", "", "end = x"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%q\nwant\n%q", got, want)
	}
	if ls[4].indent != 12 {
		t.Errorf("the code after a comment that spans lines: indent %d, want 12", ls[4].indent)
	}
	if ls[5].indent != 3 || ls[5].isCode() || ls[5].isBlank() {
		t.Errorf("a comment-only line: %+v", ls[5])
	}
	if !ls[6].isBlank() || ls[6].isCode() {
		t.Errorf("a blank line: %+v", ls[6])
	}
}

func TestWordsBrackets(t *testing.T) {
	ws, depth := words("f (x : A) {y} = g [a, b].c", 0)
	var got []string
	for _, w := range ws {
		got = append(got, w.text)
	}
	want := []string{"f", "(", "x", ":", "A", ")", "{", "y", "}", "=", "g", "[", "a", ",", "b", "]", ".", "c"}
	if !reflect.DeepEqual(got, want) || depth != 0 {
		t.Fatalf("got %q depth %d", got, depth)
	}
	if ws[2].depth != 1 || ws[9].depth != 0 {
		t.Fatalf("depths: x %d, = %d", ws[2].depth, ws[9].depth)
	}
	if _, d := words("g (a [b", 0); d != 2 {
		t.Fatalf("open brackets: depth %d", d)
	}
}

// kinds lists the kind and name of each top-level item, and of the items in blocks, indented.
func kinds(items []*item, indent string) []string {
	var out []string
	names := map[itemKind]string{
		kindOther: "other", kindUnknown: "unknown", kindSig: "sig", kindClause: "clause", kindUnfolding: "unfolding",
		kindUnfoldingSet: "unfolding-set", kindUse: "use", kindModLine: "mod-line", kindMod: "mod", kindData: "data",
		kindMutual: "mutual",
	}
	for _, it := range items {
		s := indent + names[it.kind]
		if it.name != "" {
			s += " " + it.name
		}
		if len(it.marks) > 0 {
			s += " [" + strings.Join(it.marks, " ") + "]"
		}
		out = append(out, s)
		out = append(out, kinds(it.body, indent+"  ")...)
	}
	return out
}

func TestParseFileKinds(t *testing.T) {
	src := `-- header
from std.Path use refl, ◌≡◌
use std.Nat
pub mod Child
infixl 65 ◌⊕◌
unfolding Both = (f, g)

data T : Type where
  leaf : T
  node : T → T → T

mod _ {ℓ} {A : Type ℓ}
    (B : Type ℓ) where
  unfolding f
  abbrev pub f : ℕ → ℕ
  f n = n

  pub ◌⊕◌ : ℕ → ℕ → ℕ
  a ⊕ zero = a
  [] ⊕ ys = ys

pub mod Named where
  pub g :
      ℕ → ℕ
  g = [ 1
  , 2
  ]

mutual
  pub even : ℕ → Bool
  even zero = true

something odd here
`
	got := kinds(parseFile(splitSource(src)), "")
	want := []string{
		"use",
		"use",
		"mod-line Child [pub]",
		"other",
		"unfolding-set",
		"data T",
		"mod _",
		"  unfolding",
		"  sig f [abbrev pub]",
		"  clause",
		"  sig ◌⊕◌ [pub]",
		"  clause",
		"  clause",
		"mod Named [pub]",
		"  sig g [pub]",
		"  clause",
		"mutual",
		"  sig even [pub]",
		"  clause",
		"unknown",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestLineSignature(t *testing.T) {
	for code, want := range map[string]string{
		"pub length-append : (s t : List A) → P": "length-append",
		"axiom pub f {ℓ} : Type ℓ":               "f",
		"f x = y":                                "",
		"f x : y = z":                            "",
		"(x : A) → B":                            "",
	} {
		name, ok := lineSignature(code)
		if ok != (want != "") || name != want {
			t.Errorf("%q: got %q %v, want %q", code, name, ok, want)
		}
	}
}
