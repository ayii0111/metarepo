package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// 待處理事項：sync 無法當下處理好的情況，寫進 <meta repo>/.mrepo/issues.md（給人與 agent 看）
// 與 issues.json（給 mrepo 重新檢查用）。每次 sync / status 重新檢查並改寫：已解決的自動消失。
// .mrepo/ 被 meta repo 的 .gitignore（/*/）排除，只屬於這台裝置。

const stateDir = ".mrepo"

const (
	kDiverged   = "分歧"
	kBlocked    = "未提交修改擋住更新"
	kRemote     = "remote 不一致"
	kNoUpstream = "沒有追蹤的遠端分支"
	kFetch      = "fetch 失敗"
	kClone      = "clone 失敗"
	kPush       = "推送失敗"
	kAdopt      = "接管差異"
	kAdoptFail  = "接管失敗"
)

type Issue struct {
	Path     string   `json:"path"`
	Kind     string   `json:"kind"`
	Dir      string   `json:"dir"`
	Detail   []string `json:"detail"`
	Options  []string `json:"options"`
	NeedUser bool     `json:"need_user"`
	First    string   `json:"first"`
}

func (i Issue) key() string { return i.Path + "|" + i.Kind }

func statePath(root, name string) string { return filepath.Join(root, stateDir, name) }

func nowStr() string { return time.Now().Format("2006-01-02 15:04") }

func loadIssues(root string) []Issue {
	var list []Issue
	if data, err := os.ReadFile(statePath(root, "issues.json")); err == nil {
		_ = json.Unmarshal(data, &list)
	}
	return list
}

// saveIssues writes both files, carrying each issue's first-seen time over from old.
// With nothing left, both files are removed.
func saveIssues(root string, list, old []Issue) error {
	first := map[string]string{}
	for _, o := range old {
		first[o.key()] = o.First
	}
	for i := range list {
		if f := first[list[i].key()]; f != "" {
			list[i].First = f
		} else if list[i].First == "" {
			list[i].First = nowStr()
		}
	}
	sort.SliceStable(list, func(a, b int) bool {
		if list[a].NeedUser != list[b].NeedUser {
			return list[a].NeedUser
		}
		return list[a].Path < list[b].Path
	})
	jp, mp := statePath(root, "issues.json"), statePath(root, "issues.md")
	if len(list) == 0 {
		_ = os.Remove(jp)
		_ = os.Remove(mp)
		return nil
	}
	if err := os.MkdirAll(filepath.Join(root, stateDir), 0o755); err != nil {
		return err
	}
	data, _ := json.MarshalIndent(list, "", "  ")
	if err := os.WriteFile(jp, append(data, '\n'), 0o644); err != nil {
		return err
	}
	return os.WriteFile(mp, []byte(renderIssues(list)), 0o644)
}

func renderIssues(list []Issue) string {
	need := 0
	for _, i := range list {
		if i.NeedUser {
			need++
		}
	}
	var b strings.Builder
	b.WriteString("# 同步待處理事項（本機）\n")
	b.WriteString("<!-- 由 mrepo 產生，不要手動編輯：每次 mrepo sync / mrepo status 會重新檢查並改寫，已解決的項目自動消失、全部解決後本檔刪除。\n")
	b.WriteString("     處理方式：逐項看「狀況」與「選項」，需要用戶決定的項目先問用戶；處理完執行 mrepo status 確認。 -->\n\n")
	fmt.Fprintf(&b, "更新時間：%s · 共 %d 項（需要用戶決定 %d 項）\n", nowStr(), len(list), need)
	for _, i := range list {
		tag := "可直接處理"
		if i.NeedUser {
			tag = "需要用戶決定"
		}
		name := i.Path
		if name == "." {
			name = "(meta repo)"
		}
		fmt.Fprintf(&b, "\n## %s — %s（%s）\n", name, i.Kind, tag)
		fmt.Fprintf(&b, "- 首次發現：%s\n", i.First)
		fmt.Fprintf(&b, "- 目錄：`%s`\n", i.Dir)
		if len(i.Detail) > 0 {
			b.WriteString("- 狀況：\n")
			for _, d := range i.Detail {
				if strings.HasPrefix(d, "`") || strings.HasPrefix(d, "…") { // 檔案清單縮排在說明之下
					b.WriteString("    - " + d + "\n")
				} else {
					b.WriteString("  - " + d + "\n")
				}
			}
		}
		if len(i.Options) > 0 {
			b.WriteString("- 選項（在上述目錄執行）：\n")
			for n, o := range i.Options {
				fmt.Fprintf(&b, "  %d. %s\n", n+1, o)
			}
		}
	}
	return b.String()
}

// capList shows at most n items, then a count of the rest.
func capList(items []string, n int) []string {
	var out []string
	for i, s := range items {
		if i == n {
			out = append(out, fmt.Sprintf("…另 %d 個", len(items)-n))
			break
		}
		out = append(out, "`"+s+"`")
	}
	return out
}

func newIssue(path, dir, kind string, detail []string) Issue {
	i := Issue{Path: path, Kind: kind, Dir: dir, Detail: detail, NeedUser: true}
	switch kind {
	case kDiverged:
		i.Options = []string{
			"先看兩邊各自的 commit：`git log --oneline --left-right HEAD...@{u}`",
			"保留兩邊（多數情況選這個）：`git pull --rebase`，有衝突時逐檔解決後 `git rebase --continue`，再 `git push`",
			"以遠端為準，捨棄本機的 commit：`git reset --hard @{u}` ⚠ 本機 commit 會消失",
			"以本機為準，覆蓋遠端：`git push --force-with-lease` ⚠ 遠端 commit 會消失",
		}
	case kBlocked:
		i.Options = []string{
			"先比較：`git diff` 看本機修改，`git diff HEAD @{u}` 看遠端的更新",
			"暫存本機修改再更新：`git stash`、`git merge --ff-only @{u}`、`git stash pop`（pop 若衝突，逐檔解決）",
			"保留本機修改：先 commit，再 `git pull --rebase` 合併",
			"捨棄本機修改：`git checkout -- <檔案>`（未追蹤的檔案直接刪除）⚠ 修改會消失，之後重跑 `mrepo sync`",
		}
	case kRemote:
		i.Options = []string{
			"清單是對的、本機 remote 錯了：`git remote set-url origin <清單上的網址>`",
			"本機是對的、清單過時：到 meta repo 執行 `mrepo freeze --push` 以本機為準更新清單",
		}
	case kNoUpstream:
		i.NeedUser = false
		i.Options = []string{
			"遠端已有同名分支：`git branch -u origin/<分支>`",
			"遠端還沒有：`git push -u origin HEAD`",
		}
	case kFetch, kClone, kAdoptFail:
		i.NeedUser = false
		i.Options = []string{
			"網路或權限的暫時問題：確認後重跑 `mrepo sync`",
			"remote 已不存在：到 meta repo 的 repos.tsv 修正網址，或在該行第三欄加 `local` 標籤，再 `mrepo freeze --push`",
		}
	case kPush:
		i.Options = []string{
			"暫時的問題，或遠端剛好有新 commit：重跑 `mrepo sync --push`，會重新拉取比對",
			"被 hook 或分支保護擋下：依上述訊息修正後，再 `git push`",
			"沒有寫入權限：fork 後改用自己的 remote，或只留在本機",
		}
	case kAdopt:
		i.Options = []string{
			"逐檔比較：`git diff -- <檔案>`（本機版本 vs 遠端版本）",
			"採用遠端版本：`git checkout -- <檔案>`",
			"保留本機版本：`git add <檔案>`、`git commit`，再 `git push`",
			"本機獨有的檔案：要留就 `git add` 後 commit；不要就刪除，或加進 .gitignore",
		}
	}
	return i
}
