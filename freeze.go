package main

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
)

type freezeReport struct {
	Added, Moved, Missing []string
	Total                 int
}

// freeze rescans root and rewrites repos.tsv. Entries that are not on this machine are
// kept (another device may hold them, or sync skipped them here) unless the same remote
// now sits at another path, which counts as a move.
func freeze(root string) (freezeReport, error) {
	var rep freezeReport
	old, err := readList(root)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return rep, err
	}
	paths, err := scanRepos(root)
	if err != nil {
		return rep, err
	}

	oldByPath := map[string]Entry{}
	for _, e := range old {
		oldByPath[e.Path] = e
	}
	local := map[string]string{} // path -> url
	pathByURL := map[string]string{}
	for _, p := range paths {
		url := remoteURL(filepath.Join(root, filepath.FromSlash(p)))
		local[p] = url
		if url != "-" {
			pathByURL[url] = p
		}
	}

	movedTo := map[string]Entry{} // new path -> old entry
	var out []Entry
	for _, e := range old {
		if _, ok := local[e.Path]; ok {
			continue
		}
		if np, ok := pathByURL[e.URL]; ok && e.URL != "-" {
			if _, existed := oldByPath[np]; !existed {
				movedTo[np] = e
				rep.Moved = append(rep.Moved, e.Path+" → "+np)
				continue
			}
		}
		rep.Missing = append(rep.Missing, e.Path)
		out = append(out, e)
	}
	for _, p := range paths {
		url := local[p]
		e, existed := oldByPath[p]
		fresh := !existed
		if m, ok := movedTo[p]; ok {
			e.Tags = m.Tags
		} else if !existed {
			rep.Added = append(rep.Added, p)
		}
		out = append(out, Entry{Path: p, URL: url, Tags: normalizeTags(e.Tags, p, url, fresh)})
	}
	rep.Total = len(out)
	return rep, writeList(root, out)
}

func printFreeze(rep freezeReport, entries []Entry) {
	fmt.Printf("✓ repos.tsv 已更新（%d 個 repo）\n", rep.Total)
	for _, p := range rep.Added {
		fmt.Println("  + 新登記：" + p)
	}
	for _, p := range rep.Moved {
		fmt.Println("  → 搬移：" + p)
	}
	for _, p := range rep.Missing {
		fmt.Println("  · 本機沒有，保留在清單：" + p + "（不要了就從 repos.tsv 刪掉該行）")
	}
	for _, e := range entries {
		if e.URL == "-" {
			fmt.Println("  ! 無 remote，其他裝置拉不到：" + e.Path)
		}
	}
}

func cmdFreeze(root string, push bool) error {
	rep, err := freeze(root)
	if err != nil {
		return err
	}
	entries, _ := readList(root)
	printFreeze(rep, entries)
	if !push {
		return nil
	}
	if _, err := git(root, "add", listFile); err != nil {
		return err
	}
	if out, _ := git(root, "status", "--porcelain", "--", listFile); out != "" {
		if _, err := git(root, "commit", "-q", "-m", "chore(repos): 更新 repos.tsv", "--", listFile); err != nil {
			return fmt.Errorf("commit 失敗：%v", err)
		}
		fmt.Println("✓ 已 commit repos.tsv")
	}
	return pushMeta(root)
}

func pushMeta(root string) error {
	if remoteURL(root) == "-" {
		fmt.Println("! meta repo 沒有 remote，未推送")
		return nil
	}
	if _, err := git(root, "push", "-q", "-u", "origin", "HEAD"); err != nil {
		return fmt.Errorf("推送 meta repo 失敗：%v", err)
	}
	fmt.Println("✓ 已推送 meta repo")
	return nil
}
