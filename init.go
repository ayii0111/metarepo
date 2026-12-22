package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

const toolRepo = "ayii0111/metarepo"

const (
	blockBegin = "<!-- >>> mrepo >>>（由 mrepo init 產生並覆寫，要改請改區塊外或改 mrepo 本身） -->"
	blockEnd   = "<!-- <<< mrepo <<< -->"
)

var blockRe = regexp.MustCompile(`(?s)<!-- >>> mrepo >>>.*?<!-- <<< mrepo <<< -->\r?\n?`)

// upsertBlock replaces the managed block in content, or appends it.
func upsertBlock(content, body string) string {
	block := blockBegin + "\n" + strings.TrimRight(body, "\n") + "\n" + blockEnd + "\n"
	if blockRe.MatchString(content) {
		return blockRe.ReplaceAllLiteralString(content, block)
	}
	if content != "" && !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	if content != "" {
		content += "\n"
	}
	return content + block
}

func claudeBlock() string {
	return `## meta repo（由 mrepo 管理）
- 本目錄是 meta repo：git 只追蹤根目錄的檔案；子資料夾裡的各個 repo 由 ` + "`repos.tsv`" + ` 列管（.gitignore 排除所有子資料夾）
- 列管規則：第一層資料夾本身是 repo 就列管它；否則視為分類資料夾，列管其下一層的 repo。已列管 repo 的直接子資料夾若是獨立 repo（例如市場 repo 底下各 plugin），也一併列管（可多層）；submodule 與隱藏資料夾除外
- **新建 repo 並設定 remote、推上去之後，務必執行 ` + "`mrepo freeze --push`" + `**，把它登記進清單並推送 meta repo，否則其他裝置拉不到
- 搬移、改名、移進 archived/、刪除 repo 後，同樣執行 ` + "`mrepo freeze --push`" + `（本機沒有的項目會保留，真的不要了要手動刪掉 repos.tsv 該行）
- 不需同步或限定平台的 repo，在 repos.tsv 第三欄加標籤：archived / local / mac-only / win-only / linux-only
- 收尾或交接前執行 ` + "`mrepo status`" + `：列出未提交／未推送、未登記、remote 不存在的 repo
- 其他裝置：` + "`mrepo clone <owner>/<meta repo>`" + `；既有目錄更新用 ` + "`mrepo sync`" + `（會先 pull meta repo；` + "`--all`" + ` 含 archived、` + "`--install`" + ` 跑各 repo 安裝腳本）
- 更新 mrepo 本身：重新執行安裝指令（mac / linux：` + "`curl -fsSL https://raw.githubusercontent.com/" + toolRepo + "/main/install.sh | MREPO_NO_PROMPT=1 sh`" + `；windows：` + "`$env:MREPO_NO_PROMPT=1; irm https://raw.githubusercontent.com/" + toolRepo + "/main/install.ps1 | iex`" + `），用 ` + "`mrepo version`" + ` 確認

### 跨裝置交接（HANDOFF.md）
- pull meta repo 或 ` + "`mrepo sync`" + ` 之後，若根目錄有 ` + "`HANDOFF.md`" + `，找出「完成」欄中本裝置（mac / win）未打勾的項目，依步驟執行，再照「驗證」確認
- 完成後把本裝置打勾，commit 並 push meta repo；步驟失敗時不要硬做，在該項底下加一行「問題：…」再 push
- 所有裝置都打勾的項目直接刪除（git log 查得到）；檔案沒有項目時整個刪除
- 需要請另一台裝置做的一次性事項寫進 HANDOFF.md（格式見其檔頭），不要寫進 CLAUDE.md；CLAUDE.md 只放長期規則
- mrepo 行為要調整時，改工具原始碼 https://github.com/` + toolRepo + `，不要只改本區塊（會被 init 覆寫）
`
}

func readmeBlock(slug, name string) string {
	return `## 新裝置一鍵拉取

1. 安裝 mrepo
   - mac / linux：` + "`curl -fsSL https://raw.githubusercontent.com/" + toolRepo + "/main/install.sh | sh`" + `
   - windows：` + "`irm https://raw.githubusercontent.com/" + toolRepo + "/main/install.ps1 | iex`" + `
2. 拉取：` + "`mrepo clone " + slug + " ~/" + name + "`" + `（windows：` + "`mrepo clone " + slug + " $HOME\\" + name + "`" + `）

## 日常

| 指令 | 說明 |
| --- | --- |
| ` + "`mrepo sync`" + ` | 更新 meta repo，clone 缺少的、pull 已存在的（` + "`--all`" + ` 含 archived、` + "`--install`" + ` 跑安裝腳本） |
| ` + "`mrepo freeze --push`" + ` | 新增／搬移 repo 後更新 repos.tsv 並推送 |
| ` + "`mrepo status`" + ` | 未提交／未推送、未登記、remote 不存在的 repo |

標籤（repos.tsv 第三欄）：` + "`archived`" + `（預設不拉）、` + "`local`" + `（無 remote）、` + "`mac-only`" + ` / ` + "`win-only`" + ` / ` + "`linux-only`" + `
`
}

func writeManaged(path, title, body string) (bool, error) {
	old, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return false, err
	}
	content := string(old)
	if content == "" {
		content = "# " + title + "\n"
	}
	next := upsertBlock(content, body)
	if next == string(old) {
		return false, nil
	}
	return true, os.WriteFile(path, []byte(next), 0o644)
}

func ensureGitignore(dir string) error {
	p := filepath.Join(dir, ".gitignore")
	data, _ := os.ReadFile(p)
	content := strings.ReplaceAll(string(data), "\r\n", "\n")
	have := map[string]bool{}
	for _, l := range strings.Split(content, "\n") {
		have[strings.TrimSpace(l)] = true
	}
	var add []string
	if !have["/*/"] {
		add = append(add, "# 子資料夾的 repo 由 repos.tsv 管理，meta repo 只追蹤根目錄檔案", "/*/")
	}
	for _, l := range []string{".DS_Store", "Thumbs.db"} {
		if !have[l] {
			add = append(add, l)
		}
	}
	if len(add) == 0 {
		return nil
	}
	if content != "" && !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	return os.WriteFile(p, []byte(content+strings.Join(add, "\n")+"\n"), 0o644)
}

var ghURLRe = regexp.MustCompile(`github\.com[:/]([^/]+/[^/]+?)(\.git)?/?$`)

func githubSlug(url string) string {
	if m := ghURLRe.FindStringSubmatch(url); m != nil {
		return m[1]
	}
	return ""
}

func ghLogin() string {
	if _, err := exec.LookPath("gh"); err != nil {
		return ""
	}
	out, err := exec.Command("gh", "api", "user", "--jq", ".login").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func cmdInit(o opts) error {
	dir := "."
	if len(o.pos) > 0 {
		dir = o.pos[0]
	}
	root, err := filepath.Abs(expandHome(dir))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	name := o.name
	if name == "" {
		name = filepath.Base(root)
	}
	fmt.Println("→ meta repo：" + root)

	if !isRepo(root) {
		if _, err := git(root, "init", "-q", "-b", "main"); err != nil {
			return fmt.Errorf("git init 失敗：%v", err)
		}
		fmt.Println("✓ git init")
	}
	if err := ensureGitignore(root); err != nil {
		return err
	}
	rep, err := freeze(root)
	if err != nil {
		return err
	}
	entries, _ := readList(root)
	printFreeze(rep, entries)

	origin := remoteURL(root)
	slug := githubSlug(origin)
	if slug == "" {
		if login := ghLogin(); login != "" {
			slug = login + "/" + name
		} else {
			slug = "<owner>/" + name
		}
	}
	if changed, err := writeManaged(filepath.Join(root, "CLAUDE.md"), name, claudeBlock()); err != nil {
		return err
	} else if changed {
		fmt.Println("✓ CLAUDE.md 已寫入 mrepo 區塊")
	}
	if changed, err := writeManaged(filepath.Join(root, "README.md"), name, readmeBlock(slug, name)); err != nil {
		return err
	} else if changed {
		fmt.Println("✓ README.md 已寫入 mrepo 區塊")
	}

	if _, err := git(root, "add", "-A"); err != nil {
		return err
	}
	if out, _ := git(root, "status", "--porcelain"); out != "" {
		fmt.Println("  將提交：")
		for _, l := range strings.Split(out, "\n") {
			fmt.Println("   " + l)
		}
		if _, err := git(root, "commit", "-q", "-m", "chore: mrepo init"); err != nil {
			return fmt.Errorf("commit 失敗：%v", err)
		}
		fmt.Println("✓ 已 commit")
	}

	switch {
	case origin != "-":
		if err := pushMeta(root); err != nil {
			fmt.Println("!", err)
		}
	case o.noRemote:
		fmt.Println("· 未建立 remote（--no-remote）")
	case ghLogin() == "":
		fmt.Println("! 沒有可用的 gh（未安裝或未登入），未建立 remote；之後可 git remote add origin <網址> 再 mrepo freeze --push")
	default:
		vis := "--private"
		if o.public {
			vis = "--public"
		}
		cmd := exec.Command("gh", "repo", "create", name, vis, "--source", root, "--remote", "origin", "--push")
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			fmt.Println("! 建立 GitHub repo 失敗：", err)
		} else {
			fmt.Printf("✓ 已建立 GitHub repo（%s）並推送\n", strings.TrimPrefix(vis, "--"))
		}
	}

	saveRoot(root)
	fmt.Println("✅ 完成。檢查狀態：mrepo status")
	return nil
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if h, err := os.UserHomeDir(); err == nil {
			return filepath.Join(h, p[1:])
		}
	}
	return p
}

func cmdClone(o opts) error {
	if len(o.pos) == 0 {
		return fmt.Errorf("用法：mrepo clone <owner/名稱|網址> [目錄]")
	}
	src := o.pos[0]
	url := src
	if !strings.Contains(src, ":") && strings.Count(src, "/") == 1 {
		url = "https://github.com/" + src + ".git"
	}
	name := strings.TrimSuffix(filepath.Base(strings.TrimRight(url, "/")), ".git")
	dest := name
	if len(o.pos) > 1 {
		dest = o.pos[1]
	}
	dest, err := filepath.Abs(expandHome(dest))
	if err != nil {
		return err
	}
	if isRepo(dest) {
		fmt.Println("· 已存在，直接同步：" + dest)
	} else {
		if err := gitInteractive("clone", url, dest); err != nil {
			return fmt.Errorf("clone meta repo 失敗：%v", err)
		}
	}
	if !isMetaRoot(dest) {
		return fmt.Errorf("%s 沒有 %s，不是 meta repo", dest, listFile)
	}
	saveRoot(dest)
	return cmdSync(dest, o.all, o.install)
}
