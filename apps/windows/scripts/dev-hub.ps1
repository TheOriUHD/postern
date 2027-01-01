# A local development Hub with fake mail on this Windows machine, for testing the app end to end.
# Never use a real Hub or real credentials for this.
#
#   .\apps\windows\scripts\dev-hub.ps1 -Test            run the Core tests including the real-engine test
#   .\apps\windows\scripts\dev-hub.ps1 -Smoke 40        run the app (Debug build) against it for 40 s and report
#   .\apps\windows\scripts\dev-hub.ps1 -Test -Smoke 40  both
#   .\apps\windows\scripts\dev-hub.ps1 -Smoke 40 -Shot C:\x.png   ... and a screenshot of the window
#   .\apps\windows\scripts\dev-hub.ps1 -Wait            keep it running until Enter (sign in from the app by hand)
#
# Starts engine\devmail.exe (IMAP 127.0.0.1:21143, SMTP :21025, control :21080) and engine\postern-hub.exe
# as a Hub (http://127.0.0.1:28080, POSTERN_DEV=1, data in <repo>\devdata\hub). On first run it creates a
# test admin (pat@example.test, random password in devdata\test-password.txt), two devmail mailboxes
# (work, blue; personal, orange) and a space. Each run signs in a fresh test device and writes its token to
# devdata\device-token.txt. Everything it started is stopped at the end.
param([switch]$Test, [int]$Smoke = 0, [switch]$Wait, [string]$Configuration = "Debug", [string]$Shot = "", [int]$Instance = 0, [string]$UiTest = "", [string]$Shots = "")
$ErrorActionPreference = "Stop"
$PSStyle.OutputRendering = "PlainText"
$app = Resolve-Path (Join-Path $PSScriptRoot "..")
# -Instance N runs a separate dev Hub (ports +10*N, data in devdata-N) so two test runs don't collide.
$off = 10 * $Instance
$data = Join-Path $app $(if ($Instance -eq 0) { "devdata" } else { "devdata-$Instance" })
$hubExe = Join-Path $app "engine\postern-hub.exe"
$devmailExe = Join-Path $app "engine\devmail.exe"
foreach ($f in $hubExe, $devmailExe) { if (-not (Test-Path $f)) { throw "missing $f (scripts/build-engine.sh --devmail)" } }
New-Item -ItemType Directory -Force $data | Out-Null
$hubPort = 28080 + $off; $imapPort = 21143 + $off; $smtpPort = 21025 + $off; $ctlPort = 21080 + $off
$hub = "http://127.0.0.1:$hubPort"
$procs = @()
# Another Hub on this port (a demo, another run) would answer instead of ours, and the test would talk to it.
foreach ($p in $hubPort, $ctlPort) { if (Get-NetTCPConnection -State Listen -LocalPort $p -ErrorAction SilentlyContinue) { throw "port $p is in use: pick another -Instance" } }

function Wait-Url($url, $seconds) {
  $deadline = (Get-Date).AddSeconds($seconds)
  while ((Get-Date) -lt $deadline) {
    try { Invoke-RestMethod $url -TimeoutSec 2 | Out-Null; return } catch { Start-Sleep -Milliseconds 300 }
  }
  throw "no answer from $url"
}
function Post($path, $body, $token) {
  $h = @{ "X-MC-Client" = "ios" }
  if ($token) { $h["Authorization"] = "Bearer $token" }
  Invoke-RestMethod -Method Post -Uri "$hub$path" -Headers $h -ContentType "application/json" -Body ($body | ConvertTo-Json -Depth 5)
}

try {
  $procs += Start-Process $devmailExe -ArgumentList "--imap 127.0.0.1:$imapPort --smtp 127.0.0.1:$smtpPort --http 127.0.0.1:$ctlPort" `
    -RedirectStandardOutput (Join-Path $data "devmail.out.log") -RedirectStandardError (Join-Path $data "devmail.log") -NoNewWindow -PassThru
  Wait-Url "http://127.0.0.1:$ctlPort/accounts" 30
  $env:POSTERN_DEV = "1"; $env:POSTERN_BACKUP_INTERVAL = "0"
  $procs += Start-Process $hubExe -ArgumentList "serve --data-dir `"$(Join-Path $data 'hub')`" --listen 127.0.0.1:$hubPort" `
    -RedirectStandardOutput (Join-Path $data "hub.out.log") -RedirectStandardError (Join-Path $data "hub.log") -NoNewWindow -PassThru
  Remove-Item Env:POSTERN_DEV, Env:POSTERN_BACKUP_INTERVAL
  Wait-Url "$hub/api/v1/info" 30

  $pwFile = Join-Path $data "test-password.txt"
  $info = Invoke-RestMethod "$hub/api/v1/info"
  if ($info.setupRequired) {
    $pw = -join ((48..57) + (97..122) | Get-Random -Count 24 | ForEach-Object { [char]$_ })
    [IO.File]::WriteAllText($pwFile, $pw)
    $setup = Post "/api/v1/setup" @{ hubName = "Dev Hub"; name = "Pat"; email = "pat@example.test"; password = $pw; client = "ios"; deviceName = "Setup" }
    foreach ($m in @(@{ n = "work"; c = "#2f5fe8" }, @{ n = "personal"; c = "#e8632f" })) {
      Post "/api/v1/mailboxes" @{ kind = "password"; email = "you@$($m.n).test"; displayName = "You"; username = "you@$($m.n).test"; password = "devpass"; color = $m.c
        imap = @{ host = "127.0.0.1"; port = $imapPort; security = "none" }; smtp = @{ host = "127.0.0.1"; port = $smtpPort; security = "none" } } $setup.token | Out-Null
    }
    Post "/api/v1/spaces" @{ name = "Work"; color = "#2f5fe8"; mailboxIds = @() } $setup.token | Out-Null
    Write-Host "dev hub: set up (admin pat@example.test, password in $pwFile)"
  }
  $pw = Get-Content -Raw $pwFile
  $login = Post "/api/v1/auth/login" @{ email = "pat@example.test"; password = $pw; client = "ios"; deviceName = "Windows test $(Get-Date -Format s)" }
  $tokenFile = Join-Path $data "device-token.txt"
  [IO.File]::WriteAllText($tokenFile, $login.token)
  Write-Host "dev hub: $hub (device token in $tokenFile)"

  if ($Test) {
    $env:POSTERN_E2E_ENGINE = $hubExe; $env:POSTERN_E2E_HUB = $hub; $env:POSTERN_E2E_TOKEN_FILE = $tokenFile
    dotnet test (Join-Path $app "tests\Postern.Core.Tests\Postern.Core.Tests.csproj") -c $Configuration --nologo
    $testExit = $LASTEXITCODE
    Remove-Item Env:POSTERN_E2E_ENGINE, Env:POSTERN_E2E_HUB, Env:POSTERN_E2E_TOKEN_FILE
    if ($testExit -ne 0) { throw "tests failed" }
  }
  # The app under test keeps its account and data in devdata, never in the real %LOCALAPPDATA%\Postern.
  $env:POSTERN_APP_DATA = Join-Path $data "app"
  if ($UiTest) {
    # -UiTest <filter|all>: UI Automation tests (tests\Postern.UiTests) against this Hub. Needs the desktop (desktop-run.ps1).
    $env:POSTERN_UI_EXE = Join-Path $app "src\Postern.App\bin\x64\$Configuration\net10.0-windows10.0.19041.0\win-x64\Postern.exe"
    $env:POSTERN_UI_HUB = $hub; $env:POSTERN_UI_TOKEN_FILE = $tokenFile; $env:POSTERN_UI_DEVMAIL = "http://127.0.0.1:$ctlPort"; $env:POSTERN_UI_SMTP = $smtpPort
    $env:POSTERN_UI_SHOTS = if ($Shots) { $Shots } else { Join-Path $app "build\screenshots" }
    New-Item -ItemType Directory -Force $env:POSTERN_UI_SHOTS | Out-Null
    $filterArgs = if ($UiTest -ne "all") { @("--filter", $UiTest) } else { @() }
    dotnet test (Join-Path $app "tests\Postern.UiTests\Postern.UiTests.csproj") -c $Configuration --nologo --logger "console;verbosity=normal" @filterArgs
    if ($LASTEXITCODE -ne 0) { throw "UI tests failed" }
  }
  if ($Smoke -gt 0) {
    $exe = Join-Path $app "src\Postern.App\bin\x64\$Configuration\net10.0-windows10.0.19041.0\win-x64\Postern.exe"
    $log = Join-Path $env:POSTERN_APP_DATA "logs\app.log"
    $before = if (Test-Path $log) { (Get-Content $log).Count } else { 0 }
    $p = Start-Process $exe -ArgumentList "--dev-hub $hub --dev-token-file `"$tokenFile`" --smoke-seconds $Smoke" -PassThru
    if ($Shot) {
      # -Shot file.png: a picture of the window shortly before the smoke run ends (needs the desktop).
      Start-Sleep -Seconds ([Math]::Max(5, $Smoke - 6))
      & (Join-Path $PSScriptRoot "screenshot.ps1") -Out $Shot -Process Postern
    }
    if (-not $p.WaitForExit(($Smoke + 60) * 1000)) { $p.Kill(); throw "the app did not exit" }
    Write-Host "app exit code: $($p.ExitCode)"
    if (Test-Path $log) { Get-Content $log | Select-Object -Skip $before }
    if ($p.ExitCode -ne 0) { throw "smoke failed" }
  }
  if ($Wait) { Read-Host "dev hub running; Enter stops it" | Out-Null }
}
finally {
  foreach ($p in $procs) { if ($p -and -not $p.HasExited) { Stop-Process -Id $p.Id -Force -ErrorAction SilentlyContinue } }
}
