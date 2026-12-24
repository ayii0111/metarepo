// mrepo：用一份清單（repos.tsv）管理多個 git repo 的 meta repo 工具。
package main

import (
	"fmt"
	"os"
	"strings"
)

var version = "dev"

const usage = `mrepo — 用一份清單管理多個 git repo 的 meta repo 工具

用法：
  mrepo init [目錄] [--name 名稱] [--public] [--no-remote]
        把目錄做成 meta repo：git init、.gitignore、repos.tsv、CLAUDE.md、README.md，
        有 gh 時建立 GitHub repo（預設 private）並推送。可重複執行，用來更新。
  mrepo clone <owner/名稱|網址> [目錄] [--all] [--install]
        新裝置用：clone meta repo，再拉取清單中的所有 repo
  mrepo sync [--push] [--all] [--install] [--dry-run]
        更新 meta repo，clone 缺少的、fast-forward 已存在的；永不合併、永不覆蓋：
        目錄已存在但不是 repo → 就地接管（只補缺少的檔案）；分歧、本機修改擋住等 → 不動
        無法當下處理的都寫進 <meta repo>/.mrepo/issues.md
        --push：先拉再推，把只領先遠端的 repo 推上去（不 commit、不 force；分歧的不推）
        --all：連 archived 一起；--install：之後執行各 repo 的 install 腳本；--dry-run：只預覽
  mrepo freeze [--push]            掃描本機 repo 更新 repos.tsv（--push：commit 並推送）
  mrepo status [--offline]         列出未提交／未推送／落後、未登記、remote 不存在的 repo，
                                   並重新檢查 .mrepo/issues.md，已解決的項目移除
  mrepo root                       顯示目前使用的 meta repo 目錄
  mrepo version

在 meta repo 內（含子目錄）執行時用該 meta repo，否則用最後一次 init / clone 的目錄。
`

type opts struct {
	all, install, push, public, noRemote, offline, dry bool
	name                                               string
	pos                                                []string
}

func parseArgs(args []string) (opts, error) {
	var o opts
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--all":
			o.all = true
		case a == "--install":
			o.install = true
		case a == "--push":
			o.push = true
		case a == "--public":
			o.public = true
		case a == "--no-remote":
			o.noRemote = true
		case a == "--offline":
			o.offline = true
		case a == "--dry-run" || a == "-n":
			o.dry = true
		case a == "--name":
			if i+1 >= len(args) {
				return o, fmt.Errorf("--name 需要一個值")
			}
			i++
			o.name = args[i]
		case strings.HasPrefix(a, "--name="):
			o.name = strings.TrimPrefix(a, "--name=")
		case strings.HasPrefix(a, "-"):
			return o, fmt.Errorf("未知參數：%s", a)
		default:
			o.pos = append(o.pos, a)
		}
	}
	return o, nil
}

func main() {
	if len(os.Args) < 2 {
		fmt.Print(usage)
		return
	}
	cmd := os.Args[1]
	o, err := parseArgs(os.Args[2:])
	if err == nil {
		err = run(cmd, o)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "✗", err)
		os.Exit(1)
	}
}

func run(cmd string, o opts) error {
	switch cmd {
	case "-h", "--help", "help":
		fmt.Print(usage)
		return nil
	case "version", "--version", "-v":
		fmt.Println("mrepo", version)
		return nil
	case "init":
		return cmdInit(o)
	case "clone":
		return cmdClone(o)
	}
	root, err := findRoot()
	if err != nil {
		return err
	}
	switch cmd {
	case "root":
		fmt.Println(root)
		return nil
	case "sync":
		return cmdSync(root, o.all, o.install, o.push, o.dry)
	case "freeze":
		return cmdFreeze(root, o.push)
	case "status":
		return cmdStatus(root, o.offline)
	}
	return fmt.Errorf("未知指令：%s（mrepo help 查看用法）", cmd)
}
