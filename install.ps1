# metarepo（指令 mrepo）一鍵安裝（Windows PowerShell 5.1 / PowerShell 7）
#   從 repo 內執行（.\install.ps1）：以當前原始碼編譯後安裝（需要 Go）
#   透過 irm <url> | iex 執行：下載 GitHub Release 中的 Windows 執行檔後安裝
# 環境變數：
#   MREPO_DOWNLOAD_URL  指定執行檔網址，並強制走下載模式
#   MREPO_DIR           安裝後直接對這個目錄執行 mrepo init
#   MREPO_NO_PROMPT=1   不詢問目錄
$ErrorActionPreference = 'Stop'

$ReleaseUrl = 'https://github.com/ayii0111/metarepo/releases/latest/download'
$InstallDir = Join-Path $env:LOCALAPPDATA 'metarepo'
$ExePath = Join-Path $InstallDir 'mrepo.exe'

function Get-RepoDir {
  if ($env:MREPO_DOWNLOAD_URL -or -not $PSScriptRoot) { return $null }
  if ((Test-Path (Join-Path $PSScriptRoot 'go.mod')) -and (Test-Path (Join-Path $PSScriptRoot 'main.go'))) {
    return $PSScriptRoot
  }
  return $null
}

function Build-FromSource($repo, $out) {
  if (-not (Get-Command go -ErrorAction SilentlyContinue)) { throw '從原始碼安裝需要 Go，請先執行：winget install GoLang.Go（裝完開新視窗），或改用 irm 一鍵安裝下載執行檔' }
  Push-Location $repo
  try {
    $ver = git describe --tags --always --dirty 2>$null
    if (-not $ver) { $ver = 'dev' }
    go build -trimpath -ldflags "-s -w -X main.version=$ver" -o $out .
    if ($LASTEXITCODE -ne 0) { throw '編譯失敗' }
  } finally {
    Pop-Location
  }
}

function Get-ReleaseFile($out) {
  $arch = if ($env:PROCESSOR_ARCHITECTURE -eq 'ARM64') { 'arm64' } else { 'amd64' }
  $url = if ($env:MREPO_DOWNLOAD_URL) { $env:MREPO_DOWNLOAD_URL } else { "$ReleaseUrl/metarepo-windows-$arch.exe" }
  [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
  Invoke-WebRequest -Uri $url -OutFile $out -UseBasicParsing
  if (-not (Test-Path $out) -or (Get-Item $out).Length -eq 0) { throw "下載執行檔失敗：$url" }
}

function Add-UserPath {
  $userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
  $parts = @($userPath -split ';' | Where-Object { $_ })
  if ($parts -notcontains $InstallDir) {
    [Environment]::SetEnvironmentVariable('Path', (($parts + $InstallDir) -join ';'), 'User')
    Write-Host "✓ 已加入使用者 PATH：$InstallDir（開新視窗後生效）"
  }
  if (($env:Path -split ';') -notcontains $InstallDir) { $env:Path = "$env:Path;$InstallDir" }
}

function Install-Mrepo {
  if (-not (Get-Command git -ErrorAction SilentlyContinue)) { throw '需要 git（winget install Git.Git）' }
  New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
  $tmp = "$ExePath.tmp"
  try {
    $repo = Get-RepoDir
    if ($repo) {
      Write-Host '→ 從原始碼編譯'
      Build-FromSource $repo $tmp
    } else {
      Write-Host '→ 下載執行檔'
      Get-ReleaseFile $tmp
    }
    Move-Item -Force $tmp $ExePath
  } finally {
    Remove-Item -LiteralPath $tmp -ErrorAction SilentlyContinue
  }
  Write-Host "✓ 已安裝：$ExePath"
  Add-UserPath
  if (-not (Get-Command gh -ErrorAction SilentlyContinue)) {
    Write-Host '! 找不到 gh：mrepo init 無法自動建立 GitHub repo（winget install GitHub.cli 後 gh auth login）' -ForegroundColor Yellow
  }

  $dir = $env:MREPO_DIR
  if (-not $dir -and $env:MREPO_NO_PROMPT -ne '1' -and [Environment]::UserInteractive) {
    $dir = Read-Host '要把哪個目錄做成 meta repo？（輸入路徑執行 mrepo init；新裝置請留空，之後用 mrepo clone）'
  }
  if ($dir) {
    & $ExePath init $dir
  } else {
    Write-Host '✅ 完成！用法：mrepo init <目錄>（建立）／mrepo clone <owner/名稱>（新裝置）／mrepo help'
  }
}

# Everything runs from here, so a truncated `irm | iex` download can't half-execute.
Install-Mrepo
