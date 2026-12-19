package winshard

import (
	"strings"
	"testing"
)

func TestDigestTellsPlansApart(t *testing.T) {
	a := [][]Item{{{"p", "TestA"}}, {{"p", "TestB"}}}
	base := Digest(a)
	if len(base) != 64 || base != Digest([][]Item{{{"p", "TestA"}}, {{"p", "TestB"}}}) {
		t.Fatalf("digest %q is not stable", base)
	}
	for name, other := range map[string][][]Item{
		"a test moved":       {{{"p", "TestB"}}, {{"p", "TestA"}}},
		"a shard added":      {{{"p", "TestA"}}, {{"p", "TestB"}}, {}},
		"a test added":       {{{"p", "TestA"}, {"p", "TestC"}}, {{"p", "TestB"}}},
		"another package":    {{{"q", "TestA"}}, {{"p", "TestB"}}},
		"the cut moved":      {{{"p", "TestA"}, {"p", "TestB"}}, {}},
		"names run together": {{{"p", "TestATestB"}}, {}},
	} {
		if Digest(other) == base {
			t.Errorf("%s: same digest", name)
		}
	}
}

func goodFiles(n int, digest string) map[string]string {
	files := map[string]string{}
	for s := 1; s <= n; s++ {
		files["digest-"+string(rune('0'+s))+".txt"] = DigestFile(s, n, digest)
	}
	return files
}

func TestAgreeRefusesEveryWayTheShardsCanDisagree(t *testing.T) {
	d := strings.Repeat("a", 64)
	if err := Agree(goodFiles(3, d), 3); err != nil {
		t.Fatalf("one plan refused: %v", err)
	}
	cases := []struct {
		name  string
		files func() map[string]string
		n     int
		want  string
	}{
		{"no shard at all", func() map[string]string { return map[string]string{} }, 2, "shard 1 sent no plan digest"},
		{"one shard missing", func() map[string]string {
			f := goodFiles(3, d)
			delete(f, "digest-2.txt")
			return f
		}, 3, "shard 2 sent no plan digest"},
		{"two plans", func() map[string]string {
			f := goodFiles(3, d)
			f["digest-3.txt"] = DigestFile(3, 3, strings.Repeat("b", 64))
			return f
		}, 3, "shard 3 computed plan bbbbbbbbbbbb"},
		{"not a digest file", func() map[string]string {
			f := goodFiles(2, d)
			f["digest-2.txt"] = "garbage\n"
			return f
		}, 2, "digest-2.txt: not a plan digest file"},
		{"short digest", func() map[string]string {
			f := goodFiles(2, d)
			f["digest-2.txt"] = DigestFile(2, 2, "abc")
			return f
		}, 2, "digest-2.txt: not a plan digest file"},
		{"other shard count", func() map[string]string {
			f := goodFiles(2, d)
			f["digest-2.txt"] = DigestFile(2, 3, d)
			return f
		}, 2, "digest-2.txt: written for 3 shards, expected 2"},
		{"shard out of range", func() map[string]string {
			f := goodFiles(2, d)
			f["digest-9.txt"] = DigestFile(9, 2, d)
			return f
		}, 2, "digest-9.txt: shard 9 is outside 1..2"},
		{"shard zero", func() map[string]string {
			f := goodFiles(2, d)
			f["digest-0.txt"] = DigestFile(0, 2, d)
			return f
		}, 2, "digest-0.txt: shard 0 is outside 1..2"},
		{"a shard twice", func() map[string]string {
			f := goodFiles(2, d)
			f["digest-x.txt"] = DigestFile(2, 2, d)
			return f
		}, 2, "digest-x.txt: shard 2 sent a second digest"},
		{"no shards expected", func() map[string]string { return goodFiles(1, d) }, 0, "need at least 1"},
	}
	for _, c := range cases {
		err := Agree(c.files(), c.n)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want it to say %q", c.name, err, c.want)
		}
	}
}
