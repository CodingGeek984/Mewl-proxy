# Meowl installer for Windows
# Usage: irm https://raw.githubusercontent.com/CodingGeek984/Mewl-proxy/main/install.ps1 | iex
# Optional env vars: $env:MEOWL_REPO, $env:MEOWL_VERSION, $env:MEOWL_INSTALL_DIR

$ErrorActionPreference = 'Stop'

$Repo = if ($env:MEOWL_REPO) { $env:MEOWL_REPO } else { 'CodingGeek984/Mewl-proxy' }
$Version = if ($env:MEOWL_VERSION) { $env:MEOWL_VERSION } else { 'latest' }
$InstallDir = if ($env:MEOWL_INSTALL_DIR) { $env:MEOWL_INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA 'Meowl' }

function Write-Info($msg) { Write-Host "[meowl] $msg" }
function Write-Err($msg)  { Write-Host "[meowl] error: $msg" -ForegroundColor Red; throw $msg }

function Get-Arch() {
  $arch = $env:PROCESSOR_ARCHITECTURE
  switch ($arch) {
    'AMD64' { return 'amd64' }
    'ARM64' { return 'arm64' }
    default { Write-Err "unsupported architecture: $arch" }
  }
}

function Get-LatestTag($repo) {
  $api = "https://api.github.com/repos/$repo/releases/latest"
  $headers = @{ 'User-Agent' = 'meowl-installer' }
  $resp = Invoke-RestMethod -Uri $api -Headers $headers
  if (-not $resp.tag_name) { Write-Err "could not resolve latest release from $api" }
  return $resp.tag_name
}

function Add-ToUserPath($dir) {
  $userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
  if (-not $userPath) { $userPath = '' }
  $parts = $userPath.Split(';') | Where-Object { $_ -ne '' }
  if ($parts -contains $dir) {
    Write-Info "PATH already contains $dir"
    return
  }
  $newPath = if ($userPath.TrimEnd(';')) { $userPath.TrimEnd(';') + ';' + $dir } else { $dir }
  [Environment]::SetEnvironmentVariable('Path', $newPath, 'User')
  $env:Path = $env:Path + ';' + $dir
  Write-Info "added to user PATH: $dir (restart terminal to take effect)"
}

function New-Shortcut($target, $shortcutPath, $description) {
  try {
    $wsh = New-Object -ComObject WScript.Shell
    $sc = $wsh.CreateShortcut($shortcutPath)
    $sc.TargetPath = $target
    $sc.WorkingDirectory = Split-Path $target
    $sc.Description = $description
    $sc.Save()
    return $true
  } catch {
    Write-Info "could not create shortcut: $($_.Exception.Message)"
    return $false
  }
}

function Main() {
  $arch = Get-Arch
  Write-Info "OS: windows  ARCH: $arch"

  $tag = $Version
  if ($tag -eq 'latest') {
    Write-Info "resolving latest release..."
    $tag = Get-LatestTag $Repo
  }
  Write-Info "version: $tag"

  $asset = "meowl-windows-$arch.zip"
  $url = "https://github.com/$Repo/releases/download/$tag/$asset"

  $tmp = Join-Path ([System.IO.Path]::GetTempPath()) ("meowl-install-" + [System.Guid]::NewGuid().ToString('N'))
  New-Item -ItemType Directory -Force -Path $tmp | Out-Null

  try {
    $archive = Join-Path $tmp $asset
    Write-Info "downloading: $url"
    try {
      Invoke-WebRequest -Uri $url -OutFile $archive -UseBasicParsing
    } catch {
      # Fallback to plain exe asset name
      $assetExe = "meowl-windows-$arch.exe"
      $urlExe = "https://github.com/$Repo/releases/download/$tag/$assetExe"
      Write-Info "zip not found, trying: $urlExe"
      $archive = Join-Path $tmp $assetExe
      Invoke-WebRequest -Uri $urlExe -OutFile $archive -UseBasicParsing
      New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
      $targetExe = Join-Path $InstallDir 'meowl.exe'
      Copy-Item -Force $archive $targetExe
      Add-ToUserPath $InstallDir
      $startMenu = Join-Path $env:APPDATA 'Microsoft\Windows\Start Menu\Programs'
      New-Shortcut $targetExe (Join-Path $startMenu 'Meowl.lnk') 'Meowl Proxy' | Out-Null
      Write-Host ""
      Write-Info "installed: $targetExe"
      Write-Info "run: meowl"
      return
    }

    $extractDir = Join-Path $tmp 'extract'
    New-Item -ItemType Directory -Force -Path $extractDir | Out-Null
    Expand-Archive -Path $archive -DestinationPath $extractDir -Force

    $exe = Get-ChildItem -Path $extractDir -Recurse -Filter 'meowl*.exe' | Select-Object -First 1
    if (-not $exe) { $exe = Get-ChildItem -Path $extractDir -Recurse -Filter '*.exe' | Select-Object -First 1 }
    if (-not $exe) { Write-Err "meowl executable not found in archive" }

    New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null

    # Copy all extracted files (exe may have adjacent assets)
    $root = $extractDir
    $items = Get-ChildItem -Path $extractDir
    if ($items.Count -eq 1 -and $items[0].PSIsContainer) { $root = $items[0].FullName }

    Copy-Item -Path (Join-Path $root '*') -Destination $InstallDir -Recurse -Force

    $installedExe = Get-ChildItem -Path $InstallDir -Filter 'meowl*.exe' | Select-Object -First 1
    if (-not $installedExe) { $installedExe = Get-ChildItem -Path $InstallDir -Filter '*.exe' | Select-Object -First 1 }
    if (-not $installedExe) { Write-Err "installed executable not found in $InstallDir" }

    # Ensure canonical name
    $canonical = Join-Path $InstallDir 'meowl.exe'
    if ($installedExe.FullName -ne $canonical) {
      Copy-Item -Force $installedExe.FullName $canonical
    }

    Add-ToUserPath $InstallDir

    $startMenu = Join-Path $env:APPDATA 'Microsoft\Windows\Start Menu\Programs'
    New-Shortcut $canonical (Join-Path $startMenu 'Meowl.lnk') 'Meowl Proxy' | Out-Null

    Write-Host ""
    Write-Info "installed: $canonical"
    Write-Info "run: meowl (restart terminal if command not found)"
  } finally {
    Remove-Item -Recurse -Force -ErrorAction SilentlyContinue $tmp
  }
}

Main
