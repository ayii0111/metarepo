package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestNormURL(t *testing.T) {
	same := []string{
		"https://github.com/A/b.git", "git@github.com:a/b.git", "ssh://git@github.com/a/b", "https://github.com/a/b/",
	}
	for _, u := range same {
		if normURL(u) != "github.com/a/b" {
			t.Errorf("%s → %s", u, normURL(u))
		}
	}
	if normURL("/tmp/x/a.git") != "/tmp/x/a" {
		t.Errorf("local path: %s", normURL("/tmp/x/a.git"))
	}
}

func sh(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %s", args, out)
	}
	return strings.TrimSpace(string(out))
}

func write(t *testing.T, p, s string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

// upstream makes a bare remote with files a.txt / b.txt / 中文.txt and returns (remote, work clone).
func upstream(t *testing.T) (string, string) {
	base := t.TempDir()
	remote := filepath.Join(base, "r.git")
	sh(t, base, "init", "-q", "--bare", "-b", "main", remote)
	work := filepath.Join(base, "w")
	sh(t, base, "clone", "-q", remote, work)
	write(t, filepath.Join(work, "a.txt"), "A\n")
	write(t, filepath.Join(work, "b.txt"), "B\n")
	write(t, filepath.Join(work, "中文.txt"), "C\n")
	sh(t, work, "add", "-A")
	sh(t, work, "commit", "-qm", "init")
	sh(t, work, "push", "-q", "origin", "HEAD:main")
	return remote, work
}

func TestAdoptKeepsLocalFiles(t *testing.T) {
	remote, _ := upstream(t)
	dir := t.TempDir()
	write(t, filepath.Join(dir, "a.txt"), "LOCAL\n")   // 內容不同：保留
	write(t, filepath.Join(dir, "中文.txt"), "C\n")      // 相同
	write(t, filepath.Join(dir, "mine.txt"), "mine\n") // 本機獨有
	rec, err := adopt(dir, remote)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "a.txt")); string(b) != "LOCAL\n" {
		t.Fatalf("a.txt 被覆蓋：%q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "b.txt")); string(b) != "B\n" {
		t.Fatalf("缺少的 b.txt 沒補上：%q", b)
	}
	if !reflect.DeepEqual(rec.Differ, []string{"a.txt"}) || !reflect.DeepEqual(rec.LocalOnly, []string{"mine.txt"}) {
		t.Fatalf("rec = %#v", rec)
	}
	if r := inspect(dir, "x", remote, true, true); r.kind != oSame {
		t.Fatalf("接管後應與遠端同步：%#v", r)
	}

	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "x"), 0o755)
	os.RemoveAll(filepath.Join(root, "x"))
	os.Rename(dir, filepath.Join(root, "x"))
	recordAdopt(root, "x", rec)
	iss := adoptIssues(root)
	if len(iss) != 1 || iss[0].Kind != kAdopt || !strings.Contains(strings.Join(iss[0].Detail, " "), "a.txt") {
		t.Fatalf("issues = %#v", iss)
	}
	// 採用遠端版本 + 刪掉本機獨有 → 紀錄消失
	x := filepath.Join(root, "x")
	sh(t, x, "checkout", "--", "a.txt")
	os.Remove(filepath.Join(x, "mine.txt"))
	if iss := adoptIssues(root); len(iss) != 0 {
		t.Fatalf("已解決卻還在：%#v", iss)
	}
	if _, err := os.Stat(statePath(root, "adopted.json")); !os.IsNotExist(err) {
		t.Fatal("adopted.json 應已刪除")
	}
}

func TestAdoptRollbackOnBadRemote(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "f"), "x")
	if _, err := adopt(dir, filepath.Join(dir, "nope.git")); err == nil {
		t.Fatal("應失敗")
	}
	if isRepo(dir) {
		t.Fatal("失敗時 .git 應還原")
	}
}

func TestInspectStates(t *testing.T) {
	remote, work := upstream(t)
	clone := func() string {
		d := filepath.Join(t.TempDir(), "c")
		sh(t, ".", "clone", "-q", remote, d)
		return d
	}
	push := func(file, content string) {
		write(t, filepath.Join(work, file), content)
		sh(t, work, "add", "-A")
		sh(t, work, "commit", "-qm", file)
		sh(t, work, "push", "-q", "origin", "HEAD:main")
	}
	local := func(d, file, content string, commit bool) {
		write(t, filepath.Join(d, file), content)
		if commit {
			sh(t, d, "add", "-A")
			sh(t, d, "commit", "-qm", "local")
		}
	}

	ahead := clone()
	local(ahead, "x.txt", "x", true)
	blocked := clone()
	local(blocked, "b.txt", "mine", false)
	dirtyOK := clone()
	local(dirtyOK, "a.txt", "mine", false)
	diverged := clone()
	local(diverged, "y.txt", "y", true)
	push("b.txt", "B2\n")

	if r := inspect(ahead, "p", remote, true, true); r.kind != oIssue || r.issue.Kind != kDiverged {
		t.Fatalf("ahead+behind 應為分歧：%#v", r)
	}
	if r := inspect(blocked, "p", remote, true, true); r.kind != oIssue || r.issue.Kind != kBlocked ||
		!strings.Contains(strings.Join(r.issue.Detail, " "), "b.txt") {
		t.Fatalf("擋住：%#v", r)
	} else if b, _ := os.ReadFile(filepath.Join(blocked, "b.txt")); string(b) != "mine" {
		t.Fatal("本機修改被動到")
	}
	if r := inspect(dirtyOK, "p", remote, false, true); r.kind != oWould {
		t.Fatalf("dry-run 應只預覽：%#v", r)
	}
	if r := inspect(dirtyOK, "p", remote, true, false); r.kind != oUpdated {
		t.Fatalf("不重疊的本機修改應可更新：%#v", r)
	} else if b, _ := os.ReadFile(filepath.Join(dirtyOK, "a.txt")); string(b) != "mine" {
		t.Fatal("本機修改被覆蓋")
	}
	if r := inspect(diverged, "p", remote, true, true); r.issue == nil || r.issue.Kind != kDiverged {
		t.Fatalf("分歧：%#v", r)
	}
	if r := inspect(diverged, "p", "https://github.com/other/x.git", true, true); r.issue == nil || r.issue.Kind != kRemote {
		t.Fatalf("remote 不一致：%#v", r)
	}
	onlyAhead := clone()
	local(onlyAhead, "z.txt", "z", true)
	if r := inspect(onlyAhead, "p", remote, true, true); r.kind != oSame || !strings.Contains(r.msg, "領先 1") {
		t.Fatalf("只領先：%#v", r)
	}
}

func TestSaveIssuesKeepsFirstSeen(t *testing.T) {
	root := t.TempDir()
	a := newIssue("p", "/d", kDiverged, []string{"x"})
	a.First = "2000-01-01 00:00"
	if err := saveIssues(root, []Issue{a}, nil); err != nil {
		t.Fatal(err)
	}
	b := newIssue("p", "/d", kDiverged, []string{"y"})
	if err := saveIssues(root, []Issue{b}, loadIssues(root)); err != nil {
		t.Fatal(err)
	}
	got := loadIssues(root)
	if len(got) != 1 || got[0].First != "2000-01-01 00:00" {
		t.Fatalf("first-seen 沒保留：%#v", got)
	}
	md, _ := os.ReadFile(statePath(root, "issues.md"))
	if !strings.Contains(string(md), "## p — 分歧（需要用戶決定）") {
		t.Fatalf("md:\n%s", md)
	}
	saveIssues(root, nil, got)
	if _, err := os.Stat(statePath(root, "issues.md")); !os.IsNotExist(err) {
		t.Fatal("全部解決後 issues.md 應刪除")
	}
}
