package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// git runs git in dir without terminal prompts, so parallel jobs never hang on a password.
func git(dir string, args ...string) (string, error) {
	return gitCtx(context.Background(), dir, args...)
}

func gitCtx(ctx context.Context, dir string, args ...string) (string, error) {
	// core.quotepath=false：中文檔名照原樣輸出，不被轉成 \346\226... 的跳脫形式
	cmd := exec.CommandContext(ctx, "git", append([]string{"-c", "core.quotepath=false", "-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.CombinedOutput()
	s := strings.TrimSpace(string(out))
	if err != nil {
		if ctx.Err() != nil {
			return s, errors.New("逾時")
		}
		if s == "" {
			return s, err
		}
		lines := strings.Split(s, "\n")
		return s, errors.New(strings.TrimSpace(lines[len(lines)-1]))
	}
	return s, nil
}

// gitInteractive runs git attached to the terminal (clone of a private meta repo may ask to sign in).
func gitInteractive(args ...string) error {
	cmd := exec.Command("git", args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

func isRepo(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, ".git"))
	return err == nil
}

func remoteURL(dir string) string {
	url, err := git(dir, "remote", "get-url", "origin")
	if err != nil || url == "" {
		return "-"
	}
	return url
}

func remoteExists(url string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_, err := gitCtx(ctx, ".", "ls-remote", "--heads", url)
	return err
}

// noRemoteRepo reports whether git's output says the remote repo itself is missing (GitHub
// answers the same without access). Network and sign-in failures do not count.
func noRemoteRepo(out string) bool {
	for _, l := range lines(strings.ToLower(out)) {
		if strings.Contains(l, "repository not found") ||
			(strings.HasPrefix(l, "fatal: repository '") && strings.HasSuffix(l, "' not found")) ||
			strings.Contains(l, "does not appear to be a git repository") {
			return true
		}
	}
	return false
}

// scanRepos lists repos under root: a first-level folder that is a repo, or else the
// repos one level inside it (a category folder). Inside every listed repo, child
// folders that are repos of their own (e.g. plugins in a marketplace repo that ignores
// them) are listed too, recursively. Hidden folders and submodules are skipped.
func scanRepos(root string) ([]string, error) {
	top, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var out []string
	add := func(dir, rel string) {
		out = append(out, rel)
		out = append(out, nestedRepos(dir, rel)...)
	}
	for _, d := range top {
		if !d.IsDir() || strings.HasPrefix(d.Name(), ".") {
			continue
		}
		p := filepath.Join(root, d.Name())
		if isRepo(p) {
			add(p, d.Name())
			continue
		}
		subs, err := os.ReadDir(p)
		if err != nil {
			continue
		}
		for _, s := range subs {
			sp := filepath.Join(p, s.Name())
			if s.IsDir() && !strings.HasPrefix(s.Name(), ".") && isRepo(sp) {
				add(sp, d.Name()+"/"+s.Name())
			}
		}
	}
	sort.Strings(out)
	return out, nil
}

// nestedRepos lists independent repos directly inside repo dir (and inside those).
func nestedRepos(dir, rel string) []string {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		p := filepath.Join(dir, e.Name())
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") || !isRepo(p) || isSubmodule(dir, e.Name()) {
			continue
		}
		r := rel + "/" + e.Name()
		out = append(out, r)
		out = append(out, nestedRepos(p, r)...)
	}
	return out
}

// isSubmodule reports whether name is a gitlink in repo dir: the parent clones it itself.
func isSubmodule(dir, name string) bool {
	out, err := git(dir, "ls-files", "--stage", "--", name)
	return err == nil && strings.HasPrefix(out, "160000 ")
}

// parentEntry returns the index of the deepest other entry that contains entries[i].
func parentEntry(entries []Entry, i int) int {
	best := -1
	for j, o := range entries {
		if j != i && strings.HasPrefix(entries[i].Path, o.Path+"/") &&
			(best < 0 || len(o.Path) > len(entries[best].Path)) {
			best = j
		}
	}
	return best
}

// --- 設定：記住最後一次 init / clone 的 meta repo ---

type config struct {
	Root string `json:"root"`
}

func configPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "mrepo", "config.json"), nil
}

func saveRoot(root string) {
	p, err := configPath()
	if err != nil {
		return
	}
	data, _ := json.MarshalIndent(config{Root: root}, "", "  ")
	if os.MkdirAll(filepath.Dir(p), 0o755) == nil {
		_ = os.WriteFile(p, append(data, '\n'), 0o644)
	}
}

func isMetaRoot(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, listFile))
	return err == nil && isRepo(dir)
}

func findRoot() (string, error) {
	if wd, err := os.Getwd(); err == nil {
		for d := wd; ; d = filepath.Dir(d) {
			if isMetaRoot(d) {
				return d, nil
			}
			if filepath.Dir(d) == d {
				break
			}
		}
	}
	if p, err := configPath(); err == nil {
		if data, err := os.ReadFile(p); err == nil {
			var c config
			if json.Unmarshal(data, &c) == nil && c.Root != "" && isMetaRoot(c.Root) {
				return c.Root, nil
			}
		}
	}
	return "", fmt.Errorf("找不到 meta repo：請在 meta repo 目錄內執行，或先 mrepo init <目錄> / mrepo clone <repo>")
}
