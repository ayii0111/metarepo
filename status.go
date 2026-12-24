package main

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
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
			counts, err := git(dir, "rev-list", "--left-right", "--count", "HEAD...@{u}")
			if f := strings.Fields(counts); err != nil || len(f) != 2 {
				probs = append(probs, "無 upstream")
			} else {
				if f[0] != "0" {
					probs = append(probs, "未推送 "+f[0])
				}
				if f[1] != "0" {
					probs = append(probs, "落後 "+f[1]+"（依上次 fetch，mrepo sync 更新）")
				}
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

	pending, err := revalidateIssues(root, entries)
	if err != nil {
		return err
	}
	printIssueSummary(root, pending)
	if issues == 0 && len(pending) == 0 {
		fmt.Printf("✓ %d 個 repo 都已提交、已推送、已登記\n", len(paths))
	}
	return nil
}

// revalidateIssues rechecks recorded issues without network access and drops the
// resolved ones. Fetch / clone failures can only be confirmed by the next sync.
func revalidateIssues(root string, entries []Entry) ([]Issue, error) {
	old := loadIssues(root)
	url := map[string]string{}
	for _, e := range entries {
		url[e.Path] = e.URL
	}
	var list []Issue
	seen := map[string]bool{}
	for _, o := range old {
		if o.Kind == kAdopt || seen[o.Path] {
			continue
		}
		dir := filepath.Join(root, filepath.FromSlash(o.Path))
		if o.Path == "." {
			dir = root
		}
		switch o.Kind {
		case kClone, kAdoptFail:
			if !isRepo(dir) {
				list = append(list, o)
			}
		case kFetch:
			list = append(list, o)
		default:
			if !isRepo(dir) {
				continue
			}
			seen[o.Path] = true
			if r := inspect(dir, o.Path, url[o.Path], false, false); r.issue != nil {
				list = append(list, *r.issue)
			} else if o.Kind == kPush && r.ahead > 0 { // 還沒推上去
				list = append(list, o)
			}
		}
	}
	list = append(list, adoptIssues(root)...)
	return list, saveIssues(root, list, old)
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
