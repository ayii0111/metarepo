package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

type outcome int

const (
	oSame    outcome = iota // 已是最新（msg 可能附「領先 N」）
	oUpdated                // fast-forward 更新
	oCloned
	oAdopted
	oPushed // sync --push：已推送
	oWould  // --dry-run：會有變更
	oIssue  // 不動，留下待處理事項
	oFailed // clone / 接管失敗：目錄沒有就緒
	oLocal  // 本機有、遠端找不到：只回報，不留待處理事項
)

var errNoRemote = errors.New("本機有、遠端找不到（不存在或沒有權限）")

type result struct {
	kind  outcome
	msg   string
	issue *Issue
	ahead int // 只領先遠端時，還沒推送的 commit 數
}

func lines(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimRight(l, "\r"); l != "" {
			out = append(out, l)
		}
	}
	return out
}

var schemeRe = regexp.MustCompile(`^[a-z+]+://`)

// normURL makes https / ssh / scp-style forms of the same remote compare equal.
func normURL(u string) string {
	u = strings.ToLower(strings.TrimSpace(u))
	u = strings.TrimSuffix(strings.TrimSuffix(u, "/"), ".git")
	u = schemeRe.ReplaceAllString(u, "")
	if at := strings.Index(u, "@"); at >= 0 && at < strings.IndexAny(u+"/", "/:") {
		u = u[at+1:]
	}
	if c := strings.Index(u, ":"); c > 0 && !strings.Contains(u[:c], "/") {
		u = u[:c] + "/" + u[c+1:]
	}
	return u
}

// inspect checks an existing repo against its remote and, when apply is set, fast-forwards
// it. It never merges or touches local changes: anything else becomes an issue.
func inspect(dir, path, wantURL string, apply, fetch bool) result {
	issue := func(kind string, detail ...string) result {
		i := newIssue(path, dir, kind, detail)
		return result{kind: oIssue, msg: kind, issue: &i}
	}
	if wantURL != "" && wantURL != "-" {
		if have := remoteURL(dir); normURL(have) != normURL(wantURL) {
			return issue(kRemote, "本機 origin："+have, "清單上："+wantURL, "為避免拉錯內容，這個 repo 本次沒有更新")
		}
	}
	if fetch {
		if out, err := git(dir, "fetch", "-q", "origin"); err != nil {
			if path != "." && noRemoteRepo(out) {
				return result{kind: oLocal, msg: errNoRemote.Error()}
			}
			return issue(kFetch, err.Error())
		}
	}
	if _, err := git(dir, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{u}"); err != nil {
		br, _ := git(dir, "branch", "--show-current")
		if br == "" {
			br = "（detached HEAD）"
		}
		return issue(kNoUpstream, "目前分支 "+br+" 沒有設定追蹤的遠端分支，無法判斷新舊")
	}
	counts, err := git(dir, "rev-list", "--left-right", "--count", "HEAD...@{u}")
	if err != nil {
		return issue(kNoUpstream, err.Error())
	}
	f := strings.Fields(counts)
	ahead, _ := strconv.Atoi(f[0])
	behind, _ := strconv.Atoi(f[1])
	if behind == 0 {
		if ahead > 0 {
			return result{kind: oSame, msg: fmt.Sprintf("領先 %d 個 commit（未推送）", ahead), ahead: ahead}
		}
		return result{kind: oSame}
	}
	if ahead > 0 {
		return issue(kDiverged, fmt.Sprintf("本機領先 %d、落後 %d 個 commit：兩邊都有新東西，未自動合併", ahead, behind))
	}
	if overlap := blockingFiles(dir); len(overlap) > 0 {
		d := []string{fmt.Sprintf("遠端有 %d 個新 commit，但本機未提交的修改動到同樣的檔案，未更新：", behind)}
		return issue(kBlocked, append(d, capList(overlap, 30)...)...)
	}
	if !apply {
		return result{kind: oWould, msg: fmt.Sprintf("將更新 %d 個 commit", behind)}
	}
	if _, err := git(dir, "merge", "--ff-only", "-q", "@{u}"); err != nil {
		return issue(kBlocked, "fast-forward 失敗："+err.Error())
	}
	return result{kind: oUpdated, msg: fmt.Sprintf("更新 %d 個 commit", behind)}
}

// pushAhead pushes a repo that inspect found strictly ahead of its upstream; any other
// result passes through. It never forces and only sends existing commits, to the tracked
// branch on origin.
func pushAhead(dir, path string, r result, dry bool) result {
	if r.kind != oSame || r.ahead == 0 {
		return r
	}
	fail := func(detail string) result {
		i := newIssue(path, dir, kPush, []string{fmt.Sprintf("領先 %d 個 commit，沒有推送成功：%s", r.ahead, detail)})
		return result{kind: oIssue, msg: kPush, issue: &i, ahead: r.ahead}
	}
	br, _ := git(dir, "branch", "--show-current")
	remote, _ := git(dir, "config", "branch."+br+".remote")
	ref, _ := git(dir, "config", "branch."+br+".merge")
	if remote != "origin" || ref == "" {
		return fail("目前分支 " + br + " 追蹤的不是 origin 上的分支")
	}
	note := ""
	if out, _ := git(dir, "status", "--porcelain"); out != "" {
		note = fmt.Sprintf("（另有 %d 個檔案未提交，不會推送）", countLines(out))
	}
	if dry {
		return result{kind: oWould, msg: fmt.Sprintf("將推送 %d 個 commit%s", r.ahead, note), ahead: r.ahead}
	}
	if out, err := git(dir, "push", "-q", "origin", "HEAD:"+ref); err != nil {
		var why []string // git 的最後一行常只是提示，留下真正的原因
		for _, l := range lines(out) {
			if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "hint:") {
				why = append(why, l)
			}
		}
		if len(why) == 0 {
			why = []string{err.Error()}
		}
		return fail(strings.Join(why, " / "))
	}
	return result{kind: oPushed, msg: fmt.Sprintf("推送 %d 個 commit%s", r.ahead, note)}
}

// blockingFiles lists local changes (modified or untracked) to files the incoming commits touch.
func blockingFiles(dir string) []string {
	incoming, _ := git(dir, "diff", "--name-only", "HEAD", "@{u}")
	if incoming == "" {
		return nil
	}
	in := map[string]bool{}
	for _, l := range lines(incoming) {
		in[l] = true
	}
	mod, _ := git(dir, "diff", "--name-only", "HEAD")
	untracked, _ := git(dir, "ls-files", "--others", "--exclude-standard")
	var out []string
	for _, l := range append(lines(mod), lines(untracked)...) {
		if in[l] {
			out = append(out, l)
		}
	}
	return out
}

// --- 就地接管：目錄已存在、不是 repo 也不是空的 ---

type adoptRec struct {
	Time      string   `json:"time"`
	Differ    []string `json:"differ"`
	LocalOnly []string `json:"local_only"`
}

// adopt turns an existing folder into a clone of url without overwriting anything:
// the index and branch follow the remote, files missing locally are restored, and files
// that differ stay as they are (they show up as local modifications).
func adopt(dir, url string) (adoptRec, error) {
	rec := adoptRec{Time: nowStr()}
	rollback := func(err error) (adoptRec, error) {
		_ = os.RemoveAll(filepath.Join(dir, ".git"))
		return rec, err
	}
	if _, err := git(dir, "init", "-q"); err != nil {
		return rec, err
	}
	if _, err := git(dir, "remote", "add", "origin", url); err != nil {
		return rollback(err)
	}
	if out, err := git(dir, "fetch", "-q", "origin"); err != nil {
		if noRemoteRepo(out) {
			return rollback(errNoRemote)
		}
		return rollback(fmt.Errorf("fetch 失敗：%v", err))
	}
	_, _ = git(dir, "remote", "set-head", "origin", "-a")
	head, err := git(dir, "symbolic-ref", "--short", "refs/remotes/origin/HEAD")
	if err != nil {
		return rollback(errors.New("遠端沒有預設分支（可能是空的 repo）"))
	}
	br := strings.TrimPrefix(head, "origin/")
	for _, args := range [][]string{
		{"symbolic-ref", "HEAD", "refs/heads/" + br},
		{"reset", "-q", head}, // mixed：只動 index 與分支，不碰檔案
		{"branch", "-q", "--set-upstream-to=" + head},
	} {
		if _, err := git(dir, args...); err != nil {
			return rollback(err)
		}
	}
	missing := lines(must(git(dir, "ls-files", "--deleted")))
	for len(missing) > 0 {
		n := min(len(missing), 200)
		if _, err := git(dir, append([]string{"checkout", "--"}, missing[:n]...)...); err != nil {
			return rec, fmt.Errorf("補上缺少的檔案失敗：%v", err)
		}
		missing = missing[n:]
	}
	rec.Differ = lines(must(git(dir, "diff", "--name-only")))
	rec.LocalOnly = localOnly(dir)
	return rec, nil
}

func must(s string, _ error) string { return s }

// localOnly lists untracked files, leaving out nested repos (listed on their own).
func localOnly(dir string) []string {
	var out []string
	for _, l := range lines(must(git(dir, "ls-files", "--others", "--exclude-standard"))) {
		if !strings.HasSuffix(l, "/") {
			out = append(out, l)
		}
	}
	return out
}

func loadAdopted(root string) map[string]adoptRec {
	m := map[string]adoptRec{}
	if data, err := os.ReadFile(statePath(root, "adopted.json")); err == nil {
		_ = json.Unmarshal(data, &m)
	}
	return m
}

func saveAdopted(root string, m map[string]adoptRec) {
	p := statePath(root, "adopted.json")
	if len(m) == 0 {
		_ = os.Remove(p)
		return
	}
	if os.MkdirAll(filepath.Dir(p), 0o755) == nil {
		data, _ := json.MarshalIndent(m, "", "  ")
		_ = os.WriteFile(p, append(data, '\n'), 0o644)
	}
}

// recordAdopt keeps only folders with differing files: local-only files are just reported.
func recordAdopt(root, path string, rec adoptRec) {
	m := loadAdopted(root)
	if len(rec.Differ) == 0 {
		delete(m, path)
	} else {
		m[path] = rec
	}
	saveAdopted(root, m)
}

// adoptIssues rechecks every adopted folder: a file stops counting once it matches HEAD
// (remote version taken, or local version committed). Local-only files are listed for
// reference and never keep the issue open.
func adoptIssues(root string) []Issue {
	m := loadAdopted(root)
	var out []Issue
	for path, rec := range m {
		dir := filepath.Join(root, filepath.FromSlash(path))
		if path == "." {
			dir = root
		}
		if !isRepo(dir) {
			delete(m, path)
			continue
		}
		differ := intersect(rec.Differ, lines(must(git(dir, "diff", "--name-only", "HEAD"))))
		local := intersect(rec.LocalOnly, localOnly(dir))
		if len(differ) == 0 {
			delete(m, path)
			continue
		}
		m[path] = adoptRec{Time: rec.Time, Differ: differ, LocalOnly: local}
		d := []string{"接管時間：" + rec.Time + "（目錄原本就存在，沒有覆蓋任何檔案，只補上缺少的）"}
		d = append(d, fmt.Sprintf("與遠端內容不同、保留本機版本的檔案 %d 個：", len(differ)))
		d = append(d, capList(differ, 30)...)
		if len(local) > 0 {
			d = append(d, fmt.Sprintf("只有本機有的檔案 %d 個（僅供參考，不需處理）：", len(local)))
			d = append(d, capList(local, 30)...)
		}
		i := newIssue(path, dir, kAdopt, d)
		i.First = rec.Time
		out = append(out, i)
	}
	saveAdopted(root, m)
	return out
}

func intersect(want, have []string) []string {
	h := map[string]bool{}
	for _, x := range have {
		h[x] = true
	}
	var out []string
	for _, x := range want {
		if h[x] {
			out = append(out, x)
		}
	}
	return out
}

// dirState: 0 = missing, 1 = empty (or only OS junk files), 2 = has content.
func dirState(dir string) int {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	for _, e := range ents {
		if e.Name() != ".DS_Store" && e.Name() != "Thumbs.db" {
			return 2
		}
	}
	return 1
}

func clearJunk(dir string) {
	for _, n := range []string{".DS_Store", "Thumbs.db"} {
		_ = os.Remove(filepath.Join(dir, n))
	}
}
