package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

const workers = 4

// cmdSync never merges or overwrites: a repo either fast-forwards, gets cloned or adopted,
// or is left untouched with an issue written to .mrepo/issues.md. dry only fetches.
// With push, a repo strictly ahead of its upstream is pushed after that check.
func cmdSync(root string, all, install, push, dry bool) error {
	if dry {
		fmt.Println("（--dry-run：只 fetch 與檢查，不改動任何檔案、不推送，也不寫紀錄）")
	}
	var mu sync.Mutex
	var fresh []Issue
	processed := map[string]bool{}
	unpushed := map[string]bool{}
	counts := map[outcome]int{}
	show := func(path string, r result) {
		mu.Lock()
		defer mu.Unlock()
		counts[r.kind]++
		processed[path] = true
		unpushed[path] = r.issue == nil && r.ahead > 0
		if r.issue != nil {
			fresh = append(fresh, *r.issue)
		}
		name := path
		if path == "." {
			name = "(meta repo)"
		}
		switch r.kind {
		case oSame:
			if r.msg != "" {
				fmt.Printf("· %s：%s\n", name, r.msg)
			}
		case oUpdated:
			fmt.Printf("↻ %s：%s\n", name, r.msg)
		case oPushed:
			fmt.Printf("⇡ %s：%s\n", name, r.msg)
		case oCloned:
			fmt.Printf("⇣ %s\n", name)
		case oAdopted:
			fmt.Printf("⊕ %s：%s\n", name, r.msg)
		case oWould:
			fmt.Printf("→ %s：%s\n", name, r.msg)
		case oIssue:
			if dry {
				fmt.Printf("! %s：%s（實際執行時不會動它，會記錄）\n", name, r.msg)
			} else {
				fmt.Printf("! %s：%s（未動，已記錄）\n", name, r.msg)
			}
		case oLocal:
			fmt.Printf("· %s：%s，未動\n", name, r.msg)
		case oFailed:
			fmt.Printf("✗ %s：%s\n", name, r.msg)
		}
	}

	if remoteURL(root) != "-" {
		r := inspect(root, ".", "", !dry, true)
		if push {
			r = pushAhead(root, ".", r, dry)
		}
		show(".", r)
	}
	entries, err := readList(root)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%s 不存在：先執行 mrepo freeze", filepath.Join(root, listFile))
	}
	if err != nil {
		return err
	}

	// 巢狀 repo（例如市場 repo 底下的 plugin）要等上層就緒才能處理，
	// 上層被略過時一起略過，因此依層級分批
	parent := make([]int, len(entries))
	level := make([]int, len(entries))
	maxLevel := 0
	for i := range entries {
		parent[i] = parentEntry(entries, i)
		for p := parent[i]; p >= 0; p = parentEntry(entries, p) {
			level[i]++
		}
		maxLevel = max(maxLevel, level[i])
	}
	reason := make([]string, len(entries))
	for i, e := range entries {
		reason[i] = e.skipReason(all)
	}
	ready := make([]bool, len(entries))
	skipped := map[string]int{}
	for lv := 0; lv <= maxLevel; lv++ {
		var wave []int
		for i := range entries {
			if level[i] != lv {
				continue
			}
			if p := parent[i]; p >= 0 && reason[p] != "" && reason[i] == "" {
				reason[i] = reason[p] // 上層沒拉，裡面的也不拉
			}
			if reason[i] != "" {
				skipped[reason[i]]++
				continue
			}
			if p := parent[i]; p >= 0 && !ready[p] {
				fmt.Printf("✗ %s：上層 repo %s 沒有就緒，略過\n", entries[i].Path, entries[p].Path)
				counts[oFailed]++
				continue
			}
			wave = append(wave, i)
		}
		jobs := make(chan int)
		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := range jobs {
					r := syncOne(root, entries[i], push, dry)
					ready[i] = r.kind != oFailed &&
						(r.kind != oLocal || isRepo(filepath.Join(root, filepath.FromSlash(entries[i].Path))))
					show(entries[i].Path, r)
				}
			}()
		}
		for _, i := range wave {
			jobs <- i
		}
		close(jobs)
		wg.Wait()
	}

	if dry {
		fmt.Printf("預覽：會 clone／接管／更新／推送 %d、需處理 %d、失敗 %d、無變更 %d",
			counts[oWould], counts[oIssue], counts[oFailed], counts[oSame])
	} else {
		fmt.Printf("完成：clone %d、接管 %d、更新 %d、推送 %d、無變更 %d、待處理 %d、失敗 %d",
			counts[oCloned], counts[oAdopted], counts[oUpdated], counts[oPushed], counts[oSame], counts[oIssue], counts[oFailed])
	}
	if n := counts[oLocal]; n > 0 {
		fmt.Printf("、遠端找不到 %d", n)
	}
	for r, n := range skipped {
		fmt.Printf("、略過 %s %d", r, n)
	}
	fmt.Println()
	if skipped["archived"] > 0 {
		fmt.Println("  （archived 要一起拉：mrepo sync --all）")
	}

	if !dry {
		old := loadIssues(root)
		list := fresh
		for _, o := range old { // 這次沒處理到的 repo，舊紀錄保留；推送失敗的保留到推上去為止
			if o.Kind != kAdopt && (!processed[o.Path] || (o.Kind == kPush && unpushed[o.Path])) {
				list = append(list, o)
			}
		}
		list = append(list, adoptIssues(root)...)
		if err := saveIssues(root, list, old); err != nil {
			return err
		}
		printIssueSummary(root, list)
	}

	if install && !dry {
		for i, e := range entries {
			if ready[i] && reason[i] == "" {
				runInstall(filepath.Join(root, filepath.FromSlash(e.Path)), e.Path)
			}
		}
	}
	warnUnregistered(root, entries)
	return nil
}

func printIssueSummary(root string, list []Issue) {
	if len(list) == 0 {
		return
	}
	need := 0
	for _, i := range list {
		if i.NeedUser {
			need++
		}
	}
	fmt.Printf("! 待處理事項 %d 項（需要你決定 %d 項），已寫入：%s\n", len(list), need, statePath(root, "issues.md"))
}

func syncOne(root string, e Entry, push, dry bool) result {
	dest := filepath.Join(root, filepath.FromSlash(e.Path))
	if isRepo(dest) {
		r := inspect(dest, e.Path, e.URL, !dry, true)
		if push {
			r = pushAhead(dest, e.Path, r, dry)
		}
		return r
	}
	if dirState(dest) == 2 {
		if dry {
			if out, err := git(root, "ls-remote", "--heads", e.URL); err != nil && noRemoteRepo(out) {
				return result{kind: oLocal, msg: errNoRemote.Error()}
			}
			return result{kind: oWould, msg: "目錄已存在：將就地接管（不覆蓋，只補缺少的檔案）"}
		}
		rec, err := adopt(dest, e.URL)
		if errors.Is(err, errNoRemote) {
			return result{kind: oLocal, msg: err.Error()}
		}
		if err != nil {
			i := newIssue(e.Path, dest, kAdoptFail, []string{"目錄已存在，接管失敗（已還原，檔案未被改動）：" + err.Error()})
			return result{kind: oFailed, msg: "接管失敗：" + err.Error(), issue: &i}
		}
		recordAdopt(root, e.Path, rec)
		msg := "目錄已存在，已就地接管"
		if n := len(rec.Differ); n > 0 {
			msg += fmt.Sprintf("（%d 個檔案與遠端不同，保留原樣，見紀錄）", n)
		}
		if n := len(rec.LocalOnly); n > 0 {
			msg += fmt.Sprintf("（只有本機有的檔案 %d 個，保留原樣：%s）", n, strings.Join(capList(rec.LocalOnly, 5), "、"))
		}
		return result{kind: oAdopted, msg: msg}
	}
	if dry {
		return result{kind: oWould, msg: "將 clone"}
	}
	clearJunk(dest)
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return result{kind: oFailed, msg: err.Error()}
	}
	if _, err := git(root, "clone", "-q", e.URL, dest); err != nil {
		i := newIssue(e.Path, dest, kClone, []string{err.Error()})
		return result{kind: oFailed, msg: "clone 失敗：" + err.Error(), issue: &i}
	}
	return result{kind: oCloned}
}

func runInstall(dir, name string) {
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		if _, err := os.Stat(filepath.Join(dir, "install.ps1")); err != nil {
			return
		}
		cmd = exec.Command("powershell", "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", "install.ps1")
	} else {
		if _, err := os.Stat(filepath.Join(dir, "install.sh")); err != nil {
			return
		}
		cmd = exec.Command("sh", "install.sh")
	}
	fmt.Printf("⚙ 安裝 %s\n", name)
	cmd.Dir = dir
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		fmt.Printf("! %s 安裝失敗：%v\n", name, err)
	}
}

func warnUnregistered(root string, entries []Entry) {
	listed := map[string]bool{}
	for _, e := range entries {
		listed[e.Path] = true
	}
	paths, _ := scanRepos(root)
	for _, p := range paths {
		if !listed[p] {
			fmt.Printf("! 本機有但未登記：%s（執行 mrepo freeze --push）\n", p)
		}
	}
}
