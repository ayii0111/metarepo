package main

import (
	"fmt"
	"path/filepath"
	"strconv"
	"sync"
)

func cmdStatus(root string, offline bool) error {
	entries, _ := readList(root)
	listed := map[string]Entry{}
	for _, e := range entries {
		listed[e.Path] = e
	}
	paths, err := scanRepos(root)
	if err != nil {
		return err
	}
	local := map[string]bool{}
	issues := 0

	report := func(name, dir string, hasRemote bool) {
		var probs []string
		if out, _ := git(dir, "status", "--porcelain"); out != "" {
			probs = append(probs, "未提交 "+strconv.Itoa(countLines(out)))
		}
		if hasRemote {
			n, err := git(dir, "rev-list", "--count", "@{u}..HEAD")
			switch {
			case err != nil:
				probs = append(probs, "無 upstream")
			case n != "0":
				probs = append(probs, "未推送 "+n)
			}
		}
		if len(probs) > 0 {
			issues++
			fmt.Printf("! %-45s %v\n", name, probs)
		}
	}

	report("(meta repo)", root, remoteURL(root) != "-")
	for _, p := range paths {
		local[p] = true
		e, ok := listed[p]
		report(p, filepath.Join(root, filepath.FromSlash(p)), !ok || e.URL != "-")
	}
	for _, p := range paths {
		if _, ok := listed[p]; !ok {
			issues++
			fmt.Printf("! %-45s 未登記（mrepo freeze --push）\n", p)
		}
	}
	for _, e := range entries {
		if e.URL == "-" {
			fmt.Printf("· %-45s 無 remote，僅本機\n", e.Path)
		} else if !local[e.Path] && e.skipReason(false) == "" {
			fmt.Printf("· %-45s 清單有、本機沒有（mrepo sync）\n", e.Path)
		}
	}

	if !offline {
		var mu sync.Mutex
		var wg sync.WaitGroup
		sem := make(chan struct{}, 8)
		for _, e := range entries {
			if e.URL == "-" {
				continue
			}
			wg.Add(1)
			go func(e Entry) {
				defer wg.Done()
				sem <- struct{}{}
				err := remoteExists(e.URL)
				<-sem
				if err != nil {
					mu.Lock()
					issues++
					fmt.Printf("✗ %-45s remote 不存在或無法存取：%s\n", e.Path, e.URL)
					mu.Unlock()
				}
			}(e)
		}
		wg.Wait()
	}

	if issues == 0 {
		fmt.Printf("✓ %d 個 repo 都已提交、已推送、已登記\n", len(paths))
	}
	return nil
}

func countLines(s string) int {
	n := 1
	for _, c := range s {
		if c == '\n' {
			n++
		}
	}
	return n
}
