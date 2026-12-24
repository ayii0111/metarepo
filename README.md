# metarepo（指令 `mrepo`）

把一個放滿 git repo 的目錄（例如 `~/projects`）變成 **meta repo**：git 只追蹤根目錄的檔案，子資料夾裡的各個 repo 用一份 `repos.tsv` 列管。換到另一台裝置時，一個指令就能照原本的資料夾結構把所有 repo 拉下來。支援 macOS、Linux、Windows，只需要 git；要自動建立 GitHub repo 的話，還需要 `gh`。

## 安裝

```sh
# macOS / Linux
curl -fsSL https://raw.githubusercontent.com/ayii0111/metarepo/main/install.sh | sh
```

```powershell
# Windows
irm https://raw.githubusercontent.com/ayii0111/metarepo/main/install.ps1 | iex
```

安裝完會詢問要把哪個目錄做成 meta repo，輸入路徑就會直接執行 `mrepo init`。也可以事先設定 `MREPO_DIR=~/projects` 跳過詢問。

本地安裝：`sh install.sh` / `.\install.ps1`（用原始碼編譯，需要 Go：`brew install go` / `winget install GoLang.Go`）
移除：`sh uninstall.sh` / `.\uninstall.ps1`，或改用 curl / irm 執行 `uninstall.sh` / `uninstall.ps1`。移除工具不會動到 meta repo 目錄。

## 用法

| 指令 | 說明 |
| --- | --- |
| `mrepo init [目錄] [--name N] [--public] [--no-remote]` | 依序完成 git init、寫入 `.gitignore`（`/*/`）、`freeze`、在 `CLAUDE.md` 和 `README.md` 寫入管理區塊、commit，有 `gh` 時再建立 GitHub repo（預設 private）並推送。可以重複執行，用來更新 |
| `mrepo clone <owner/名稱\|網址> [目錄]` | 新裝置用：clone meta repo，再執行 `sync` |
| `mrepo sync [--push] [--all] [--install] [--dry-run]` | 先更新 meta repo，再 clone 缺少的、fast-forward 已存在的（4 個並行），已存在的非 repo 目錄就地接管。無法當下處理的寫進 `.mrepo/issues.md`。`--push` 先拉再推（見下方規則），`--all` 連 archived 一起拉，`--install` 會接著執行各 repo 的 `install.sh` / `install.ps1`，`--dry-run` 只預覽 |
| `mrepo freeze [--push]` | 掃描本機 repo，更新 `repos.tsv`。加 `--push` 會 commit 並推送 |
| `mrepo status [--offline]` | 列出未提交／未推送／落後、未登記、remote 不存在的 repo，並重新檢查待處理紀錄 |
| `mrepo root` | 顯示目前使用的 meta repo 目錄 |

指令在 meta repo 內（含子目錄）執行時，用的就是那個 meta repo；在其他地方執行時，用最後一次 `init` / `clone` 的目錄。

## 規則

- **掃描**：第一層資料夾本身是 repo 就列管它；否則視為分類資料夾，列管其下一層的 repo。
- **巢狀 repo**：已列管 repo 的直接子資料夾，如果是獨立 repo（例如市場 repo 用 `/*/` 排除、底下各 plugin 自成 repo），也會一併列管，可以多層。`sync` 會先 clone 上層再 clone 裡面的，上層被略過時，裡面的也一起略過。submodule 由上層 repo 自己管理，不列管；隱藏資料夾也不列管。
- **永不合併、永不覆蓋**：已存在的 repo 只做 fast-forward。本機領先時不動，只提示未推送；分歧、未 commit 的修改擋住更新、remote 和清單不一致時，都完全不動，寫進待處理紀錄。
- **先拉再推** `mrepo sync --push`：每個 repo（含 meta repo）先 fetch 比對，只落後的 fast-forward，只領先的推送到追蹤的分支。只推已有的 commit，不會自動 commit、不 force、不建立 tag 或 release。分歧的不拉也不推，推送失敗的寫進待處理紀錄。未登記或因標籤略過的 repo 不推。
- **目錄已存在**：空目錄（或只剩 `.DS_Store`）會直接 clone 進去。目錄非空但不是 repo 時「就地接管」：git 的索引和分支跟上遠端，本機缺少的檔案補上，內容不同的檔案和本機獨有的檔案保留原樣。差異會寫進紀錄，用 `git diff` 就能比較。接管失敗時會還原，檔案不受影響。`mrepo clone` 的目標目錄已存在時也一樣（例如另一台裝置早就有 `~/projects`）。
- **待處理紀錄** `<meta repo>/.mrepo/issues.md`：無法當下處理的情況都會記在這裡，每項附狀況、可選的處理方式和指令，並標明是否需要用戶決定。每次執行 `sync` 或 `status` 都會重新檢查，已解決的自動消失，全部解決後檔案刪除。這份紀錄只屬於本機，不會被 commit。
- **本機有、遠端沒有**：本機目錄已存在但遠端 repo 找不到（不存在或沒有權限）、未登記的 repo、接管時只有本機有的檔案，都只在輸出回報，不動也不寫進待處理紀錄。網路或登入問題、本機沒有而 clone 失敗的，仍會記錄。
- **預覽**：`mrepo sync --dry-run` 只 fetch 不動檔案，列出各 repo 會 clone、接管、更新還是需要處理；加上 `--push` 也會列出要推送的。
- **repos.tsv**：每行是 `路徑<TAB>remote<TAB>標籤`，remote 為 `-` 代表只在本機。
- **標籤**：`archived`（預設不拉，放在 `archived/` 下的 repo 會自動加上）、`local`（沒有 remote）、`mac-only` / `win-only` / `linux-only`。
- **freeze 的處理方式**：手動加的標籤會保留；本機沒有的項目會保留（可能只在另一台裝置上，或被 sync 略過）；同一個 remote 換了路徑會判定成搬移。
- **CLAUDE.md 區塊**：讓進到 meta repo 目錄的 agent 知道「新建 repo 後要 `mrepo freeze --push`」等規則。區塊外的內容不會被動到。
- **跨裝置交接**：一次性事項寫在 meta repo 根目錄的 `HANDOFF.md`，每項有對象、步驟、驗證，以及各裝置的完成勾選。另一台裝置的 agent pull 後，會依 CLAUDE.md 區塊的規則照做、打勾並 push 回來。長期規則放 CLAUDE.md，一次性事項放 HANDOFF.md。
