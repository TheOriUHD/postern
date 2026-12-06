# Builds the Windows app's mail engine on Windows: the Hub binary (its `engine` command is
# the client mode the app runs) into apps\windows\engine\postern-hub.exe.
# Needs Go (hub/go.mod) and a checkout of the whole repository.
#   .\apps\windows\scripts\build-engine.ps1 [-Arch amd64|arm64] [-Devmail]
param([ValidateSet("amd64", "arm64")][string]$Arch = "amd64", [switch]$Devmail)
$ErrorActionPreference = "Stop"
$root = Resolve-Path (Join-Path $PSScriptRoot "..\..\..")
$out = Join-Path $root "apps\windows\engine"
New-Item -ItemType Directory -Force $out | Out-Null
$version = (git -C $root describe --tags --always --dirty 2>$null)
if (-not $version) { $version = "0.0.0-dev" }
$env:CGO_ENABLED = "0"; $env:GOOS = "windows"; $env:GOARCH = $Arch
Push-Location (Join-Path $root "hub")
try {
  go build -trimpath -ldflags "-s -w -X postern/hub/internal/version.Version=$version" -o (Join-Path $out "postern-hub.exe") ./cmd/hub
  if ($Devmail) { go build -trimpath -o (Join-Path $out "devmail.exe") ./cmd/devmail }
} finally { Pop-Location }
Write-Host "engine: $(Join-Path $out 'postern-hub.exe')"
