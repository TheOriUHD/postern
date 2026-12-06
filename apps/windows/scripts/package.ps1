# Builds the Windows release: for each architecture the mail engine (Go, from hub/) and the app
# (Release, self-contained .NET and Windows App SDK), with the version stamped everywhere, and wraps
# them in the per-user installer (installer/Postern.iss, Inno Setup 6).
#
#   .\apps\windows\scripts\package.ps1 -Version 0.9.0 -OutDir C:\out
#
# Writes OutDir\Postern-<version>-Setup-x64.exe and OutDir\Postern-<version>-Setup-arm64.exe and prints
# one line per installer: "package: <target> <file> <size> <sha512 base64>". The release tooling
# (scripts/release) calls exactly this over ssh; keep -Version and -OutDir as they are.
#
# Optional:
#   -Arch x64[,arm64]   build only these (default both)
#   -HubDir <dir>       the hub sources (default <repo>\hub; scripts/sync-to-windows.sh --with-hub puts them there)
#   -Summary <file>     also write {target: {file, size, sha512}} as JSON (scripts/sign-test-feed.mjs reads it)
#   -KeepWork           keep the published app folders (build\package\<version>)
#
# Needs: the .NET 10 SDK, Go (hub/go.mod) and Inno Setup 6.3+ (ISCC.exe: on PATH, in its default
# folders, or $env:ISCC). Not code-signed: there is no certificate (docs/dev/WINDOWS-APP-PLAN.md).
param(
  [Parameter(Mandatory)][string]$Version,
  [Parameter(Mandatory)][string]$OutDir,
  [ValidateSet("x64", "arm64")][string[]]$Arch = @("x64", "arm64"),
  [string]$HubDir = "",
  [string]$Summary = "",
  [switch]$KeepWork
)
$ErrorActionPreference = "Stop"
$PSStyle.OutputRendering = "PlainText"
$started = Get-Date

# semver: MAJOR.MINOR.PATCH[-prerelease]; no build metadata (it would not survive the file names).
if ($Version -notmatch '^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$') {
  throw "package: -Version must be semver like 0.9.0 or 0.9.1-beta.1 (got '$Version')"
}
$numeric = "$($Matches[1]).$($Matches[2]).$($Matches[3]).0"

$app = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
$root = (Resolve-Path (Join-Path $app "..\..")).Path
if (-not $HubDir) { $HubDir = Join-Path $root "hub" }
if (-not (Test-Path (Join-Path $HubDir "go.mod"))) { throw "package: no hub sources in $HubDir (run scripts/sync-to-windows.sh --with-hub, or pass -HubDir)" }
New-Item -ItemType Directory -Force $OutDir | Out-Null
$OutDir = (Resolve-Path $OutDir).Path

function Find-Iscc {
  if ($env:ISCC -and (Test-Path $env:ISCC)) { return $env:ISCC }
  $cmd = Get-Command iscc.exe -ErrorAction SilentlyContinue
  if ($cmd) { return $cmd.Source }
  foreach ($p in @("${env:ProgramFiles(x86)}\Inno Setup 6\ISCC.exe", "$env:ProgramFiles\Inno Setup 6\ISCC.exe", "$env:LOCALAPPDATA\Programs\Inno Setup 6\ISCC.exe")) {
    if ($p -and (Test-Path $p)) { return $p }
  }
  throw "package: Inno Setup 6 (ISCC.exe) not found. Install it (winget install JRSoftware.InnoSetup) or set `$env:ISCC."
}
$iscc = Find-Iscc
if (-not (Get-Command go -ErrorAction SilentlyContinue)) { throw "package: Go is needed to build the engine (hub/go.mod)" }

$work = Join-Path $app "build\package\$Version"
if (Test-Path $work) { Remove-Item -Recurse -Force $work }
New-Item -ItemType Directory -Force $work | Out-Null

$commit = if ($env:COMMIT) { $env:COMMIT } else { (git -C $root rev-parse --short HEAD 2>$null) }
if (-not $commit) { $commit = "none" }
$date = if ($env:DATE) { $env:DATE } else { (Get-Date).ToUniversalTime().ToString("yyyy-MM-ddTHH:mm:ssZ") }
Write-Host "package: Postern $Version ($numeric), commit $commit, $($Arch -join ', '), Inno Setup $iscc"

$results = [ordered]@{}
foreach ($a in $Arch) {
  $goArch = if ($a -eq "x64") { "amd64" } else { "arm64" }
  $platform = if ($a -eq "x64") { "x64" } else { "ARM64" }

  # 1. The engine: the Hub binary in client mode, without the web app (the Windows app draws its own UI).
  $engineDir = Join-Path $work "engine-$a"
  New-Item -ItemType Directory -Force $engineDir | Out-Null
  $engine = Join-Path $engineDir "postern-hub.exe"
  Write-Host "package: engine windows/$goArch"
  $env:CGO_ENABLED = "0"; $env:GOOS = "windows"; $env:GOARCH = $goArch
  Push-Location $HubDir
  try {
    go build -trimpath -ldflags "-s -w -X postern/hub/internal/version.Version=$Version -X postern/hub/internal/version.Commit=$commit -X postern/hub/internal/version.Date=$date" -o $engine ./cmd/hub
    if ($LASTEXITCODE -ne 0) { throw "package: engine build failed ($a)" }
  } finally {
    Pop-Location
    Remove-Item Env:GOOS, Env:GOARCH, Env:CGO_ENABLED -ErrorAction SilentlyContinue
  }

  # 2. The app: Release, self-contained, the version in every assembly and the exe's version resource.
  $publish = Join-Path $work "app-$a"
  Write-Host "package: app win-$a"
  $log = Join-Path $work "publish-$a.log"
  dotnet publish (Join-Path $app "src\Postern.App\Postern.App.csproj") -c Release -r "win-$a" -p:Platform=$platform `
    --self-contained true -p:WindowsAppSDKSelfContained=true -p:PublishReadyToRun=false `
    -p:Version=$Version -p:InformationalVersion=$Version -p:AssemblyVersion=$numeric -p:FileVersion=$numeric `
    -p:EnginePath=$engine -o $publish --nologo *> $log
  if ($LASTEXITCODE -ne 0) { Get-Content $log -Tail 40; throw "package: publish failed ($a)" }
  $warnings = @(Select-String -Path $log -Pattern ": warning " | ForEach-Object { $_.Line.Trim() } | Sort-Object -Unique)
  if ($warnings.Count -gt 0) { $warnings | ForEach-Object { Write-Host "  $_" } }
  Write-Host "package: app win-$a published ($($warnings.Count) warnings)"
  $exe = Join-Path $publish "Postern.exe"
  $fv = (Get-Item $exe).VersionInfo
  if ($fv.ProductVersion -ne $Version) { throw "package: Postern.exe says $($fv.ProductVersion), expected $Version" }
  if (-not (Test-Path (Join-Path $publish "engine\postern-hub.exe"))) { throw "package: the engine is missing from the published app ($a)" }
  # Debug symbols aren't shipped.
  Get-ChildItem $publish -Recurse -Filter *.pdb | Remove-Item -Force

  # 3. The installer.
  Write-Host "package: installer $a"
  & $iscc /Q "/DAppVersion=$Version" "/DFileVersion=$numeric" "/DArch=$a" "/DSourceDir=$publish" "/DOutputDir=$OutDir" (Join-Path $app "installer\Postern.iss")
  if ($LASTEXITCODE -ne 0) { throw "package: Inno Setup failed ($a)" }
  $setup = Join-Path $OutDir "Postern-$Version-Setup-$a.exe"
  if (-not (Test-Path $setup)) { throw "package: $setup was not written" }
  $size = (Get-Item $setup).Length
  $sha = [Convert]::ToBase64String([Security.Cryptography.SHA512]::HashData([IO.File]::ReadAllBytes($setup)))
  $target = "windows-$a-setup"
  $results[$target] = [ordered]@{ file = (Split-Path $setup -Leaf); size = $size; sha512 = $sha }
  Write-Host "package: $target $(Split-Path $setup -Leaf) $size $sha"
}

if ($Summary) {
  $results | ConvertTo-Json -Depth 4 | Set-Content -Encoding utf8 $Summary
  Write-Host "package: summary $Summary"
}
if (-not $KeepWork) { Remove-Item -Recurse -Force $work -ErrorAction SilentlyContinue }
Write-Host ("package: done in {0:n0} s" -f ((Get-Date) - $started).TotalSeconds)
