# Runs a PowerShell script on the interactive desktop of the signed-in user (console session),
# for GUI tests started over SSH (where WinUI cannot open windows). Uses a scheduled task with
# an interactive principal: no password needed, runs only while that user is logged on.
# The task is removed again afterwards.
#
#   .\apps\windows\scripts\desktop-run.ps1 -Script C:\path\x.ps1 [-Arguments "..."] [-TimeoutSeconds 300]
#
# Prints the script's output and exits with its exit code.
param(
  [Parameter(Mandatory)][string]$Script,
  [string]$Arguments = "",
  [int]$TimeoutSeconds = 300
)
$ErrorActionPreference = "Stop"
$PSStyle.OutputRendering = "PlainText"
$work = "C:\build\desk"
New-Item -ItemType Directory -Force $work | Out-Null
$id = [guid]::NewGuid().ToString("N").Substring(0, 8)
$log = Join-Path $work "$id.log"
$done = Join-Path $work "$id.exit"
$wrapper = Join-Path $work "$id.ps1"
$pwsh = (Get-Command pwsh).Source
@"
`$PSStyle.OutputRendering = 'PlainText'
`$code = 1
try {
  & '$Script' $Arguments *> '$log'
  `$code = if (`$LASTEXITCODE -ne `$null) { `$LASTEXITCODE } elseif (`$?) { 0 } else { 1 }
} catch {
  "desktop-run: `$_" | Out-File -Append '$log'
} finally {
  [IO.File]::WriteAllText('$done', "`$code")
}
"@ | Set-Content -Encoding utf8 $wrapper

# One run at a time: the desktop (focus, screenshots) is shared by everyone using this script.
$mutex = [System.Threading.Mutex]::new($false, "Global\PosternDesktopRun")
try { if (-not $mutex.WaitOne([TimeSpan]::FromMinutes(20))) { Write-Host "desktop-run: desktop busy"; exit 125 } } catch [System.Threading.AbandonedMutexException] { }

$name = "PosternDesktopRun-$id"
# conhost --headless: no console window on the desktop (it would cover the app in screenshots).
$action = New-ScheduledTaskAction -Execute "conhost.exe" -Argument "--headless `"$pwsh`" -NoProfile -ExecutionPolicy Bypass -WindowStyle Hidden -File `"$wrapper`"" -WorkingDirectory $work
$principal = New-ScheduledTaskPrincipal -UserId ([Security.Principal.WindowsIdentity]::GetCurrent().Name) -LogonType Interactive -RunLevel Limited
$settings = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -ExecutionTimeLimit (New-TimeSpan -Seconds ($TimeoutSeconds + 60))
Register-ScheduledTask -TaskName $name -Action $action -Principal $principal -Settings $settings -Force -ErrorAction Stop | Out-Null
try {
  Start-ScheduledTask -TaskName $name
  $deadline = (Get-Date).AddSeconds($TimeoutSeconds)
  while (-not (Test-Path $done) -and (Get-Date) -lt $deadline) { Start-Sleep -Milliseconds 500 }
  if (Test-Path $log) { Get-Content $log }
  if (-not (Test-Path $done)) { Stop-ScheduledTask -TaskName $name -ErrorAction SilentlyContinue; Write-Host "desktop-run: timed out"; exit 124 }
  exit [int](Get-Content $done)
}
finally {
  Unregister-ScheduledTask -TaskName $name -Confirm:$false -ErrorAction SilentlyContinue
  Remove-Item $wrapper, $done -ErrorAction SilentlyContinue
  $mutex.ReleaseMutex()
}
