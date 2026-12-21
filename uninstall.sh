#!/bin/sh
# metarepo（指令 mrepo）一鍵移除：移除指令與安裝檔；meta repo 目錄本身不動
set -eu

SHARE_DIR="$HOME/.local/share/metarepo"
BIN_PATH="$HOME/.local/bin/mrepo"

main() {
  if [ -L "$BIN_PATH" ] && [ "$(readlink "$BIN_PATH")" = "$SHARE_DIR/mrepo" ]; then
    rm -f "$BIN_PATH"
    echo "✓ 已移除指令：$BIN_PATH"
  elif [ -e "$BIN_PATH" ] || [ -L "$BIN_PATH" ]; then
    echo "! $BIN_PATH 不屬於本工具，已保留"
  fi
  if [ -d "$SHARE_DIR" ]; then
    rm -f "$SHARE_DIR/mrepo"
    rmdir "$SHARE_DIR" 2>/dev/null || echo "! $SHARE_DIR 內還有其他檔案，已保留"
    echo "✓ 已移除安裝檔：$SHARE_DIR"
  fi
  for conf in "$HOME/Library/Application Support/mrepo" "${XDG_CONFIG_HOME:-$HOME/.config}/mrepo"; do
    if [ -d "$conf" ]; then
      rm -rf "$conf"
      echo "✓ 已移除設定：$conf"
    fi
  done
  echo '✅ 已移除 mrepo（各 meta repo 目錄與其 CLAUDE.md 區塊保留不動）'
}

main "$@"
