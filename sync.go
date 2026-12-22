package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
)

const workers = 4

func cmdSync(root string, all, install bool) error {
	if remoteURL(root) != "-" {
		if _, err := git(root, "pull", "--ff-only", "-q"); err != nil {
			fmt.Println("! 更新 meta repo 失敗：", err)
		} else {
			fmt.Println("✓ meta repo 已更新")
		}
	}
	entries, err := readList(root)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%s 不存在：先執行 mrepo freeze", filepath.Join(root, listFile))
	}
	if err != nil {
		return err
	}

	// 巢狀 repo（例如市場 repo 底下的 plugin）要等上層 clone 好才能 clone，
	// 上層被略過時一起略過，因此依層級分批處理
	parent := make([]int, len(entries))
	level := make([]int, len(entries))
	for i := range entries {
		parent[i] = parentEntry(entries, i)
		for p := parent[i]; p >= 0; p = parentEntry(entries, p) {
			level[i]++
		}
	}
	reason := make([]string, len(entries))
	maxLevel := 0
	for i, e := range entries {
		reason[i] = e.skipReason(all)
		if level[i] > maxLevel {
			maxLevel = level[i]
		}
	}

	const (
		pending = iota
		done
		failed
	)
	state := make([]int, len(entries))
	skipped := map[string]int{}
	good, bad := 0, 0
	var mu sync.Mutex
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
			if p := parent[i]; p >= 0 && state[p] != done {
				state[i] = failed
				bad++
				fmt.Printf("✗ %s：上層 repo %s 沒有就緒，略過\n", entries[i].Path, entries[parent[i]].Path)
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
					msg, err := syncOne(root, entries[i])
					mu.Lock()
					if err != nil {
						state[i] = failed
						bad++
						fmt.Printf("✗ %s：%v\n", entries[i].Path, err)
					} else {
						state[i] = done
						good++
						fmt.Printf("%s %s\n", msg, entries[i].Path)
					}
					mu.Unlock()
				}
			}()
		}
		for _, i := range wave {
			jobs <- i
		}
		close(jobs)
		wg.Wait()
	}

	fmt.Printf("完成：成功 %d、失敗 %d", good, bad)
	for r, n := range skipped {
		fmt.Printf("、略過 %s %d", r, n)
	}
	fmt.Println()
	if skipped["archived"] > 0 {
		fmt.Println("  （archived 要一起拉：mrepo sync --all）")
	}

	if install {
		for i, e := range entries {
			if state[i] == done {
				runInstall(filepath.Join(root, filepath.FromSlash(e.Path)), e.Path)
			}
		}
	}
	warnUnregistered(root, entries)
	return nil
}

func syncOne(root string, e Entry) (string, error) {
	dest := filepath.Join(root, filepath.FromSlash(e.Path))
	if isRepo(dest) {
		if _, err := git(dest, "pull", "--ff-only", "-q"); err != nil {
			return "", fmt.Errorf("pull 失敗（%v）", err)
		}
		return "↻", nil
	}
	if ents, err := os.ReadDir(dest); err == nil {
		for _, e := range ents {
			if e.Name() != ".DS_Store" && e.Name() != "Thumbs.db" {
				return "", fmt.Errorf("目錄已存在、不是 repo 且不是空的，請先移走 %s 再 sync", dest)
			}
		}
		for _, e := range ents { // 只剩系統雜檔：清掉後 clone 進去
			_ = os.Remove(filepath.Join(dest, e.Name()))
		}
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return "", err
	}
	if _, err := git(root, "clone", "-q", e.URL, dest); err != nil {
		return "", fmt.Errorf("clone 失敗（%v）", err)
	}
	return "⇣", nil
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
