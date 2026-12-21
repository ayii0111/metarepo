package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

const listFile = "repos.tsv"

const listHeader = "# 由 mrepo 管理。格式：路徑<TAB>remote<TAB>標籤（逗號分隔）；remote 為 - 代表僅本機\n" +
	"# 標籤：archived（預設不拉）/ local（不拉）/ mac-only / win-only / linux-only；手動加的標籤 freeze 會保留\n"

// Entry is one repo line of repos.tsv.
type Entry struct {
	Path string // slash-separated, relative to the meta repo root
	URL  string // "-" when the repo has no remote
	Tags []string
}

func (e Entry) hasTag(t string) bool {
	for _, x := range e.Tags {
		if x == t {
			return true
		}
	}
	return false
}

var osTag = map[string]string{"darwin": "mac-only", "windows": "win-only", "linux": "linux-only"}

// skipReason returns why sync leaves this entry alone on the current OS, or "" to sync it.
func (e Entry) skipReason(all bool) string {
	if e.URL == "-" || e.hasTag("local") {
		return "local"
	}
	if !all && e.hasTag("archived") {
		return "archived"
	}
	mine := osTag[runtime.GOOS]
	for _, t := range e.Tags {
		if strings.HasSuffix(t, "-only") && t != mine {
			return t
		}
	}
	return ""
}

func parseList(data string) []Entry {
	var out []Entry
	for _, line := range strings.Split(data, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
			continue
		}
		c := strings.Split(line, "\t")
		e := Entry{Path: strings.TrimSpace(c[0]), URL: "-"}
		if len(c) > 1 && strings.TrimSpace(c[1]) != "" {
			e.URL = strings.TrimSpace(c[1])
		}
		if len(c) > 2 {
			for _, t := range strings.Split(c[2], ",") {
				if t = strings.TrimSpace(t); t != "" {
					e.Tags = append(e.Tags, t)
				}
			}
		}
		out = append(out, e)
	}
	return out
}

func formatList(entries []Entry) string {
	sorted := append([]Entry(nil), entries...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Path < sorted[j].Path })
	var b strings.Builder
	b.WriteString(listHeader)
	for _, e := range sorted {
		fmt.Fprintf(&b, "%s\t%s\t%s\n", e.Path, e.URL, strings.Join(e.Tags, ","))
	}
	return b.String()
}

// readList returns an error wrapping os.ErrNotExist when the list is missing.
func readList(root string) ([]Entry, error) {
	data, err := os.ReadFile(filepath.Join(root, listFile))
	if err != nil {
		return nil, err
	}
	return parseList(string(data)), nil
}

func writeList(root string, entries []Entry) error {
	return os.WriteFile(filepath.Join(root, listFile), []byte(formatList(entries)), 0o644)
}

// normalizeTags keeps manual tags and keeps the automatic ones (archived, local) in step
// with the path and remote. fresh drops a carried-over archived tag (new or moved repo).
func normalizeTags(tags []string, path, url string, fresh bool) []string {
	var out []string
	seen := map[string]bool{}
	add := func(t string) {
		if !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	for _, t := range tags {
		if t == "local" || (fresh && t == "archived") {
			continue
		}
		add(t)
	}
	if strings.HasPrefix(path, "archived/") {
		add("archived")
	}
	if url == "-" {
		add("local")
	}
	return out
}
