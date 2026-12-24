package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSyncPush(t *testing.T) {
	root := t.TempDir()
	sh(t, root, "init", "-q")
	list := ""
	remotes := map[string]string{}
	for _, n := range []string{"ahead", "behind", "diverged", "denied"} {
		remote, work := upstream(t)
		remotes[n] = remote
		d := filepath.Join(root, n)
		sh(t, root, "clone", "-q", remote, d)
		list += n + "\t" + remote + "\t\n"
		if n != "behind" {
			write(t, filepath.Join(d, "l.txt"), "l")
			sh(t, d, "add", "-A")
			sh(t, d, "commit", "-qm", "local")
		}
		if n == "behind" || n == "diverged" {
			write(t, filepath.Join(work, "r.txt"), "r")
			sh(t, work, "add", "-A")
			sh(t, work, "commit", "-qm", "remote")
			sh(t, work, "push", "-q", "origin", "HEAD:main")
		}
	}
	write(t, filepath.Join(root, "ahead", "wip.txt"), "wip") // 未提交：不推、也不動
	hook := filepath.Join(remotes["denied"], "hooks", "pre-receive")
	write(t, hook, "#!/bin/sh\nexit 1\n")
	if err := os.Chmod(hook, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(root, listFile), list)

	head := func(n string) string { return sh(t, filepath.Join(root, n), "rev-parse", "HEAD") }
	far := func(n string) string { return sh(t, remotes[n], "rev-parse", "main") }
	run := func(push, dry bool) {
		t.Helper()
		if err := cmdSync(root, false, false, push, dry); err != nil {
			t.Fatal(err)
		}
	}
	kinds := func() map[string]string {
		m := map[string]string{}
		for _, i := range loadIssues(root) {
			m[i.Path] = i.Kind
		}
		return m
	}

	aheadFar, divFar, divHead := far("ahead"), far("diverged"), head("diverged")
	run(true, true)
	run(false, false)
	if far("ahead") != aheadFar {
		t.Fatal("dry-run 或沒加 --push 時不應推送")
	}

	run(true, false)
	if far("ahead") != head("ahead") {
		t.Fatal("只領先的應推送")
	}
	if s := sh(t, filepath.Join(root, "ahead"), "status", "--porcelain"); s != "?? wip.txt" {
		t.Fatalf("未提交的檔案被動到：%q", s)
	}
	if far("behind") != head("behind") {
		t.Fatal("只落後的應 fast-forward")
	}
	if far("diverged") != divFar || head("diverged") != divHead {
		t.Fatal("分歧的不應推送或拉取")
	}
	if k := kinds(); len(k) != 2 || k["diverged"] != kDiverged || k["denied"] != kPush {
		t.Fatalf("issues = %v", k)
	}

	// 還沒推上去前，status 與不加 --push 的 sync 都要保留推送失敗的紀錄
	entries, _ := readList(root)
	if _, err := revalidateIssues(root, entries); err != nil || kinds()["denied"] != kPush {
		t.Fatalf("status 後紀錄遺失：%v %v", err, kinds())
	}
	run(false, false)
	if kinds()["denied"] != kPush {
		t.Fatal("sync 後紀錄遺失")
	}
	os.Remove(hook)
	run(true, false)
	if _, ok := kinds()["denied"]; ok || far("denied") != head("denied") {
		t.Fatal("推送成功後紀錄應消失")
	}
}
