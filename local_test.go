package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNoRemoteRepo(t *testing.T) {
	for _, c := range []struct {
		out  string
		want bool
	}{
		{"remote: Repository not found.\nfatal: repository 'https://github.com/o/x.git/' not found", true},
		{"ERROR: Repository not found.\nfatal: Could not read from remote repository.", true},
		{"fatal: '/x/r.git' does not appear to be a git repository", true},
		{"fatal: unable to access 'https://github.com/o/x.git/': Could not resolve host: github.com", false},
		{"fatal: unable to access 'https://github.com/o/x.git/': The requested URL returned error: 403", false},
		{"fatal: could not read Username for 'https://github.com': terminal prompts disabled", false},
		{"git@github.com: Permission denied (publickey).\nfatal: Could not read from remote repository.", false},
	} {
		if got := noRemoteRepo(c.out); got != c.want {
			t.Errorf("%q = %v", c.out, got)
		}
	}
}

// 本機有、遠端沒有：只回報，檔案不動，不留待處理事項，並清掉舊的
func TestSyncLocalOnlyIsReported(t *testing.T) {
	root := t.TempDir()
	sh(t, root, "init", "-q")
	remote, _ := upstream(t)
	gone := filepath.Join(t.TempDir(), "gone.git")
	repo, plain, extra := filepath.Join(root, "repo"), filepath.Join(root, "plain"), filepath.Join(root, "extra")
	sh(t, root, "clone", "-q", remote, repo)
	sh(t, repo, "remote", "set-url", "origin", gone)
	write(t, filepath.Join(plain, "f.txt"), "f")
	write(t, filepath.Join(extra, "sub", "mine.txt"), "m") // 遠端沒有的子目錄
	write(t, filepath.Join(root, listFile),
		"repo\t"+gone+"\t\nplain\t"+gone+"\t\nextra\t"+remote+"\t\nmissing\t"+gone+"\t\n")
	old := []Issue{newIssue("repo", repo, kFetch, nil), newIssue("plain", plain, kAdoptFail, nil)}
	if err := saveIssues(root, old, nil); err != nil {
		t.Fatal(err)
	}

	if err := cmdSync(root, false, false, false, true); err != nil {
		t.Fatal(err)
	}
	if len(loadIssues(root)) != 2 || isRepo(extra) {
		t.Fatal("dry-run 不應改動")
	}
	if err := cmdSync(root, false, false, false, false); err != nil {
		t.Fatal(err)
	}
	// 本機沒有、又拉不到的 missing 仍要記錄
	if l := loadIssues(root); len(l) != 1 || l[0].Path != "missing" || l[0].Kind != kClone {
		t.Fatalf("issues = %#v", l)
	}
	if isRepo(plain) {
		t.Fatal("plain 不應留下 .git")
	}
	if !isRepo(extra) {
		t.Fatal("extra 應已接管")
	}
	for _, p := range []string{
		filepath.Join(plain, "f.txt"), filepath.Join(extra, "sub", "mine.txt"), filepath.Join(repo, "a.txt"),
	} {
		if _, err := os.Stat(p); err != nil {
			t.Fatal(err)
		}
	}

	// meta repo 本身的遠端找不到，仍是待處理事項
	if r := inspect(repo, ".", "", true, true); r.issue == nil || r.issue.Kind != kFetch {
		t.Fatalf("meta repo：%#v", r)
	}
}
