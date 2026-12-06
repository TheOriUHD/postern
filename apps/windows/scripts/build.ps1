# Builds and tests the Windows app on Windows (run from anywhere):
#   .\apps\windows\scripts\build.ps1 [-Configuration Debug|Release] [-Platform x64|ARM64] [-SkipTests]
# Output: src\Postern.App\bin\<Platform>\<Configuration>\net10.0-windows10.0.19041.0\win-<arch>\Postern.exe
param(
  [ValidateSet("Debug", "Release")][string]$Configuration = "Debug",
  [ValidateSet("x64", "ARM64")][string]$Platform = "x64",
  [switch]$SkipTests
)
$ErrorActionPreference = "Stop"
$PSStyle.OutputRendering = "PlainText"
$app = Resolve-Path (Join-Path $PSScriptRoot "..")
if (-not (Test-Path (Join-Path $app "engine\postern-hub.exe"))) {
  Write-Warning "engine\postern-hub.exe is missing: run scripts/build-engine.sh (macOS/Linux) or scripts/build-engine.ps1 first."
}
if (-not $SkipTests) {
  dotnet test (Join-Path $app "tests\Postern.Core.Tests\Postern.Core.Tests.csproj") -c $Configuration --nologo
  if ($LASTEXITCODE -ne 0) { throw "tests failed" }
}
dotnet build (Join-Path $app "src\Postern.App\Postern.App.csproj") -c $Configuration -p:Platform=$Platform --nologo
if ($LASTEXITCODE -ne 0) { throw "build failed" }
$rid = if ($Platform -eq "x64") { "win-x64" } else { "win-arm64" }
$exe = Join-Path $app "src\Postern.App\bin\$Platform\$Configuration\net10.0-windows10.0.19041.0\$rid\Postern.exe"
Write-Host "app: $exe"
