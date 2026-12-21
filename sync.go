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

	var todo []Entry
	skipped := map[string]int{}
	for _, e := range entries {
		if r := e.skipReason(all); r != "" {
			skipped[r]++
			continue
		}
		todo = append(todo, e)
	}

	var mu sync.Mutex
	ok := make([]bool, len(todo))
	jobs := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				e := todo[i]
				msg, err := syncOne(root, e)
				mu.Lock()
				if err != nil {
					fmt.Printf("✗ %s：%v\n", e.Path, err)
				} else {
					fmt.Printf("%s %s\n", msg, e.Path)
					ok[i] = true
				}
				mu.Unlock()
			}
		}()
	}
	for i := range todo {
		jobs <- i
	}
	close(jobs)
	wg.Wait()

	good := 0
	for _, b := range ok {
		if b {
			good++
		}
	}
	fmt.Printf("完成：成功 %d、失敗 %d", good, len(todo)-good)
	for r, n := range skipped {
		fmt.Printf("、略過 %s %d", r, n)
	}
	fmt.Println()
	if skipped["archived"] > 0 {
		fmt.Println("  （archived 要一起拉：mrepo sync --all）")
	}

	if install {
		for i, e := range todo {
			if ok[i] {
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
