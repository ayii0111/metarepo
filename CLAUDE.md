# metarepo 開發須知

- Go 單一 binary，無第三方依賴；只呼叫外部的 `git`（必要）與 `gh`（init 建 remote 用，可選）
- 檔案分工：main.go（參數與分派）、list.go（repos.tsv 格式與標籤）、git.go（git 呼叫、掃描、設定檔）、repo.go（單一 repo 的檢查與更新、就地接管）、issues.go（待處理紀錄）、freeze.go、sync.go、status.go、init.go（init / clone、CLAUDE.md 與 README 區塊）
- 寫進使用者 meta repo 的 CLAUDE.md / README.md 內容在 init.go 的 `claudeBlock` / `readmeBlock`；改了之後要在各 meta repo 重新執行 `mrepo init` 才會更新
- freeze 不可刪除「清單有、本機沒有」的項目（其他裝置或被略過的 repo），改動 freeze 時保持 TestFreeze 通過
- 巢狀 repo（市場 repo 底下的 plugin 等）也列管：sync 依 `parentEntry` 算出層級分批 clone，上層略過或失敗時下層一起略過
- 安全原則：sync 永不 merge、永不覆蓋本機檔案。repo.go 的 `inspect` 只做 fast-forward，其餘情況回傳 Issue；`adopt` 只用 mixed reset 加補缺檔，失敗時刪掉 .git 還原
- 待處理紀錄：issues.go（`.mrepo/issues.json` 給程式重新檢查、`issues.md` 給人和 agent 看），接管差異另存 `.mrepo/adopted.json`；sync 和 status 都會重新檢查並改寫
- 本機有、遠端沒有的（`noRemoteRepo`、只有本機有的檔案、未登記的 repo）只回報，不產生 Issue；meta repo 本身找不到遠端仍要記錄
- 同步並行時 git 一律帶 `GIT_TERMINAL_PROMPT=0`，避免卡在輸入密碼
- 修改後：`go test ./...`，再執行 `sh uninstall.sh && sh install.sh` 重裝；發版推 `v*` tag，由 GitHub Actions 建立 release（不要手動 gh release create）
