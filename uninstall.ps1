# metarepo（指令 mrepo）一鍵移除（Windows PowerShell 5.1 / PowerShell 7）；meta repo 目錄本身不動
$ErrorActionPreference = 'Stop'

$InstallDir = Join-Path $env:LOCALAPPDATA 'metarepo'

function Uninstall-Mrepo {
  if (Test-Path $InstallDir) {
    Remove-Item -Recurse -Force $InstallDir
    Write-Host "✓ 已移除安裝檔：$InstallDir"
  }
  $userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
  $parts = @($userPath -split ';' | Where-Object { $_ })
  if ($parts -contains $InstallDir) {
    [Environment]::SetEnvironmentVariable('Path', (($parts | Where-Object { $_ -ne $InstallDir }) -join ';'), 'User')
    Write-Host "✓ 已從使用者 PATH 移除：$InstallDir"
  }
  $conf = Join-Path $env:APPDATA 'mrepo'
  if (Test-Path $conf) {
    Remove-Item -Recurse -Force $conf
    Write-Host "✓ 已移除設定：$conf"
  }
  Write-Host '✅ 已移除 mrepo（各 meta repo 目錄與其 CLAUDE.md 區塊保留不動）'
}

Uninstall-Mrepo
