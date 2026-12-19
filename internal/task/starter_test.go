package task

import (
	"strings"
	"testing"
)

func TestParseStarterSection(t *testing.T) {
	src := libHeader("x") + goodStarter
	s, ps := ParseStarter([]byte(src), "length-append")
	if len(ps) != 0 {
		t.Fatalf("problems: %v", ps)
	}
	if s.Indent != 2 || s.Lines[s.Sig] != "  pub length-append : (s t : List A) → length (s ++ t) ≡ length s + length t" {
		t.Errorf("signature: indent %d, line %q", s.Indent, s.Lines[s.Sig])
	}
	if s.Clauses != s.Sig+1 || s.End != s.Sig+3 {
		t.Errorf("clauses %d..%d, signature %d", s.Clauses, s.End, s.Sig)
	}
	first, more := s.Type()
	if first != " (s t : List A) → length (s ++ t) ≡ length s + length t" || len(more) != 0 {
		t.Errorf("type %q %q", first, more)
	}
	if s.IndentString() != "  " || len(s.Signature()) != 1 {
		t.Errorf("indent %q, signature %q", s.IndentString(), s.Signature())
	}
}

func TestParseStarterTopLevelWithContinuation(t *testing.T) {
	src := ownHeader + "from Prim.Native.Nat use ℕ,\n    ◌+◌\n\npub f : (n : ℕ) →\n    n + 0 ≡ n\nf n = ?\n\n\n"
	s, ps := ParseStarter([]byte(src), "f")
	if len(ps) != 0 {
		t.Fatalf("problems: %v", ps)
	}
	first, more := s.Type()
	if s.Indent != 0 || first != " (n : ℕ) →" || len(more) != 1 || more[0] != "    n + 0 ≡ n" {
		t.Errorf("indent %d, type %q %q", s.Indent, first, more)
	}
	if s.Lines[s.Clauses] != "f n = ?" || s.End != s.Clauses+1 {
		t.Errorf("clauses at %d..%d", s.Clauses, s.End)
	}
}

func TestParseStarterNameAsPrefixOfAnother(t *testing.T) {
	// `f'` and `f-x` are other names: their lines are no clause lines of f, nor its signature.
	src := "pub f : ℕ\nf = ?\n"
	if _, ps := ParseStarter([]byte(src), "f"); len(ps) != 0 {
		t.Fatalf("problems: %v", ps)
	}
	src = "pub f' : ℕ\nf' = ?\n"
	_, ps := ParseStarter([]byte(src), "f")
	if len(ps) != 1 || !strings.Contains(ps[0].What, "declare the target") {
		t.Errorf("got %v", ps)
	}
	src = "pub f : ℕ\nf-x = ?\n"
	_, ps = ParseStarter([]byte(src), "f")
	if len(ps) == 0 || !strings.Contains(ps[0].What, "make this a clause line") {
		t.Errorf("got %v", ps)
	}
}

func TestParseStarterProblems(t *testing.T) {
	cases := []struct {
		name string
		src  string
		line int
		want string
	}{
		{"missing", "from X use y\n", 1, "declare the target on one line"},
		{"twice", "pub f : ℕ\nf = ?\npub f : ℕ\n", 3, "declare f once"},
		{"no clauses", "pub f : ℕ\n", 1, "follow the signature with clause lines"},
		{"blank before clauses", "pub f : ℕ\n\nf = ?\n", 2, "remove the blank lines"},
		{"body", "pub f : ℕ\nf = zero\n", 2, "end the clause line with ` = ?`"},
		{"after clauses", "pub f : ℕ\nf = ?\ng : ℕ\n", 3, "only blank lines may follow"},
		{"unfolding line", "pub f : ℕ\nunfolding g\nf = ?\n", 2, "make this a clause line"},
		{"other declaration", "pub g : ℕ\ng = zero\n\npub f : ℕ\nf = ?\n", 1, "move this line to answer.antt"},
		{"indent without section", "  pub f : ℕ\n  f = ?\n", 1, "indent the target only under a `mod _ … where` line"},
		{"section without indent", "mod _ {ℓ} where\npub f : ℕ\nf = ?\n", 1, "remove the `mod _ … where` line"},
		{"two sections", "mod _ {ℓ} where\nmod _ {κ} where\n  pub f : ℕ\n  f = ?\n", 2, "indent this line as the target is"},
		{"wrong section indent", "mod _ {ℓ} where\n    from X use y\n  pub f : ℕ\n  f = ?\n", 2, "indent this line as the target is"},
		{"clause at other indent", "mod _ {ℓ} where\n  pub f : ℕ\n f = ?\n", 3, "make this a clause line"},
		{"no name", "pub f : ℕ\n", 1, `give the task a "name"`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			name := "f"
			if c.name == "no name" {
				name = ""
			}
			_, ps := ParseStarter([]byte(c.src), name)
			for _, p := range ps {
				if p.Line == c.line && strings.Contains(p.What, c.want) {
					return
				}
			}
			t.Errorf("want line %d %q; got %v", c.line, c.want, ps)
		})
	}
}

func TestParseStarterAllowsCommentsAndImportsInSection(t *testing.T) {
	src := "{- a block\n   comment -}\n-- a line comment\nfrom A use b,\n  c\nuse D\n\nmod _ {ℓ} {A : Type ℓ} where\n  -- a comment\n  from E use f\n\n  pub g : A → A\n  g x = ?\n"
	if _, ps := ParseStarter([]byte(src), "g"); len(ps) != 0 {
		t.Errorf("problems: %v", ps)
	}
}

func TestCommentDepth(t *testing.T) {
	if d := commentDepth("{- {- -}", 0); d != 1 {
		t.Errorf("got %d", d)
	}
	if d := commentDepth("x -} -}", 2); d != 0 {
		t.Errorf("got %d", d)
	}
	if d := commentDepth("-}", 0); d != 0 {
		t.Errorf("got %d", d)
	}
}
