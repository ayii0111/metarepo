package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func TestListRoundTrip(t *testing.T) {
	in := "# c\r\nb/x\thttps://g/x.git\tarchived,mac-only\r\n\na\t-\tlocal\n"
	got := parseList(in)
	want := []Entry{
		{Path: "b/x", URL: "https://g/x.git", Tags: []string{"archived", "mac-only"}},
		{Path: "a", URL: "-", Tags: []string{"local"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parse = %#v", got)
	}
	again := parseList(formatList(got))
	if again[0].Path != "a" || again[1].Path != "b/x" || !reflect.DeepEqual(again[1].Tags, want[0].Tags) {
		t.Fatalf("round trip = %#v", again)
	}
}

func TestSkipReason(t *testing.T) {
	other := "win-only"
	if runtime.GOOS == "windows" {
		other = "mac-only"
	}
	cases := []struct {
		e    Entry
		all  bool
		want string
	}{
		{Entry{URL: "-"}, false, "local"},
		{Entry{URL: "u", Tags: []string{"archived"}}, false, "archived"},
		{Entry{URL: "u", Tags: []string{"archived"}}, true, ""},
		{Entry{URL: "u", Tags: []string{other}}, true, other},
		{Entry{URL: "u", Tags: []string{osTag[runtime.GOOS]}}, false, ""},
	}
	for _, c := range cases {
		if got := c.e.skipReason(c.all); got != c.want {
			t.Errorf("%#v all=%v: %q, want %q", c.e, c.all, got, c.want)
		}
	}
}

func TestNormalizeTags(t *testing.T) {
	got := normalizeTags([]string{"archived", "mac-only", "local"}, "tools/a", "u", true)
	if !reflect.DeepEqual(got, []string{"mac-only"}) {
		t.Fatalf("moved out of archived: %v", got)
	}
	got = normalizeTags([]string{"archived"}, "tools/a", "-", false)
	if !reflect.DeepEqual(got, []string{"archived", "local"}) {
		t.Fatalf("manual archived kept: %v", got)
	}
	got = normalizeTags(nil, "archived/a", "u", true)
	if !reflect.DeepEqual(got, []string{"archived"}) {
		t.Fatalf("auto archived: %v", got)
	}
}

func TestUpsertBlock(t *testing.T) {
	c := upsertBlock("# T\nmine\n", "v1")
	if !strings.Contains(c, "mine\n\n"+blockBegin+"\nv1\n"+blockEnd+"\n") {
		t.Fatalf("append: %q", c)
	}
	c2 := upsertBlock(c+"after\n", "v2")
	if strings.Contains(c2, "v1") || !strings.Contains(c2, "v2\n"+blockEnd+"\nafter\n") || strings.Count(c2, blockEnd) != 1 {
		t.Fatalf("replace: %q", c2)
	}
}

func TestGithubSlug(t *testing.T) {
	for in, want := range map[string]string{
		"https://github.com/a/b.git": "a/b",
		"git@github.com:a/b.git":     "a/b",
		"https://github.com/a/b":     "a/b",
		"https://gitlab.com/a/b.git": "",
	} {
		if got := githubSlug(in); got != want {
			t.Errorf("%s: %q", in, got)
		}
	}
}

func mkRepo(t *testing.T, dir, url string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	run("init", "-q")
	if url != "" {
		run("remote", "add", "origin", url)
	}
}

func TestFreeze(t *testing.T) {
	root := t.TempDir()
	mkRepo(t, root, "")
	mkRepo(t, filepath.Join(root, "solo"), "https://g/solo.git")
	mkRepo(t, filepath.Join(root, "cat", "a"), "https://g/a.git")
	mkRepo(t, filepath.Join(root, "cat", "nolink"), "")
	mkRepo(t, filepath.Join(root, "cat", "a", "deep"), "https://g/deep.git") // 市場式巢狀 repo：列管
	os.MkdirAll(filepath.Join(root, ".hidden", "x", ".git"), 0o755)
	// 清單裡有、本機沒有的（另一台裝置的 win-only）要保留；a 從 archived 搬出來要合併
	os.WriteFile(filepath.Join(root, listFile), []byte(
		"other\thttps://g/other.git\twin-only\narchived/a\thttps://g/a.git\tarchived,mac-only\n"), 0o644)

	rep, err := freeze(root)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := readList(root)
	want := []Entry{
		{Path: "cat/a", URL: "https://g/a.git", Tags: []string{"mac-only"}},
		{Path: "cat/a/deep", URL: "https://g/deep.git"},
		{Path: "cat/nolink", URL: "-", Tags: []string{"local"}},
		{Path: "other", URL: "https://g/other.git", Tags: []string{"win-only"}},
		{Path: "solo", URL: "https://g/solo.git"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("list = %#v", got)
	}
	if !reflect.DeepEqual(rep.Moved, []string{"archived/a → cat/a"}) || !reflect.DeepEqual(rep.Missing, []string{"other"}) ||
		!reflect.DeepEqual(rep.Added, []string{"cat/a/deep", "cat/nolink", "solo"}) {
		t.Fatalf("report = %#v", rep)
	}
}

func TestParentEntry(t *testing.T) {
	es := []Entry{{Path: "m"}, {Path: "m/p"}, {Path: "m/p/q"}, {Path: "mx"}}
	for i, want := range []int{-1, 0, 1, -1} {
		if got := parentEntry(es, i); got != want {
			t.Errorf("%s: %d, want %d", es[i].Path, got, want)
		}
	}
}
