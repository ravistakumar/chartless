package library

import (
	"reflect"
	"strings"
	"testing"
)

func lines(ls ...string) string { return strings.Join(ls, "\n") + "\n" }

func noKeep(string) bool { return false }

func TestAxiomizeSection(t *testing.T) {
	src := lines(
		"-- header",
		"from std.Path use refl, ◌≡◌",
		"",
		"infixl 65 ◌⊕◌",
		"",
		"data Tree : Type where",
		"  leaf : Tree",
		"  node : Tree → Tree → Tree",
		"",
		"mod _ {ℓ} {A : Type ℓ} where",
		"  -- the size",
		"  abbrev pub size : Tree → ℕ",
		"  size leaf = zero",
		"  size (node l r) = suc (size l + size r)",
		"",
		"  pub ◌⊕◌ : ℕ → ℕ → ℕ",
		"  a ⊕ zero = a",
		"  a ⊕ suc b = suc (a ⊕ b)",
		"",
		"  -- a lemma",
		"  pub size-same :",
		"      (t : Tree)",
		"      → size t ≡ size t",
		"  unfolding size",
		"  size-same leaf = refl",
		"  -- the node case",
		"  size-same (node l r) = go l",
		"    where",
		"      go : Tree → size l ≡ size l",
		"      go _ = refl",
		"",
		"  helper : ℕ → ℕ",
		"  helper n = n",
		"",
		"  unfoldable pub twice : ℕ → ℕ",
		"  twice n = n + n",
	)
	want := lines(
		"-- header",
		"from std.Path use refl, ◌≡◌",
		"",
		"infixl 65 ◌⊕◌",
		"",
		"data Tree : Type where",
		"  leaf : Tree",
		"  node : Tree → Tree → Tree",
		"",
		"mod _ {ℓ} {A : Type ℓ} where",
		"  -- the size",
		"  abbrev pub size : Tree → ℕ",
		"  size leaf = zero",
		"  size (node l r) = suc (size l + size r)",
		"",
		"  axiom pub ◌⊕◌ : ℕ → ℕ → ℕ",
		"",
		"  -- a lemma",
		"  axiom pub size-same :",
		"      (t : Tree)",
		"      → size t ≡ size t",
		"",
		"  axiom helper : ℕ → ℕ",
		"",
		"  unfoldable pub twice : ℕ → ℕ",
		"  twice n = n + n",
	)
	r := axiomize(src, noKeep)
	if r.text != want {
		t.Fatalf("got\n%s\nwant\n%s", r.text, want)
	}
	if got := []string{"helper", "size-same", "◌⊕◌"}; !reflect.DeepEqual(r.axioms, got) {
		t.Fatalf("axioms: got %q, want %q", r.axioms, got)
	}
	if len(r.kept) != 0 || len(r.unknown) != 0 {
		t.Fatalf("kept %q, unknown %v", r.kept, r.unknown)
	}
}

func TestAxiomizeBlocksMutualAndKeep(t *testing.T) {
	src := lines(
		"mod Inner where",
		"  pub f : ℕ → ℕ",
		"  f n = n",
		"",
		"mutual",
		"  pub even : ℕ → Bool",
		"  even zero = true",
		"  even (suc n) = odd n",
		"",
		"  pub odd : ℕ → Bool",
		"  odd zero = false",
		"  odd (suc n) = even n",
		"",
		"abbrev mutual",
		"  pub e2 : ℕ → Bool",
		"  e2 zero = true",
		"  e2 (suc n) = o2 n",
		"",
		"  pub o2 : ℕ → Bool",
		"  o2 zero = false",
		"  o2 (suc n) = e2 n",
		"",
		"mutual",
		"  pub e3 : ℕ → Bool",
		"  e3 zero = true",
		"  e3 (suc n) = o3 n",
		"",
		"  pub o3 : ℕ → Bool",
		"  o3 zero = false",
		"  o3 (suc n) = e3 n",
		"",
		"pub by-name : ℕ → ℕ",
		"by-name n = n",
		"",
		"axiom pub given : ℕ",
		"",
		"instance pub inst : Show ℕ",
		"inst = show-ℕ",
		"",
		"pattern pub two : ℕ",
		"two = suc (suc zero)",
		"",
		"record Pair : Type where",
		"  fst : ℕ",
		"  snd : ℕ",
		"",
		"pub list : List ℕ",
		"list = [ 1",
		", 2",
		"]",
		"",
		"pub no-body : Type",
	)
	want := lines(
		"mod Inner where",
		"  axiom pub f : ℕ → ℕ",
		"",
		"axiom pub even : ℕ → Bool",
		"axiom pub odd : ℕ → Bool",
		"",
		"abbrev mutual",
		"  pub e2 : ℕ → Bool",
		"  e2 zero = true",
		"  e2 (suc n) = o2 n",
		"",
		"  pub o2 : ℕ → Bool",
		"  o2 zero = false",
		"  o2 (suc n) = e2 n",
		"",
		"mutual",
		"  pub e3 : ℕ → Bool",
		"  e3 zero = true",
		"  e3 (suc n) = o3 n",
		"",
		"  pub o3 : ℕ → Bool",
		"  o3 zero = false",
		"  o3 (suc n) = e3 n",
		"",
		"pub by-name : ℕ → ℕ",
		"by-name n = n",
		"",
		"axiom pub given : ℕ",
		"",
		"instance pub inst : Show ℕ",
		"inst = show-ℕ",
		"",
		"pattern pub two : ℕ",
		"two = suc (suc zero)",
		"",
		"record Pair : Type where",
		"  fst : ℕ",
		"  snd : ℕ",
		"",
		"axiom pub list : List ℕ",
		"",
		"pub no-body : Type",
	)
	keep := func(n string) bool { return n == "by-name" || n == "o3" }
	r := axiomize(src, keep)
	if r.text != want {
		t.Fatalf("got\n%s\nwant\n%s", r.text, want)
	}
	if got := []string{"Inner.f", "even", "given", "list", "odd"}; !reflect.DeepEqual(r.axioms, got) {
		t.Fatalf("axioms: got %q, want %q", r.axioms, got)
	}
	if got := []string{"by-name", "e3", "o3"}; !reflect.DeepEqual(r.kept, got) {
		t.Fatalf("kept: got %q, want %q", r.kept, got)
	}
}

func TestAxiomizeNonPubInNestedBlocks(t *testing.T) {
	src := lines(
		"mod _ {ℓ} {A : Type ℓ} where",
		"  mod Deep where",
		"    pub abbrev-not : A → A",
		"    abbrev-not a = a",
		"",
		"    private-ish : A → A",
		"    private-ish a = a",
	)
	want := lines(
		"mod _ {ℓ} {A : Type ℓ} where",
		"  mod Deep where",
		"    axiom pub abbrev-not : A → A",
		"",
		"    axiom private-ish : A → A",
	)
	r := axiomize(src, noKeep)
	if r.text != want {
		t.Fatalf("got\n%s\nwant\n%s", r.text, want)
	}
	if got := []string{"Deep.abbrev-not", "Deep.private-ish"}; !reflect.DeepEqual(r.axioms, got) {
		t.Fatalf("axioms: got %q", r.axioms)
	}
}

func TestAxiomizeUnknownLines(t *testing.T) {
	r := axiomize(lines("pub f : ℕ", "f = zero", "", "what is this"), noKeep)
	if !reflect.DeepEqual(r.unknown, []int{4}) {
		t.Fatalf("unknown: %v", r.unknown)
	}
	if !strings.HasSuffix(r.text, "what is this\n") {
		t.Fatalf("an unknown line must stay as written:\n%s", r.text)
	}
}

func TestAxiomLine(t *testing.T) {
	for in, want := range map[string]string{
		"  pub f : A":            "  axiom pub f : A",
		"f : A":                  "axiom f : A",
		"  pub   g {ℓ} : Type ℓ": "  axiom pub g {ℓ} : Type ℓ",
	} {
		if got := axiomLine(in, strings.Contains(in, "pub")); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}
