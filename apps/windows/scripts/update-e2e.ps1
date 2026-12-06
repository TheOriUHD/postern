# The self-updater end to end with the installed app (tests/Postern.UiTests/InstalledUpdateTests.cs),
# on the Windows desktop. scripts/update-e2e.sh (on the Mac, where the signing key is) prepares the
# folder and runs this through desktop-run.ps1:
#
#   .\apps\windows\scripts\update-e2e.ps1 -Dir C:\build\e2e [-Instance 3] [-Shots <dir>]
#
# -Dir holds Postern-0.9.0-test.1-Setup-x64.exe, Postern-0.9.0-test.2-Setup-x64.exe, latest-good.json
# and latest-tampered.json. Needs the Debug build (dev-hub.ps1 -UiTest runs the UI test project).
param([Parameter(Mandatory)][string]$Dir, [int]$Instance = 3, [string]$Shots = "")
$ErrorActionPreference = "Stop"
$env:POSTERN_E2E_DIR = (Resolve-Path $Dir).Path
$hubArgs = @{ Instance = $Instance; UiTest = "FullyQualifiedName~InstalledUpdateTests" }
if ($Shots) { $hubArgs.Shots = $Shots }
& (Join-Path $PSScriptRoot "dev-hub.ps1") @hubArgs
exit $LASTEXITCODE
