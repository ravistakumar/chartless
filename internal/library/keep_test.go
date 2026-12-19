package library

import (
	"encoding/json"
	"reflect"
	"sort"
	"testing"
)

func sorted(xs []string) []string {
	out := append([]string(nil), xs...)
	sort.Strings(out)
	return out
}

func TestUnfoldNames(t *testing.T) {
	src := lines(
		"unfoldable pub from native.Int use cases, of_nat as on",
		"unfolding Set = (a, b)",
		"",
		"pub f : ℕ",
		"unfolding g Mod.h",
		"  ◌+◌",
		"f = unfold k in refl -- unfolding notme",
		"",
		"mutual",
		"  unfolding m",
		"  pub e : ℕ",
		"  e = zero",
	)
	got := sorted(unfoldNames(src))
	want := []string{"a", "b", "cases", "g", "h", "k", "m", "of_nat", "◌+◌"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestDocUnfoldNames(t *testing.T) {
	md := "Text `unfolding a b` and `not this`.\n\n```antt\npub f : ℕ\nunfolding c\nf = unfold d in e\n```\n"
	if got, want := sorted(docUnfoldNames("primer.md", md)), []string{"a", "b", "c", "d"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Markdown: got %q, want %q", got, want)
	}
	if got := docUnfoldNames("x.antt", "pub f : ℕ\nunfolding q\nf = zero\n"); !reflect.DeepEqual(got, []string{"q"}) {
		t.Fatalf(".antt: got %q", got)
	}
	if got := docUnfoldNames("project.json", "unfolding z"); got != nil {
		t.Fatalf("other files: got %q", got)
	}
}

func TestUnfoldIndex(t *testing.T) {
	ix := unfoldIndex{}
	ix.add(lines(
		"unfoldable pub a : ℕ",
		"unfolding b",
		"a = b",
		"",
		"pub b : ℕ",
		"unfolding c",
		"b = c",
		"",
		"mod _ where",
		"  unfolding d",
		"",
		"  pub c : ℕ",
		"  c = d",
		"",
		"pub d : ℕ",
		"d = zero",
	))
	if got := ix.closure([]string{"a"}); !reflect.DeepEqual(got, []string{"a", "b", "c", "d"}) {
		t.Fatalf("closure of a: %q", got)
	}
	if got := ix["c"]; !reflect.DeepEqual(got, []string{"d"}) {
		t.Fatalf("a block's opening line applies to its members: %q", got)
	}
	if !axiomIn("axiom pub q : ℕ\n", "q") || axiomIn("pub q : ℕ\nq = zero\n", "q") || axiomIn("", "q") {
		t.Fatal("axiomIn")
	}
}

func TestNeededBodies(t *testing.T) {
	var r anttReport
	report := `{"verdict": "rejected:user", "modules": [{"name": "std.M", "declaration_reports": [
		{"name": "ok", "errors": [], "notes": [{"message": "` + "`skip` is an axiom" + `"}]},
		{"name": "f", "errors": [{"kind": "TypeMismatch", "summary": "x", "message": "` + "`std.N.g` does not unfold here" + `"}],
		 "notes": [{"message": "` + "`h` is an axiom, which has no body" + `"}]},
		{"name": "p", "errors": [{"kind": "ExpectedType", "message": "the type of the axiom ` + "`std.M.cube`" + ` is a pretype"}]},
		{"name": "q", "errors": [{"kind": "Scope", "message": "` + "`priv1` and `priv2`" + ` are private and ` + "`q`" + ` is ` + "`unfoldable pub`" + `"}]}
	]}]}`
	if err := json.Unmarshal([]byte(report), &r); err != nil {
		t.Fatal(err)
	}
	if got, want := r.neededBodies(), []string{"cube", "g", "h", "priv1", "priv2"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	fs := r.failures()
	if len(fs) != 3 || fs[0].String() != "std.M.f: TypeMismatch: x" {
		t.Fatalf("failures: %v", fs)
	}
	if !accepted("accepted") || !accepted("accepted:with-axioms") || accepted("accepted:with-holes") || accepted("rejected:user") {
		t.Fatal("accepted")
	}
}
