<#
Postern Hub installer for Windows: a short wizard that installs a Hub as a Windows service.

In PowerShell, run as administrator:

  irm https://updates.posternmail.app/install.ps1 | iex

To read it before you run it:

  irm https://updates.posternmail.app/install.ps1 -OutFile install.ps1
  notepad install.ps1
  powershell -ExecutionPolicy Bypass -File install.ps1

Without questions (every answer has a parameter, see -Help):

  & ([scriptblock]::Create((irm https://updates.posternmail.app/install.ps1))) -Access lan -Yes

Later:  ... -Update      ... -Uninstall

What it does: downloads the Hub from the Postern update feed (POSTERN_UPDATE_FEED), checks its
Ed25519 signature (docs/dev/UPDATES.md), and runs it as the Windows service PosternHub, with the
update helper PosternHubUpdate (the layout is in docs/dev/WINDOWS-HUB-PLAN.md). Depending on how
people reach the Hub it also sets up Caddy, Tailscale serve or a Cloudflare Tunnel. Every command
it runs is logged to %ProgramData%\Postern\Hub\install.log. Your data is never deleted, not even
by -Uninstall.

Windows PowerShell 5.1 and PowerShell 7. Everything after the parameters runs inside one script
block: a partly downloaded script does not parse, so it does nothing, and nothing is left behind
in your PowerShell session.

For tests only: POSTERN_UPDATE_TEST_KEY (a raw base64 Ed25519 public key) replaces the release
key, so a test feed signed with a throwaway key can be installed. The installer warns when it is set.
#>
[Diagnostics.CodeAnalysis.SuppressMessageAttribute('PSAvoidUsingWriteHost', '', Justification = 'An interactive installer talks to the console.')]
[Diagnostics.CodeAnalysis.SuppressMessageAttribute('PSUseShouldProcessForStateChangingFunctions', '', Justification = 'Internal functions; the wizard asks before it changes anything.')]
[Diagnostics.CodeAnalysis.SuppressMessageAttribute('PSUseSingularNouns', '', Justification = 'Internal helper names read better as they are.')]
[Diagnostics.CodeAnalysis.SuppressMessageAttribute('PSAvoidUsingPositionalParameters', '', Justification = 'Internal helpers with two or three obvious arguments.')]
[Diagnostics.CodeAnalysis.SuppressMessageAttribute('PSReviewUnusedParameter', '', Justification = 'The parameters are read inside the script block below.')]
[CmdletBinding(PositionalBinding = $false)]
param(
    [string]$Access,
    [string]$Address,
    [string]$Domain,
    [string]$Email,
    [switch]$ProxyElsewhere,
    [string]$TunnelToken,
    [string]$Port,
    [string]$Channel,
    [string]$Version,
    [switch]$Yes,
    [switch]$Update,
    [switch]$Uninstall,
    [switch]$Help
)

# The script block reports success here (its output is discarded, so stray objects can't leak).
$PosternInstallerResult = @{ Ok = $false }

$null = & {
    Set-StrictMode -Version 1.0
    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue'

    # ----------------------------------------------------------- constants and state

    $Feed = 'https://updates.posternmail.app'
    if ($env:POSTERN_UPDATE_FEED) { $Feed = $env:POSTERN_UPDATE_FEED.Trim().TrimEnd('/') }
    $Docs = 'https://docs.posternmail.app'
    $Downloads = 'https://posternmail.app/download/'
    $InstallCmd = 'irm https://updates.posternmail.app/install.ps1 | iex'
    $OptionsCmd = '& ([scriptblock]::Create((irm https://updates.posternmail.app/install.ps1)))'

    # The update signing key (docs/dev/UPDATES.md, deploy/updates/update-signing.pub), raw Ed25519.
    $PubKey = 'B1UalMWyB2gDdPELJLKxRioCWRKE8eopiGxyT+VNVpM='
    $TestKey = $false
    if ($env:POSTERN_UPDATE_TEST_KEY) {
        $PubKey = $env:POSTERN_UPDATE_TEST_KEY.Trim()
        $TestKey = $true
    }
    $SigPrefix = 'postern-update:v1'

    # The layout (docs/dev/WINDOWS-HUB-PLAN.md, "Layout"): a contract with the Hub.
    $ProgramDir = Join-Path $env:ProgramFiles 'Postern Hub'
    $Exe = Join-Path $ProgramDir 'postern-hub.exe'
    $RootDir = Join-Path $env:ProgramData 'Postern'
    $BaseDir = Join-Path $RootDir 'Hub'
    $EnvFile = Join-Path $BaseDir 'hub.env'
    $StateFile = Join-Path $BaseDir 'install.json'
    $DataDir = Join-Path $BaseDir 'data'
    $KeyDir = Join-Path $BaseDir 'key'
    $KeyFile = Join-Path $KeyDir 'hub.key'
    $LogDir = Join-Path $BaseDir 'logs'
    $HubLog = Join-Path $LogDir 'hub.log'
    $HelperDir = Join-Path $BaseDir 'update-helper'
    $HubService = 'PosternHub'
    $UpdateService = 'PosternHubUpdate'
    $CaddyService = 'PosternCaddy'
    $CaddyExe = Join-Path $ProgramDir 'caddy.exe'
    $CaddyDir = Join-Path $RootDir 'Caddy'
    $CaddyFile = Join-Path $CaddyDir 'Caddyfile'
    $RulePrefix = 'PosternHub-'
    $SemVer = '^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$'

    $SidSystem = New-Object System.Security.Principal.SecurityIdentifier('S-1-5-18')
    $SidAdmins = New-Object System.Security.Principal.SecurityIdentifier('S-1-5-32-544')
    $SidUsers = New-Object System.Security.Principal.SecurityIdentifier('S-1-5-32-545')

    # Everything the run learns or decides. Functions change it in place (they can't set the
    # variables of their caller).
    $S = @{
        # Answers: parameters set them; the wizard asks for the ones that are still empty.
        Access = "$Access".Trim().ToLowerInvariant()
        Address = "$Address".Trim()
        Domain = "$Domain".Trim()
        Email = "$Email".Trim()
        ProxyWhere = ''
        TunnelToken = "$TunnelToken".Trim()
        Port = "$Port".Trim()
        Channel = "$Channel".Trim().ToLowerInvariant()
        Version = "$Version".Trim()
        Yes = [bool]$Yes
        Action = 'install'
        # The machine.
        Arch = ''
        OsName = ''
        Interactive = $false
        Fancy = $false
        Color = $true
        OkMark = 'ok'
        BadMark = 'failed'
        Arrow = '>'
        Ellipsis = '...'
        Tmp = ''
        Log = (Join-Path $BaseDir 'install.log')
        LogReady = $false
        Fatal = ''
        TsExe = ''
        TsState = ''
        TsName = ''
        CfExe = ''
        Existing = $false
        ExistingVersion = ''
        Prev = $null
        HubSid = ''
        # What the run did.
        NewVersion = ''
        Info = ''
        Rules = @()
        CaddyOurs = $false
        TsInstalled = $false
        CfInstalled = $false
    }
    if ($ProxyElsewhere) { $S.ProxyWhere = 'elsewhere' }
    if (-not $S.TunnelToken -and $env:POSTERN_TUNNEL_TOKEN) { $S.TunnelToken = $env:POSTERN_TUNNEL_TOKEN.Trim() }
    if ($S.Version.StartsWith('v')) { $S.Version = $S.Version.Substring(1) }
    if ($Update) { $S.Action = 'update' }
    if ($Uninstall) { $S.Action = 'uninstall' }

    # ----------------------------------------------------------- output

    function Initialize-Output {
        $nonInteractive = $false
        foreach ($a in [Environment]::GetCommandLineArgs()) { if ($a -match '^-noni') { $nonInteractive = $true } }
        $console = $Host.Name -eq 'ConsoleHost'
        $S.Interactive = (-not $S.Yes) -and (-not $nonInteractive) -and [Environment]::UserInteractive -and
            -not ($console -and [Console]::IsInputRedirected)
        $S.Fancy = $console -and -not [Console]::IsOutputRedirected
        $S.Color = -not $env:NO_COLOR
        if ($S.Fancy) {
            # A console draws these through Unicode whatever its code page is.
            $S.OkMark = [string][char]0x221A
            $S.BadMark = [string][char]0x00D7
            $S.Arrow = [string][char]0x203A
            $S.Ellipsis = [string][char]0x2026
        }
    }

    # Out "text" [color] [-NoNewline]: one piece of console output.
    function Out([string]$Text = '', [string]$Color = '', [switch]$NoNewline) {
        if ($Color -and $S.Color) {
            Write-Host $Text -ForegroundColor $Color -NoNewline:$NoNewline
        } else {
            Write-Host $Text -NoNewline:$NoNewline
        }
    }
    function Write-Note([string]$Text) { Out $Text 'DarkGray' }
    function Write-Warn([string]$Text) {
        Out 'warning: ' 'Yellow' -NoNewline
        Out $Text
    }
    # Stop-Installer "message": ends the run with an error (the end of the script prints it).
    function Stop-Installer([string]$Text) {
        $S.Fatal = $Text
        throw 'postern-installer-stop'
    }

    $StepNames = @('Machine', 'Access', 'Options', 'Review', 'Install', 'Finish')

    # Show-Header N: the step bar, with step N (1-6) highlighted. Clears the screen in a console.
    function Show-Header([int]$N) {
        if ($S.Interactive -and $S.Fancy -and $N -le 4) { try { Clear-Host } catch { $null = $_ } }
        Out ''
        Out 'Postern Hub setup' 'White' -NoNewline
        Out '   ' -NoNewline
        for ($i = 1; $i -le $StepNames.Count; $i++) {
            if ($i -gt 1) { Out " $($S.Arrow) " 'DarkGray' -NoNewline }
            $c = 'DarkGray'
            if ($i -eq $N) { $c = 'Cyan' } elseif ($i -lt $N) { $c = '' }
            Out $StepNames[$i - 1] $c -NoNewline
        }
        Out ''
        Out ''
    }

    function Read-Line {
        $a = Read-Host
        if ($null -eq $a) { Stop-Installer 'no answer (the console closed)' }
        return "$a".Trim()
    }

    # Read-Answer "Question" "default": one line from the console.
    function Read-Answer([string]$Question, [string]$Default = '') {
        if ($Default) {
            Out "$Question " -NoNewline
            Out "[$Default]" 'DarkGray' -NoNewline
            Out ': ' -NoNewline
        } else {
            Out "${Question}: " -NoNewline
        }
        $a = Read-Line
        if (-not $a) { $a = $Default }
        return $a
    }

    # Read-Secret "Question": like Read-Answer, without echo.
    function Read-Secret([string]$Question) {
        Out "${Question}: " -NoNewline
        $ss = Read-Host -AsSecureString
        if ($null -eq $ss) { return '' }
        $p = [Runtime.InteropServices.Marshal]::SecureStringToBSTR($ss)
        try { return ([Runtime.InteropServices.Marshal]::PtrToStringBSTR($p)).Trim() }
        finally { [Runtime.InteropServices.Marshal]::ZeroFreeBSTR($p) }
    }

    # Confirm-Answer "Question" y|n: yes or no, default given.
    function Confirm-Answer([string]$Question, [string]$Default) {
        $hint = '[Y/n]'
        if ($Default -eq 'n') { $hint = '[y/N]' }
        while ($true) {
            Out "$Question " -NoNewline
            Out $hint 'DarkGray' -NoNewline
            Out ' ' -NoNewline
            $a = Read-Line
            if (-not $a) { $a = $Default }
            if ($a -match '^(y|yes)$') { return $true }
            if ($a -match '^(n|no)$') { return $false }
        }
    }

    # Read-Choice DEFAULT @(@(value, label, description), ...): a numbered list; Enter takes DEFAULT.
    function Read-Choice([string]$Default, [object[]]$Options) {
        $defn = 1
        for ($i = 0; $i -lt $Options.Count; $i++) {
            $o = $Options[$i]
            if ($o[0] -eq $Default) { $defn = $i + 1 }
            Out "  $($i + 1))" 'Cyan' -NoNewline
            Out " $($o[1])" 'White'
            if ($o[2]) { Out "     $($o[2])" 'DarkGray' }
        }
        while ($true) {
            Out ''
            Out 'Choice ' -NoNewline
            Out "[$defn]" 'DarkGray' -NoNewline
            Out ': ' -NoNewline
            $a = Read-Line
            if (-not $a) { $a = "$defn" }
            $n = 0
            if ([int]::TryParse($a, [ref]$n) -and $n -ge 1 -and $n -le $Options.Count) {
                return $Options[$n - 1][0]
            }
        }
    }

    # Add-InstallLog "text": a line in the install log (created on first use).
    function Add-InstallLog([string]$Text) {
        if (-not $S.LogReady) {
            if (-not (Test-Path -LiteralPath $BaseDir)) { $null = New-Item -ItemType Directory -Path $BaseDir -Force }
            Add-Content -LiteralPath $S.Log -Value ("`r`n==== {0}: {1}" -f [DateTime]::UtcNow.ToString('yyyy-MM-ddTHH:mm:ssZ'), $S.Action) -Encoding UTF8
            $S.LogReady = $true
        }
        if ($S.TunnelToken -and $Text.Contains($S.TunnelToken)) { $Text = $Text.Replace($S.TunnelToken, '***') }
        if ($env:TS_AUTHKEY -and $Text.Contains($env:TS_AUTHKEY)) { $Text = $Text.Replace($env:TS_AUTHKEY, '***') }
        Add-Content -LiteralPath $S.Log -Value $Text -Encoding UTF8
    }

    function Get-LogTail([int]$Lines) {
        if (Test-Path -LiteralPath $S.Log) { return @(Get-Content -LiteralPath $S.Log -Tail $Lines) }
        return @()
    }

    # Invoke-Step "What happens" { ... }: runs the block with its output in the log and shows a
    # line. Stops the installer when it fails; with -Soft it returns $true or $false instead.
    # (The block sees the caller's variables; what it sets stays in the block: use $S.)
    function Invoke-Step([string]$__title, [scriptblock]$__do, [switch]$Soft) {
        if ($S.Fancy) { Out "  $($S.Ellipsis) $__title" 'DarkGray' -NoNewline }
        Add-InstallLog "== $__title"
        $__err = $null
        try {
            & $__do *>&1 | ForEach-Object { Add-InstallLog (($_ | Out-String).TrimEnd()) }
        } catch {
            $__err = $_
        }
        $cr = ''
        if ($S.Fancy) { $cr = "`r" }
        if ($null -eq $__err) {
            Out "$cr  " -NoNewline
            Out $S.OkMark 'Green' -NoNewline
            Out " $__title "
            if ($Soft) { return $true }
            return
        }
        Out "$cr  " -NoNewline
        Out $S.BadMark 'Red' -NoNewline
        Out " $__title "
        if ($S.Fatal) { throw $__err }
        Add-InstallLog ('error: ' + $__err.Exception.Message)
        if ($Soft) { return $false }
        Out ''
        foreach ($l in (Get-LogTail 15)) { Out "    $l" 'DarkGray' }
        Stop-Installer "$__title did not work. The full log is in $($S.Log)."
    }

    # Invoke-Native exe args...: runs a program, its output in the log. Returns the exit code.
    function Invoke-Native([string]$File, [string[]]$Arguments) {
        Add-InstallLog ("> $File " + ($Arguments -join ' '))
        $ErrorActionPreference = 'Continue'
        $out = & $File @Arguments 2>&1 | ForEach-Object { "$_" }
        $code = $LASTEXITCODE
        $ErrorActionPreference = 'Stop'
        foreach ($l in $out) { if ($l) { Add-InstallLog "  $l" } }
        return $code
    }

    # Invoke-Checked exe args...: Invoke-Native that throws when the program fails.
    function Invoke-Checked([string]$File, [string[]]$Arguments) {
        $code = Invoke-Native $File $Arguments
        if ($code -ne 0) { throw "$([IO.Path]::GetFileName($File)) $($Arguments[0]) failed (exit code $code)" }
    }

    # ----------------------------------------------------------- small helpers

    function Test-HostName([string]$h) { return $h -match '^[A-Za-z0-9]([A-Za-z0-9.-]{0,251}[A-Za-z0-9])?$' }
    function Test-Email([string]$e) { return $e -match '^[^\s@"]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}$' }
    function Test-Port([string]$p) {
        if ($p -notmatch '^[0-9]{1,5}$') { return $false }
        return ([int]$p -ge 1 -and [int]$p -le 65535)
    }

    # ConvertTo-HostName "https://Mail.Example.com/" -> mail.example.com
    function ConvertTo-HostName([string]$u) {
        $u = $u -replace '^[A-Za-z]*://', ''
        $u = $u -replace '/.*$', ''
        return $u.ToLowerInvariant()
    }

    function Get-LanIp {
        try {
            $r = @(Find-NetRoute -RemoteIPAddress '1.1.1.1' -ErrorAction Stop | Where-Object { $_.PSObject.Properties['IPAddress'] -and $_.IPAddress })
            if ($r.Count -gt 0) { return [string]$r[0].IPAddress }
        } catch { $null = $_ }
        try {
            $a = @(Get-NetIPAddress -AddressFamily IPv4 -ErrorAction Stop |
                    Where-Object { $_.IPAddress -ne '127.0.0.1' -and $_.IPAddress -notlike '169.254.*' })
            if ($a.Count -gt 0) { return [string]$a[0].IPAddress }
        } catch { $null = $_ }
        return '127.0.0.1'
    }

    # Get-ServiceInfo NAME: the service as Windows knows it (Win32_Service), or $null. CIM holds no
    # handle to the service, so "sc.exe delete" takes effect at once.
    function Get-ServiceInfo([string]$Name) {
        return Get-CimInstance -ClassName Win32_Service -Filter "Name='$Name'" -ErrorAction SilentlyContinue
    }

    # Get-PortOwner N: the process id listening on TCP port N, 0 if none, -1 if unknown.
    function Get-PortOwner([int]$p) {
        try {
            $c = @(Get-NetTCPConnection -State Listen -LocalPort $p -ErrorAction SilentlyContinue)
            if ($c.Count -eq 0) { return 0 }
            return [int]$c[0].OwningProcess
        } catch {
            return -1
        }
    }

    # Test-PortBusy N @(service...): something other than the named services listens on N.
    function Test-PortBusy([int]$p, [string[]]$Mine = @()) {
        $owner = Get-PortOwner $p
        if ($owner -le 0) { return $false }
        foreach ($m in $Mine) {
            $svc = Get-ServiceInfo $m
            if ($svc -and [int]$svc.ProcessId -eq $owner) { return $false }
        }
        return $true
    }

    # Env file: KEY=VALUE in place of the first (maybe commented) KEY= line; other active KEY= lines
    # are dropped. Clear-EnvValue comments it out. Written as UTF-8 without BOM.
    function Read-Lines([string]$f) {
        if (Test-Path -LiteralPath $f) { return @([IO.File]::ReadAllLines($f)) }
        return @()
    }
    function Write-Lines([string]$f, [string[]]$Lines) {
        [IO.File]::WriteAllLines($f, $Lines, (New-Object System.Text.UTF8Encoding($false)))
    }
    function Set-EnvValue([string]$f, [string]$k, [string]$v) {
        $out = New-Object System.Collections.Generic.List[string]
        $done = $false
        foreach ($l in (Read-Lines $f)) {
            if ($l -match ('^#?\s*' + [regex]::Escape($k) + '=')) {
                if (-not $done) { $out.Add("$k=$v"); $done = $true }
                elseif ($l.StartsWith('#')) { $out.Add($l) }
                continue
            }
            $out.Add($l)
        }
        if (-not $done) { $out.Add("$k=$v") }
        Write-Lines $f $out.ToArray()
    }
    function Clear-EnvValue([string]$f, [string]$k) {
        if (-not (Test-Path -LiteralPath $f)) { return }
        $lines = @(Read-Lines $f | ForEach-Object { if ($_ -match ('^' + [regex]::Escape($k) + '=')) { "#$_" } else { $_ } })
        Write-Lines $f $lines
    }
    function Get-EnvValue([string]$f, [string]$k) {
        $v = ''
        foreach ($l in (Read-Lines $f)) {
            if ($l -match ('^\s*' + [regex]::Escape($k) + '=(.*)$')) { $v = $Matches[1].Trim().Trim('"') }
        }
        return $v
    }

    function Get-StateValue([string]$Name) {
        if ($null -eq $S.Prev) { return '' }
        $p = $S.Prev.PSObject.Properties[$Name]
        if ($null -eq $p -or $null -eq $p.Value) { return '' }
        return $p.Value
    }

    # Save-WebFile URL PATH: a download, tried three times.
    function Save-WebFile([string]$Url, [string]$Path) {
        $last = $null
        for ($i = 1; $i -le 3; $i++) {
            try {
                Invoke-WebRequest -Uri $Url -OutFile $Path -UseBasicParsing -TimeoutSec 300
                return
            } catch {
                $last = $_
                Add-InstallLog "download of $Url failed: $($_.Exception.Message)"
                if ($i -lt 3) { Start-Sleep -Seconds (2 * $i) }
            }
        }
        throw $last
    }

    function Get-WebText([string]$Url) {
        $r = Invoke-WebRequest -Uri $Url -UseBasicParsing -TimeoutSec 60
        if ($r.Content -is [byte[]]) { return [Text.Encoding]::UTF8.GetString($r.Content) }
        return [string]$r.Content
    }

    function Get-Sha512Base64([string]$Path) {
        $h = [Security.Cryptography.SHA512]::Create()
        $fs = [IO.File]::OpenRead($Path)
        try { return [Convert]::ToBase64String($h.ComputeHash($fs)) }
        finally { $fs.Dispose(); $h.Dispose() }
    }

    function Get-Sha512Hex([string]$Path) {
        $b = [Convert]::FromBase64String((Get-Sha512Base64 $Path))
        return (($b | ForEach-Object { $_.ToString('x2') }) -join '')
    }

    # Test-Publisher PATH "Company": the file carries a valid Authenticode signature by Company.
    function Test-Publisher([string]$Path, [string]$Company) {
        $sig = Get-AuthenticodeSignature -LiteralPath $Path
        $subject = ''
        if ($sig.SignerCertificate) { $subject = $sig.SignerCertificate.Subject }
        Add-InstallLog "signature of $([IO.Path]::GetFileName($Path)): $($sig.Status), $subject"
        if ($sig.Status -ne 'Valid' -or -not $subject) { return $false }
        return $subject -match ('(^|,\s*)(CN|O)="?' + [regex]::Escape($Company))
    }

    function Install-Msi([string]$Path, [string[]]$Properties = @()) {
        $log = Join-Path $S.Tmp ([IO.Path]::GetFileNameWithoutExtension($Path) + '.msi.log')
        $argLine = '/i "' + $Path + '" /qn /norestart /l*v "' + $log + '" ' + ($Properties -join ' ')
        Add-InstallLog "> msiexec $argLine"
        $p = Start-Process -FilePath 'msiexec.exe' -ArgumentList $argLine -Wait -PassThru
        if ($p.ExitCode -ne 0 -and $p.ExitCode -ne 3010) {
            if (Test-Path -LiteralPath $log) { Get-Content -LiteralPath $log -Tail 20 | ForEach-Object { Add-InstallLog "  $_" } }
            throw "the installer of $([IO.Path]::GetFileName($Path)) failed (exit code $($p.ExitCode))"
        }
    }

    # ----------------------------------------------------------- signature check

    # Ed25519 verification (RFC 8032, 5.1.7, the reference algorithm) on BigInteger: Windows
    # PowerShell has no Ed25519. Slow next to a real library, but this checks one signature.
    # ed25519-begin
    $VerifierSource = @'
using System;
using System.Numerics;
using System.Security.Cryptography;

namespace PosternInstaller
{
    public static class Ed25519V1
    {
        static readonly BigInteger P = BigInteger.Pow(2, 255) - 19;
        static readonly BigInteger L = BigInteger.Pow(2, 252) + BigInteger.Parse("27742317777372353535851937790883648493");
        static readonly BigInteger D = Mod(-121665 * Inv(121666));
        static readonly BigInteger SqrtM1 = BigInteger.ModPow(2, (P - 1) / 4, P);

        static BigInteger Mod(BigInteger a)
        {
            BigInteger r = BigInteger.Remainder(a, P);
            return r.Sign < 0 ? r + P : r;
        }

        static BigInteger Inv(BigInteger x) { return BigInteger.ModPow(Mod(x), P - 2, P); }

        // Points in extended coordinates (X, Y, Z, T): x = X/Z, y = Y/Z, xy = T/Z.
        static BigInteger[] Add(BigInteger[] p, BigInteger[] q)
        {
            BigInteger a = Mod((p[1] - p[0]) * (q[1] - q[0]));
            BigInteger b = Mod((p[1] + p[0]) * (q[1] + q[0]));
            BigInteger c = Mod(2 * p[3] * q[3] * D);
            BigInteger d = Mod(2 * p[2] * q[2]);
            BigInteger e = b - a, f = d - c, g = d + c, h = b + a;
            return new BigInteger[] { Mod(e * f), Mod(g * h), Mod(f * g), Mod(e * h) };
        }

        static BigInteger[] Mul(BigInteger s, BigInteger[] p)
        {
            BigInteger[] q = new BigInteger[] { BigInteger.Zero, BigInteger.One, BigInteger.One, BigInteger.Zero };
            while (s.Sign > 0)
            {
                if (!s.IsEven) q = Add(q, p);
                p = Add(p, p);
                s = s >> 1;
            }
            return q;
        }

        static bool Same(BigInteger[] p, BigInteger[] q)
        {
            return Mod(p[0] * q[2] - q[0] * p[2]).IsZero && Mod(p[1] * q[2] - q[1] * p[2]).IsZero;
        }

        static BigInteger FromLittleEndian(byte[] b, int offset, int count)
        {
            byte[] t = new byte[count + 1];
            Array.Copy(b, offset, t, 0, count);
            return new BigInteger(t);
        }

        // RecoverX: x for y with the given sign bit, or -1.
        static BigInteger RecoverX(BigInteger y, int sign)
        {
            if (y >= P) return BigInteger.MinusOne;
            BigInteger x2 = Mod((y * y - 1) * Inv(D * y * y + 1));
            if (x2.IsZero) return sign == 0 ? BigInteger.Zero : BigInteger.MinusOne;
            BigInteger x = BigInteger.ModPow(x2, (P + 3) / 8, P);
            if (!Mod(x * x - x2).IsZero) x = Mod(x * SqrtM1);
            if (!Mod(x * x - x2).IsZero) return BigInteger.MinusOne;
            if ((int)(x & 1) != sign) x = P - x;
            return x;
        }

        static BigInteger[] Decode(byte[] b, int offset)
        {
            byte[] t = new byte[32];
            Array.Copy(b, offset, t, 0, 32);
            int sign = t[31] >> 7;
            t[31] &= 0x7f;
            BigInteger y = FromLittleEndian(t, 0, 32);
            BigInteger x = RecoverX(y, sign);
            if (x.Sign < 0) return null;
            return new BigInteger[] { x, y, BigInteger.One, Mod(x * y) };
        }

        static BigInteger[] Base()
        {
            BigInteger y = Mod(4 * Inv(5));
            BigInteger x = RecoverX(y, 0);
            return new BigInteger[] { x, y, BigInteger.One, Mod(x * y) };
        }

        public static bool Verify(byte[] publicKey, byte[] message, byte[] signature)
        {
            if (publicKey == null || message == null || signature == null) return false;
            if (publicKey.Length != 32 || signature.Length != 64) return false;
            BigInteger[] a = Decode(publicKey, 0);
            if (a == null) return false;
            BigInteger[] r = Decode(signature, 0);
            if (r == null) return false;
            BigInteger s = FromLittleEndian(signature, 32, 32);
            if (s >= L) return false;
            byte[] h;
            using (SHA512 sha = SHA512.Create())
            {
                byte[] input = new byte[64 + message.Length];
                Array.Copy(signature, 0, input, 0, 32);
                Array.Copy(publicKey, 0, input, 32, 32);
                Array.Copy(message, 0, input, 64, message.Length);
                h = sha.ComputeHash(input);
            }
            BigInteger k = BigInteger.Remainder(FromLittleEndian(h, 0, 64), L);
            return Same(Mul(s, Base()), Add(r, Mul(k, a)));
        }
    }
}
'@
    # ed25519-end

    function Initialize-Verifier {
        if ('PosternInstaller.Ed25519V1' -as [type]) { return }
        try {
            if ($PSVersionTable.PSEdition -eq 'Core') {
                Add-Type -TypeDefinition $VerifierSource -Language CSharp
            } else {
                Add-Type -TypeDefinition $VerifierSource -Language CSharp -ReferencedAssemblies 'System.Numerics'
            }
        } catch {
            Stop-Installer "the signature check could not be compiled ($($_.Exception.Message)). Nothing was installed."
        }
    }

    # Test-Signature NAME SHA512_B64 SIG_B64: the Ed25519 signature over "postern-update:v1\nNAME\nSHA".
    function Test-Signature([string]$Name, [string]$Sha, [string]$Sig) {
        Initialize-Verifier
        try {
            $sigBytes = [Convert]::FromBase64String($Sig)
            $pub = [Convert]::FromBase64String($PubKey)
        } catch {
            return $false
        }
        $msg = [Text.Encoding]::UTF8.GetBytes("$SigPrefix`n$Name`n$Sha")
        return [PosternInstaller.Ed25519V1]::Verify($pub, $msg, $sigBytes)
    }

    # ----------------------------------------------------------- the machine

    function Initialize-Machine {
        $id = [Security.Principal.WindowsIdentity]::GetCurrent()
        $principal = New-Object Security.Principal.WindowsPrincipal($id)
        if (-not $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
            Stop-Installer 'run it as administrator: right-click Windows PowerShell (or Terminal), choose "Run as administrator", and run the command again.'
        }
        if (-not [Environment]::Is64BitProcess) {
            Stop-Installer 'this is the 32-bit PowerShell. Open the 64-bit one (not "x86") as administrator and run the command again.'
        }
        if ($ExecutionContext.SessionState.LanguageMode -ne 'FullLanguage') {
            Stop-Installer "PowerShell runs in $($ExecutionContext.SessionState.LanguageMode) mode here (AppLocker or Windows Defender Application Control), which the installer can't work in."
        }
        $os = Get-CimInstance -ClassName Win32_OperatingSystem
        $S.OsName = [string]$os.Caption
        if ([int]$os.BuildNumber -lt 17763) {
            Stop-Installer "the Hub needs Windows Server 2019, Windows 10 1809 or newer (this is $($S.OsName), build $($os.BuildNumber))."
        }
        $a = $env:PROCESSOR_ARCHITEW6432
        if (-not $a) { $a = $env:PROCESSOR_ARCHITECTURE }
        switch ($a) {
            'AMD64' { $S.Arch = 'amd64' }
            'ARM64' { $S.Arch = 'arm64' }
            default { Stop-Installer "unsupported processor: $a (supported: x64 and ARM64)" }
        }
        # Windows PowerShell may still default to TLS 1.0, which the feed doesn't speak.
        try {
            [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
        } catch { $null = $_ }
        Find-Tailscale
        Find-Cloudflared
        Find-Existing
    }

    function Find-Tailscale {
        $S.TsExe = ''
        $S.TsName = ''
        $c = Get-Command 'tailscale.exe' -ErrorAction SilentlyContinue
        if ($c) { $S.TsExe = $c.Source }
        elseif (Test-Path -LiteralPath (Join-Path $env:ProgramFiles 'Tailscale\tailscale.exe')) { $S.TsExe = Join-Path $env:ProgramFiles 'Tailscale\tailscale.exe' }
        if (-not $S.TsExe) { $S.TsState = 'missing'; return }
        $S.TsState = 'loggedout'
        try {
            $ErrorActionPreference = 'Continue'
            $json = (& $S.TsExe status --json 2>$null) -join "`n"
            $ErrorActionPreference = 'Stop'
            $st = $json | ConvertFrom-Json
            if ($st.BackendState -eq 'Running') {
                $S.TsState = 'ok'
                if ($st.Self -and $st.Self.DNSName) { $S.TsName = ([string]$st.Self.DNSName).TrimEnd('.') }
            }
        } catch { $null = $_ }
    }

    function Find-Cloudflared {
        $S.CfExe = ''
        $c = Get-Command 'cloudflared.exe' -ErrorAction SilentlyContinue
        if ($c) { $S.CfExe = $c.Source; return }
        foreach ($d in @(${env:ProgramFiles(x86)}, $env:ProgramFiles)) {
            if ($d -and (Test-Path -LiteralPath (Join-Path $d 'cloudflared\cloudflared.exe'))) {
                $S.CfExe = Join-Path $d 'cloudflared\cloudflared.exe'
                return
            }
        }
    }

    function Get-ExeVersion([string]$Path) {
        if (-not (Test-Path -LiteralPath $Path)) { return '' }
        try {
            $ErrorActionPreference = 'Continue'
            $out = (& $Path version 2>&1 | ForEach-Object { "$_" }) -join ' '
            $ErrorActionPreference = 'Stop'
            if ($out -match '[0-9]+\.[0-9]+\.[0-9]+[0-9A-Za-z.+-]*') { return $Matches[0] }
        } catch { $null = $_ }
        return ''
    }

    function Find-Existing {
        $S.Prev = $null
        if (Test-Path -LiteralPath $StateFile) {
            try { $S.Prev = Get-Content -LiteralPath $StateFile -Raw | ConvertFrom-Json } catch { $S.Prev = $null }
        }
        $S.Existing = ($null -ne $S.Prev) -or ($null -ne (Get-ServiceInfo $HubService)) -or (Test-Path -LiteralPath $Exe)
        if (-not $S.Existing) { return }
        $S.ExistingVersion = Get-ExeVersion $Exe
        # Earlier answers are the defaults for this run.
        if (-not $S.Access) { $S.Access = [string](Get-StateValue 'access') }
        if (-not $S.Address) { $S.Address = [string](Get-StateValue 'address') }
        if (-not $S.Domain) { $S.Domain = [string](Get-StateValue 'domain') }
        if (-not $S.Email) { $S.Email = [string](Get-StateValue 'email') }
        if (-not $S.ProxyWhere) { $S.ProxyWhere = [string](Get-StateValue 'proxyWhere') }
        if (-not $S.Port) { $S.Port = [string](Get-StateValue 'port') }
        if (-not $S.Channel) { $S.Channel = [string](Get-StateValue 'channel') }
        # A Hub without install.json: its port is in hub.env.
        if (-not $S.Port) {
            $listen = Get-EnvValue $EnvFile 'POSTERN_LISTEN'
            if ($listen -match ':([0-9]+)$') { $S.Port = $Matches[1] }
        }
        $S.Rules = @(Get-StateValue 'firewallRules')
        $S.CaddyOurs = [bool](Get-StateValue 'caddy')
        $S.TsInstalled = [bool](Get-StateValue 'tailscaleInstalled')
        $S.CfInstalled = [bool](Get-StateValue 'cloudflaredInstalled')
    }

    function Get-MemoryMb {
        try { return [int]((Get-CimInstance -ClassName Win32_ComputerSystem).TotalPhysicalMemory / 1MB) } catch { return 0 }
    }
    function Get-FreeGb {
        try {
            $drive = $env:ProgramData.Substring(0, 2)
            $d = Get-CimInstance -ClassName Win32_LogicalDisk -Filter "DeviceID='$drive'"
            return [int]($d.FreeSpace / 1GB)
        } catch { return -1 }
    }

    # ----------------------------------------------------------- the wizard

    function Get-VersionText {
        if ($S.ExistingVersion) { return $S.ExistingVersion }
        return 'unknown version'
    }

    function Show-Machine {
        Show-Header 1
        $mem = Get-MemoryMb
        $disk = Get-FreeGb
        $ts = 'not installed'
        if ($S.TsState -eq 'ok') {
            $ts = 'signed in'
            if ($S.TsName) { $ts = "signed in as $($S.TsName)" }
        } elseif ($S.TsState -eq 'loggedout') { $ts = 'installed, not signed in' }
        $diskText = "$disk"
        if ($disk -lt 0) { $diskText = '?' }
        Out 'This machine' 'White'
        Out ('  {0,-11} {1}, {2}' -f 'System', $S.OsName, $S.Arch)
        Out ('  {0,-11} {1} MB memory, {2} GB free on {3}' -f 'Size', $mem, $diskText, $env:ProgramData.Substring(0, 2))
        Out ('  {0,-11} {1}' -f 'PowerShell', $PSVersionTable.PSVersion.ToString())
        Out ('  {0,-11} {1}' -f 'Tailscale', $ts)
        if ($mem -gt 0 -and $mem -lt 900) { Write-Warn 'less than 1 GB of memory: the Hub may be slow here.' }
        if ($disk -ge 0 -and $disk -lt 2) { Write-Warn 'less than 2 GB free: the Hub keeps a copy of your mail and its backups.' }
        if ($S.Existing) {
            Out ''
            Out "A Postern Hub is already installed here ($(Get-VersionText), Windows service). Its data stays."
        }
    }

    function Show-Access {
        $def = $S.Access
        if (-not $def) { $def = 'tailscale' }
        Show-Header 2
        if (-not $S.Access -or $S.Existing) {
            Out 'How will you and your devices reach the Hub?' 'White'
            Out ''
            $S.Access = Read-Choice $def @(
                @('lan', "This machine's address on your network", 'No domain needed. Only at home, plain HTTP: no passkeys, no Google sign-in.'),
                @('domain', 'A domain with HTTPS (Caddy)', 'For a server on the internet. The domain must point here; ports 80 and 443 must be open. Caddy gets the certificate.'),
                @('proxy', 'Behind my own reverse proxy', 'You already run IIS, nginx, Caddy, Traefik or similar. You get the settings to add there.'),
                @('tailscale', 'Only on Tailscale (recommended)', 'Private to your own devices, HTTPS included, works away from home. Needs a free Tailscale account.'),
                @('cloudflare', 'Cloudflare Tunnel', 'A public address on your domain at Cloudflare, no open ports. Cloudflare sees the traffic.')
            )
            Out ''
        }
        if ($S.Access -eq 'lan') {
            if (-not $S.Address) { $S.Address = Get-LanIp }
            Write-Note 'Devices on your network open the Hub at this address. A name your router knows (like hub.lan) works too.'
            while ($true) {
                $S.Address = Read-Answer 'Address of this machine' $S.Address
                if (Test-HostName $S.Address) { break }
                Write-Warn 'that is not a host name or an IP address'
            }
        } elseif ($S.Access -in @('domain', 'proxy', 'cloudflare')) {
            if ($S.Access -eq 'domain') { Write-Note 'The domain must already point at this machine (a DNS A or AAAA record).' }
            if ($S.Access -eq 'proxy') { Write-Note 'The address people type, for example mail.example.com. Your proxy serves it with HTTPS.' }
            if ($S.Access -eq 'cloudflare') { Write-Note 'The public host name on your Cloudflare domain, for example mail.example.com.' }
            while ($true) {
                $S.Domain = ConvertTo-HostName (Read-Answer 'Domain' $S.Domain)
                if ((Test-HostName $S.Domain) -and $S.Domain.Contains('.')) { break }
                Write-Warn 'enter a full host name like mail.example.com'
            }
            if ($S.Access -eq 'domain') {
                Write-Note "Let's Encrypt writes to this address if a certificate has trouble. Leave it empty to skip."
                while ($true) {
                    $S.Email = Read-Answer 'Email for certificate notices (optional)' $S.Email
                    if (-not $S.Email -or (Test-Email $S.Email)) { break }
                    Write-Warn 'that does not look like an email address'
                }
            }
            if ($S.Access -eq 'proxy') {
                Out ''
                Out 'Where does the proxy run?' 'White'
                $def2 = $S.ProxyWhere
                if (-not $def2) { $def2 = 'here' }
                $S.ProxyWhere = Read-Choice $def2 @(
                    @('here', 'On this machine', 'The Hub only listens on 127.0.0.1.'),
                    @('elsewhere', 'On another machine', 'The Hub listens on the network (and Windows Firewall lets it in), so the proxy can reach it.')
                )
            }
            if ($S.Access -eq 'cloudflare' -and -not $S.TunnelToken) {
                Out ''
                Write-Note 'Create a tunnel in Cloudflare Zero Trust (Networks, Tunnels) and copy its token from the install command.'
                Write-Note 'Leave it empty if cloudflared already runs on this machine.'
                $S.TunnelToken = Read-Secret 'Tunnel token'
            }
        } elseif ($S.Access -eq 'tailscale') {
            if ($S.TsState -eq 'missing') { Write-Note 'Tailscale is not installed here. It will be installed (from tailscale.com), then you sign in once.' }
            if ($S.TsState -eq 'loggedout') { Write-Note 'Tailscale is installed but not signed in. You sign in during the install.' }
            if ($S.TsState -eq 'ok') {
                $n = $S.TsName
                if (-not $n) { $n = '<this machine>.ts.net' }
                Write-Note "The Hub will be at https://$n."
            }
            Write-Note 'Turn on HTTPS certificates for your tailnet first: https://login.tailscale.com/admin/dns'
        }
    }

    function Show-Options {
        Show-Header 3
        Out 'Options' 'White' -NoNewline
        Out '   ' -NoNewline
        Out 'Enter keeps the suggestion.' 'DarkGray'
        Out ''
        $def = $S.Port
        if (-not $def) { $def = '8080' }
        while ($true) {
            $S.Port = Read-Answer 'Port of the Hub on this machine' $def
            if (-not (Test-Port $S.Port)) { Write-Warn 'a port is a number from 1 to 65535'; continue }
            if (Test-PortBusy ([int]$S.Port) @($HubService)) { Write-Warn "something already listens on port $($S.Port): pick another"; $def = ''; continue }
            break
        }
        $def = $S.Channel
        if (-not $def) { $def = 'stable' }
        $S.Channel = Read-Choice $def @(
            @('stable', 'Stable updates', 'Tested releases. Recommended.'),
            @('beta', 'Beta updates', 'New releases a little earlier.')
        )
    }

    # Resolve-Answers fills in what neither the parameters nor the wizard decided, and checks every answer.
    function Resolve-Answers {
        if (-not $S.Access) { Stop-Installer 'say how people reach the Hub: -Access lan, domain, proxy, tailscale or cloudflare (see -Help)' }
        if (-not $S.Port) { $S.Port = '8080' }
        if (-not $S.Channel) { $S.Channel = 'stable' }
        if (-not (Test-Port $S.Port)) { Stop-Installer '-Port must be a number from 1 to 65535' }
        if ($S.Channel -notin @('stable', 'beta')) { Stop-Installer '-Channel is stable or beta' }
        if ($S.Access -eq 'lan') {
            if (-not $S.Address) { $S.Address = Get-LanIp }
            if (-not (Test-HostName $S.Address)) { Stop-Installer '-Address must be a host name or IP address' }
        } elseif ($S.Access -in @('domain', 'proxy', 'cloudflare')) {
            $S.Domain = ConvertTo-HostName $S.Domain
            if (-not $S.Domain) { Stop-Installer "-Domain is needed with -Access $($S.Access)" }
            if (-not (Test-HostName $S.Domain) -or -not $S.Domain.Contains('.')) { Stop-Installer '-Domain must be a host name like mail.example.com' }
            if ($S.Email -and -not (Test-Email $S.Email)) { Stop-Installer '-Email does not look like an email address' }
            if ($S.Access -eq 'proxy' -and -not $S.ProxyWhere) { $S.ProxyWhere = 'here' }
        } elseif ($S.Access -ne 'tailscale') {
            Stop-Installer '-Access must be lan, domain, proxy, tailscale or cloudflare'
        }
        if ($S.Access -ne 'proxy') { $S.ProxyWhere = '' }
        if ($S.TunnelToken -and $S.TunnelToken -notmatch '^[A-Za-z0-9+/=_-]{20,}$') {
            Stop-Installer 'the tunnel token has characters a token never has'
        }
        if (Test-PortBusy ([int]$S.Port) @($HubService)) {
            Stop-Installer "something already listens on port $($S.Port). Pick another with -Port."
        }
        if ($S.Access -eq 'domain') {
            foreach ($p in @(80, 443)) {
                if (Test-PortBusy $p @($CaddyService)) {
                    Stop-Installer "port $p is in use (IIS or another web server?), and Caddy needs it. If you already run a web server, choose -Access proxy."
                }
            }
        }
    }

    function Get-PublicUrl {
        if ($S.Access -eq 'lan') { return "http://$($S.Address):$($S.Port)" }
        if ($S.Access -in @('domain', 'proxy', 'cloudflare')) { return "https://$($S.Domain)" }
        if ($S.Access -eq 'tailscale' -and $S.TsName) { return "https://$($S.TsName)" }
        return ''
    }

    function Get-AccessLabel {
        switch ($S.Access) {
            'lan' { return "at this machine's address on your network" }
            'domain' { return 'at a domain with HTTPS, through Caddy' }
            'proxy' {
                if ($S.ProxyWhere -eq 'elsewhere') { return 'behind your own reverse proxy (on another machine)' }
                return 'behind your own reverse proxy (on this machine)'
            }
            'tailscale' { return 'only on Tailscale' }
            'cloudflare' { return 'through a Cloudflare Tunnel' }
        }
        return ''
    }

    function Test-NeedsFirewallRule { return ($S.Access -eq 'lan' -or ($S.Access -eq 'proxy' -and $S.ProxyWhere -eq 'elsewhere')) }

    function Get-PlanLines {
        $what = $S.Version
        if (-not $what) { $what = "(newest $($S.Channel))" }
        $lines = @(
            "Download the Hub $what for windows/$($S.Arch) and check its signature",
            "Install $ProgramDir and the services $HubService and $UpdateService",
            "Settings in $EnvFile (kept if it exists); data, master key and logs next to it, readable only by the Hub and administrators"
        )
        if (Test-NeedsFirewallRule) { $lines += "Allow port $($S.Port) in Windows Firewall, for Domain and Private networks" }
        if ($S.Access -eq 'domain') {
            if (-not (Test-Path -LiteralPath $CaddyExe)) { $lines += 'Download Caddy (github.com/caddyserver/caddy) and check its checksum' }
            $lines += "Run Caddy as the service $CaddyService for $($S.Domain), and allow ports 80 and 443 in Windows Firewall"
        }
        if ($S.Access -eq 'tailscale') {
            if ($S.TsState -eq 'missing') { $lines += 'Install Tailscale (pkgs.tailscale.com)' }
            if ($S.TsState -ne 'ok') { $lines += 'Sign in to Tailscale (you open a link)' }
            $lines += 'Serve the Hub on your tailnet with HTTPS (tailscale serve)'
        }
        if ($S.Access -eq 'cloudflare' -and $S.TunnelToken) {
            if (-not $S.CfExe) { $lines += 'Install cloudflared (github.com/cloudflare/cloudflared)' }
            $lines += 'Run the tunnel as a service (cloudflared service install)'
        }
        return $lines
    }

    function Show-Review {
        Show-Header 4
        Out 'Review' 'White'
        Out ''
        Out ('  {0,-10} {1}' -f 'Runs as', "the Windows service $HubService ($Exe)")
        Out ('  {0,-10} {1}' -f 'Reached', (Get-AccessLabel))
        $addr = Get-PublicUrl
        if (-not $addr) { $addr = 'https://<this machine>.<tailnet>.ts.net (known after the sign-in)' }
        Out ('  {0,-10} {1}' -f 'Address', $addr)
        Out ('  {0,-10} {1}' -f 'Port', $S.Port)
        Out ('  {0,-10} {1}' -f 'Updates', "$($S.Channel), from $Feed")
        Out ''
        Out 'What happens' 'White'
        foreach ($l in (Get-PlanLines)) {
            Out '  -' 'DarkGray' -NoNewline
            Out " $l"
        }
        Out ''
        return (Confirm-Answer 'Install now?' 'y')
    }

    # ----------------------------------------------------------- download and verify

    function New-TempDir {
        $S.Tmp = Join-Path ([IO.Path]::GetTempPath()) ('postern-install-' + [guid]::NewGuid().ToString('N'))
        $null = New-Item -ItemType Directory -Path $S.Tmp -Force
    }

    function Get-Manifest {
        $url = "$Feed/$($S.Channel)/latest.json"
        $text = ''
        try { $text = Get-WebText $url } catch { Stop-Installer "could not reach the update feed at $url ($($_.Exception.Message))" }
        $m = $null
        try { $m = $text | ConvertFrom-Json } catch { Stop-Installer "the feed's manifest at $url is not valid JSON" }
        if ($m.PSObject.Properties['schema'] -and [int]$m.schema -ne 1) {
            Stop-Installer "the feed's manifest has schema $($m.schema), and this installer reads schema 1. Run the newest installer: $InstallCmd"
        }
        if (-not $m.PSObject.Properties['version'] -or [string]$m.version -notmatch $SemVer) { Stop-Installer "the feed's manifest has no valid version" }
        return $m
    }

    # Get-Hub: downloads the Hub for this machine into $S.Tmp\hub.zip, checks it and unpacks it
    # into $S.Tmp\x. Sets $S.NewVersion.
    function Get-Hub {
        $target = "hub-windows-$($S.Arch)"
        $zip = Join-Path $S.Tmp 'hub.zip'
        if ($S.Version) {
            # A pinned version has no manifest entry: its .sig file next to it carries the proof.
            $S.NewVersion = $S.Version
            $name = "postern-hub_$($S.Version)_windows_$($S.Arch).zip"
            $url = "$Feed/$($S.Channel)/$($S.Version)/$name"
            if (-not (Invoke-Step "Download Postern Hub $($S.Version)" { Save-WebFile $url $zip } -Soft)) {
                Stop-Installer "the feed has no Postern Hub $($S.Version) for windows/$($S.Arch) ($url)"
            }
            try { Save-WebFile "$url.sig" (Join-Path $S.Tmp 'hub.sig') } catch { Stop-Installer "no signature for $name in the feed" }
            $sig = ((Get-Content -LiteralPath (Join-Path $S.Tmp 'hub.sig') -Raw) -replace '\s', '')
            if ($sig -notmatch '^[A-Za-z0-9+/=]+$') { Stop-Installer 'the signature file is not base64' }
            if (-not (Test-Signature $name (Get-Sha512Base64 $zip) $sig)) { Stop-Installer "the signature of $name does not match: nothing was installed" }
        } else {
            $m = Get-Manifest
            $S.NewVersion = [string]$m.version
            $entry = $null
            if ($m.PSObject.Properties['files'] -and $m.files.PSObject.Properties[$target]) { $entry = $m.files.$target }
            if ($null -eq $entry) { Stop-Installer "release $($S.NewVersion) has no Hub for windows/$($S.Arch) yet" }
            $file = ''; $size = ''; $sha = ''; $sig = ''
            if ($entry.PSObject.Properties['file']) { $file = [string]$entry.file }
            if ($entry.PSObject.Properties['size']) { $size = [string]$entry.size }
            if ($entry.PSObject.Properties['sha512']) { $sha = [string]$entry.sha512 }
            if ($entry.PSObject.Properties['sig']) { $sig = [string]$entry.sig }
            if ($file -notmatch '^[A-Za-z0-9._/-]+$' -or $file.Contains('..') -or $file.StartsWith('/') -or $file.Contains('//')) {
                Stop-Installer "the manifest names a strange file: $file"
            }
            if ($size -notmatch '^[0-9]{1,10}$' -or [long]$size -le 0 -or [long]$size -gt 256MB) { Stop-Installer "the manifest has no plausible size for $target" }
            if ($sha -notmatch '^[A-Za-z0-9+/=]+$') { Stop-Installer "the manifest has no sha512 for $target" }
            if ($sig -notmatch '^[A-Za-z0-9+/=]+$') { Stop-Installer "the manifest has no signature for $target" }
            $name = $file.Substring($file.LastIndexOf('/') + 1)
            # The signed name says which version and machine the file is for.
            $want = "postern-hub_$($S.NewVersion)_windows_$($S.Arch).zip"
            if ($name -ne $want) { Stop-Installer "the feed lists $name for this machine, expected $want" }
            # Checked before the download: a manifest entry that is not ours is never fetched.
            if (-not (Test-Signature $name $sha $sig)) { Stop-Installer "the signature in the manifest does not match $($name): nothing was downloaded" }
            $mb = [math]::Round([long]$size / 1MB)
            Invoke-Step "Download Postern Hub $($S.NewVersion) ($mb MB)" { Save-WebFile "$Feed/$($S.Channel)/$file" $zip }
            if ((Get-Item -LiteralPath $zip).Length -ne [long]$size) { Stop-Installer 'the download has the wrong size: nothing was installed' }
            if ((Get-Sha512Base64 $zip) -ne $sha) { Stop-Installer 'the download does not match its signed checksum: nothing was installed' }
        }
        $x = Join-Path $S.Tmp 'x'
        try {
            Expand-Archive -LiteralPath $zip -DestinationPath $x -Force
        } catch {
            Stop-Installer "could not unpack the download ($($_.Exception.Message))"
        }
        if (-not (Test-Path -LiteralPath (Join-Path $x 'postern-hub.exe'))) { Stop-Installer 'the download does not contain postern-hub.exe' }
        Out '  ' -NoNewline
        Out $S.OkMark 'Green' -NoNewline
        if ($TestKey) {
            Out ' Signature checked (Ed25519, the TEST key from POSTERN_UPDATE_TEST_KEY)'
        } else {
            Out ' Signature checked (Ed25519, the Postern release key)'
        }
    }

    # ----------------------------------------------------------- folders, files and services

    # Get-ServiceSid NAME: the SID of NT SERVICE\NAME (Windows derives it from the name).
    function Get-ServiceSid([string]$Name) {
        $ErrorActionPreference = 'Continue'
        $out = (& sc.exe showsid $Name 2>&1 | ForEach-Object { "$_" }) -join "`n"
        $ErrorActionPreference = 'Stop'
        if ($out -match '(S-1-5-80(-[0-9]+){5})') { return $Matches[1] }
        throw "could not read the service SID of $Name (sc.exe showsid: $out)"
    }

    function New-Rule($Sid, [string]$Rights, [switch]$NoInherit) {
        $inherit = [Security.AccessControl.InheritanceFlags]'ContainerInherit, ObjectInherit'
        if ($NoInherit) { $inherit = [Security.AccessControl.InheritanceFlags]::None }
        if ($Sid -is [string]) { $Sid = New-Object System.Security.Principal.SecurityIdentifier($Sid) }
        return New-Object System.Security.AccessControl.FileSystemAccessRule($Sid, [Security.AccessControl.FileSystemRights]$Rights,
            $inherit, [Security.AccessControl.PropagationFlags]::None, [Security.AccessControl.AccessControlType]::Allow)
    }

    # Set-OwnAcl PATH @(rule...): exactly these rules, nothing inherited, owned by Administrators.
    function Set-OwnAcl([string]$Path, [object[]]$Rules) {
        $acl = New-Object System.Security.AccessControl.DirectorySecurity
        $acl.SetOwner($SidAdmins)
        $acl.SetAccessRuleProtection($true, $false)
        foreach ($r in $Rules) { $acl.AddAccessRule($r) }
        Set-Acl -LiteralPath $Path -AclObject $acl
    }

    # Set-InheritedAcl PATH @(rule...): what the parent passes down plus these rules, nothing else.
    function Set-InheritedAcl([string]$Path, [object[]]$Rules = @()) {
        $acl = Get-Acl -LiteralPath $Path
        $acl.SetAccessRuleProtection($false, $false)
        foreach ($r in @($acl.GetAccessRules($true, $false, [System.Security.Principal.SecurityIdentifier]))) {
            $null = $acl.RemoveAccessRuleSpecific($r)
        }
        foreach ($r in $Rules) { $acl.AddAccessRule($r) }
        $acl.SetOwner($SidAdmins)
        Set-Acl -LiteralPath $Path -AclObject $acl
    }

    # Reset-FileAcl PATH: the file takes its permissions from its folder alone.
    function Reset-FileAcl([string]$Path) { Set-InheritedAcl $Path }

    # Reset-Children DIR: every file and folder in DIR takes its permissions from DIR alone.
    function Reset-Children([string]$Dir) {
        if (@(Get-ChildItem -LiteralPath $Dir -Force -ErrorAction SilentlyContinue).Count -eq 0) { return }
        Invoke-Checked 'icacls.exe' @((Join-Path $Dir '*'), '/reset', '/T', '/C', '/Q')
    }

    # Set-Layout: the folders of the plan's "Layout" with their permissions (WINDOWS-HUB-PLAN.md).
    function Set-Layout {
        $fresh = -not (Test-Path -LiteralPath $StateFile)
        $S.HubSid = Get-ServiceSid $HubService
        foreach ($d in @($RootDir, $BaseDir, $DataDir, $KeyDir, $LogDir, $HelperDir)) {
            if (-not (Test-Path -LiteralPath $d)) { $null = New-Item -ItemType Directory -Path $d -Force }
        }
        # Postern: only administrators change it, so nobody else can swap the Hub's folder.
        Set-OwnAcl $RootDir @(
            (New-Rule $SidSystem 'FullControl'),
            (New-Rule $SidAdmins 'FullControl'),
            (New-Rule $SidUsers 'ReadAndExecute' -NoInherit)
        )
        Set-OwnAcl $BaseDir @(
            (New-Rule $SidSystem 'FullControl'),
            (New-Rule $SidAdmins 'FullControl'),
            (New-Rule $S.HubSid 'Read')
        )
        foreach ($d in @($DataDir, $KeyDir, $LogDir)) { Set-InheritedAcl $d @((New-Rule $S.HubSid 'Modify')) }
        Set-InheritedAcl $HelperDir
        foreach ($f in @($EnvFile, $StateFile, $S.Log)) {
            if (Test-Path -LiteralPath $f) { Reset-FileAcl $f }
        }
        # The key's and the helper's folders are small: their files always follow them. Data and
        # logs only on the first install in this layout (they can be large).
        Reset-Children $KeyDir
        Reset-Children $HelperDir
        if ($fresh) {
            Reset-Children $DataDir
            Reset-Children $LogDir
        }
    }

    # Install-Program: the new postern-hub.exe in Program Files; the one before stays as .old.
    function Install-Program {
        if (-not (Test-Path -LiteralPath $ProgramDir)) { $null = New-Item -ItemType Directory -Path $ProgramDir -Force }
        $src = Join-Path $S.Tmp 'x'
        Copy-Item -LiteralPath (Join-Path $src 'postern-hub.exe') -Destination "$Exe.new" -Force
        if (Test-Path -LiteralPath $Exe) {
            if (Test-Path -LiteralPath "$Exe.old") {
                try { Remove-Item -LiteralPath "$Exe.old" -Force }
                catch { Rename-Item -LiteralPath "$Exe.old" -NewName ('postern-hub.exe.' + [DateTime]::UtcNow.Ticks + '.old') }
            }
            # Windows lets a running program be renamed, not overwritten.
            Rename-Item -LiteralPath $Exe -NewName 'postern-hub.exe.old'
        }
        Rename-Item -LiteralPath "$Exe.new" -NewName 'postern-hub.exe'
        foreach ($f in @('LICENSE.md', 'README.md')) {
            if (Test-Path -LiteralPath (Join-Path $src $f)) { Copy-Item -LiteralPath (Join-Path $src $f) -Destination $ProgramDir -Force }
        }
        # The update helper only runs a binary owned by SYSTEM, Administrators or TrustedInstaller.
        $acl = Get-Acl -LiteralPath $Exe
        $acl.SetOwner($SidAdmins)
        Set-Acl -LiteralPath $Exe -AclObject $acl
    }

    function Restore-Program {
        if (-not (Test-Path -LiteralPath "$Exe.old")) { return $false }
        $failed = ''
        if (Test-Path -LiteralPath $Exe) {
            $failed = 'postern-hub.exe.' + [DateTime]::UtcNow.Ticks + '.failed'
            Rename-Item -LiteralPath $Exe -NewName $failed
        }
        Rename-Item -LiteralPath "$Exe.old" -NewName 'postern-hub.exe'
        if ($failed) { Remove-Item -LiteralPath (Join-Path $ProgramDir $failed) -Force -ErrorAction SilentlyContinue }
        return $true
    }

    # Set-FeedSetting: a feed other than the default (POSTERN_UPDATE_FEED) is the Hub's feed too.
    function Set-FeedSetting {
        if ($env:POSTERN_UPDATE_FEED) { Set-EnvValue $EnvFile 'POSTERN_UPDATE_FEED' $Feed }
    }

    # Write-HubEnv: the installer's settings in hub.env; anything else in it stays.
    function Write-HubEnv {
        if (-not (Test-Path -LiteralPath $EnvFile)) {
            Write-Lines $EnvFile @(
                '# Postern Hub settings, written by the installer. They apply to the service and to',
                '# postern-hub commands run as administrator. Every variable:',
                "# $Docs/configuration/",
                ''
            )
        }
        $listen = "127.0.0.1:$($S.Port)"
        if (Test-NeedsFirewallRule) { $listen = "0.0.0.0:$($S.Port)" }
        Set-EnvValue $EnvFile 'POSTERN_DATA_DIR' $DataDir
        Set-EnvValue $EnvFile 'POSTERN_KEY_FILE' $KeyFile
        Set-EnvValue $EnvFile 'POSTERN_LISTEN' $listen
        $url = Get-PublicUrl
        if ($url) { Set-EnvValue $EnvFile 'POSTERN_PUBLIC_URL' $url } else { Clear-EnvValue $EnvFile 'POSTERN_PUBLIC_URL' }
        if ($S.Access -eq 'lan') { Set-EnvValue $EnvFile 'POSTERN_TRUST_PROXY' 'false' } else { Set-EnvValue $EnvFile 'POSTERN_TRUST_PROXY' 'true' }
        if ($S.Access -eq 'cloudflare') {
            Set-EnvValue $EnvFile 'POSTERN_CLIENT_IP_HEADER' 'CF-Connecting-IP'
            Set-EnvValue $EnvFile 'POSTERN_TRUSTED_PROXIES' '127.0.0.1,::1'
        } else {
            Clear-EnvValue $EnvFile 'POSTERN_CLIENT_IP_HEADER'
            Clear-EnvValue $EnvFile 'POSTERN_TRUSTED_PROXIES'
        }
        Set-EnvValue $EnvFile 'POSTERN_SELF_UPDATE' 'windows'
        Set-FeedSetting
        Reset-FileAcl $EnvFile
    }

    # Set-ServicePath NAME "command line": the program a service runs (CIM: no quoting trouble).
    function Set-ServicePath([string]$Name, [string]$CommandLine) {
        $svc = Get-ServiceInfo $Name
        if ($svc.PathName -eq $CommandLine) { return }
        $r = Invoke-CimMethod -InputObject $svc -MethodName Change -Arguments @{ PathName = $CommandLine }
        if ($r.ReturnValue -ne 0) { throw "could not change the program of $Name (Win32_Service.Change: $($r.ReturnValue))" }
    }

    # Register-Service NAME "Display" "command line" "Description" START: creates or corrects it.
    function Register-Service([string]$Name, [string]$Display, [string]$CommandLine, [string]$Description, [string]$Start) {
        if ($null -eq (Get-ServiceInfo $Name)) {
            Add-InstallLog "create service $Name"
            try {
                New-Service -Name $Name -BinaryPathName $CommandLine -DisplayName $Display -StartupType Manual | ForEach-Object { $_.Dispose() }
            } catch {
                throw "Windows could not create the service $Name ($($_.Exception.Message)). If it was removed a moment ago, close the Services window and run the installer again, or restart Windows."
            }
        }
        Set-ServicePath $Name $CommandLine
        Invoke-Checked 'sc.exe' @('config', $Name, 'start=', $Start, 'DisplayName=', $Display)
        Invoke-Checked 'sc.exe' @('description', $Name, $Description)
    }

    function Register-HubServices {
        $q = '"' + $Exe + '"'
        Register-Service $HubService 'Postern Hub' "$q serve" 'Postern Hub: self-hosted mail sync. https://posternmail.app' 'delayed-auto'
        # A virtual account: no password, no rights beyond the folders' permissions.
        Invoke-Checked 'sc.exe' @('config', $HubService, 'obj=', "NT SERVICE\$HubService")
        Invoke-Checked 'sc.exe' @('sidtype', $HubService, 'unrestricted')
        # Restarted after a crash: three tries, 10 s apart; the count resets after a day.
        Invoke-Checked 'sc.exe' @('failure', $HubService, 'reset=', '86400', 'actions=', 'restart/10000/restart/10000/restart/10000')
        Invoke-Checked 'sc.exe' @('failureflag', $HubService, '1')

        Register-Service $UpdateService 'Postern Hub updates' "$q update-apply" 'Installs an update the Postern Hub downloaded and checked. Started by the Hub.' 'demand'
        Invoke-Checked 'sc.exe' @('config', $UpdateService, 'obj=', 'LocalSystem')
        # The Hub (its service SID) may start and query the helper, and nothing else.
        if (-not $S.HubSid) { $S.HubSid = Get-ServiceSid $HubService }
        $ErrorActionPreference = 'Continue'
        $sd = ((& sc.exe sdshow $UpdateService 2>&1 | ForEach-Object { "$_" }) | Where-Object { $_ -match '^D:' }) -join ''
        $ErrorActionPreference = 'Stop'
        if (-not $sd) { throw "could not read the permissions of $UpdateService" }
        $ace = "(A;;RPLCLORC;;;$($S.HubSid))"
        $sd = $sd -replace ('\([^()]*;' + [regex]::Escape($S.HubSid) + '\)'), ''
        $i = $sd.IndexOf('S:')
        if ($i -ge 0) { $sd = $sd.Substring(0, $i) + $ace + $sd.Substring($i) } else { $sd = $sd + $ace }
        Invoke-Checked 'sc.exe' @('sdset', $UpdateService, $sd)
    }

    # Wait-ServiceState NAME STATE SECONDS: $true once the service is in STATE.
    function Wait-ServiceState([string]$Name, [string]$State, [int]$Seconds) {
        $deadline = [DateTime]::UtcNow.AddSeconds($Seconds)
        while ([DateTime]::UtcNow -lt $deadline) {
            $svc = Get-ServiceInfo $Name
            if ($null -eq $svc) { return ($State -eq 'Stopped') }
            if ($svc.State -eq $State) { return $true }
            Start-Sleep -Milliseconds 500
        }
        return $false
    }

    function Stop-ServiceAndWait([string]$Name) {
        $svc = Get-ServiceInfo $Name
        if ($null -eq $svc -or $svc.State -eq 'Stopped') { return }
        $processId = [int]$svc.ProcessId
        $null = Invoke-Native 'sc.exe' @('stop', $Name)
        if (-not (Wait-ServiceState $Name 'Stopped' 60)) { Add-InstallLog "$Name did not stop within a minute" }
        if ($processId -gt 0) {
            $p = Get-Process -Id $processId -ErrorAction SilentlyContinue
            if ($p -and -not $p.WaitForExit(30000)) {
                Add-InstallLog "stopping process $processId of $Name by force"
                Stop-Process -Id $processId -Force -ErrorAction SilentlyContinue
            }
        }
    }

    # Start-ServiceAndWait NAME: starts it; throws with the reason when it doesn't keep running.
    function Start-ServiceAndWait([string]$Name) {
        $code = Invoke-Native 'sc.exe' @('start', $Name)
        if ($code -ne 0 -and $code -ne 1056) { throw "Windows could not start $Name (sc.exe start: error $code)" }
        $deadline = [DateTime]::UtcNow.AddSeconds(60)
        while ([DateTime]::UtcNow -lt $deadline) {
            $svc = Get-ServiceInfo $Name
            if ($svc.State -eq 'Running') { return }
            if ($svc.State -eq 'Stopped') { throw "$Name stopped right after it started (exit code $($svc.ExitCode), $($svc.ServiceSpecificExitCode))" }
            Start-Sleep -Milliseconds 500
        }
        throw "$Name did not start within a minute"
    }

    function Remove-ServiceIfAny([string]$Name) {
        if ($null -eq (Get-ServiceInfo $Name)) { return }
        Stop-ServiceAndWait $Name
        Invoke-Checked 'sc.exe' @('delete', $Name)
    }

    # Get-HubInfo: the body of /api/v1/info, or $null.
    function Get-HubInfo {
        try {
            $req = [System.Net.WebRequest]::Create("http://127.0.0.1:$($S.Port)/api/v1/info")
            $req.Proxy = $null
            $req.Timeout = 3000
            $resp = $req.GetResponse()
            try {
                if ([int]$resp.StatusCode -ne 200) { return $null }
                $sr = New-Object System.IO.StreamReader($resp.GetResponseStream())
                return $sr.ReadToEnd()
            } finally { $resp.Close() }
        } catch {
            return $null
        }
    }

    # Wait-Healthy: the Hub answers /api/v1/info within 90 s (with the new version, if it says).
    function Wait-Healthy {
        $deadline = [DateTime]::UtcNow.AddSeconds(90)
        while ([DateTime]::UtcNow -lt $deadline) {
            $body = Get-HubInfo
            if ($body) {
                $v = ''
                try { $v = [string]($body | ConvertFrom-Json).version } catch { $null = $_ }
                if (-not $v -or -not $S.NewVersion -or $v.TrimStart('v') -eq $S.NewVersion) {
                    $S.Info = $body
                    return
                }
            }
            Start-Sleep -Seconds 1
        }
        throw "the Hub did not answer on http://127.0.0.1:$($S.Port)/api/v1/info within 90 seconds"
    }

    function Get-SetupCode {
        $f = Join-Path $DataDir 'setup-code'
        if (Test-Path -LiteralPath $f) { return ((Get-Content -LiteralPath $f -Raw) -replace '\s', '') }
        return ''
    }

    # ----------------------------------------------------------- firewall

    function Remove-OwnRules([string]$Prefix = $RulePrefix) {
        foreach ($r in @(Get-NetFirewallRule -Name "$Prefix*" -ErrorAction SilentlyContinue)) {
            Add-InstallLog "remove firewall rule $($r.Name)"
            Remove-NetFirewallRule -Name $r.Name
        }
    }

    function Set-FirewallRules {
        Remove-OwnRules
        $made = @()
        if (Test-NeedsFirewallRule) {
            $n = "$($RulePrefix)TCP-$($S.Port)"
            $null = New-NetFirewallRule -Name $n -DisplayName "Postern Hub (TCP $($S.Port))" -Group 'Postern Hub' `
                -Description 'Lets devices reach the Postern Hub. Made by the Postern installer.' `
                -Direction Inbound -Protocol TCP -LocalPort $S.Port -Program $Exe -Action Allow -Profile Domain, Private
            Add-InstallLog "firewall rule $n"
            $made += $n
        }
        if ($S.Access -eq 'domain') {
            $n = "$($RulePrefix)Caddy-TCP-80-443"
            $null = New-NetFirewallRule -Name $n -DisplayName 'Postern Hub, Caddy (TCP 80, 443)' -Group 'Postern Hub' `
                -Description 'Lets browsers and apps reach the Postern Hub through Caddy. Made by the Postern installer.' `
                -Direction Inbound -Protocol TCP -LocalPort 80, 443 -Program $CaddyExe -Action Allow -Profile Any
            $n2 = "$($RulePrefix)Caddy-UDP-443"
            $null = New-NetFirewallRule -Name $n2 -DisplayName 'Postern Hub, Caddy (UDP 443, HTTP/3)' -Group 'Postern Hub' `
                -Description 'HTTP/3 for Caddy. Made by the Postern installer.' `
                -Direction Inbound -Protocol UDP -LocalPort 443 -Program $CaddyExe -Action Allow -Profile Any
            Add-InstallLog "firewall rules $n, $n2"
            $made += $n, $n2
        }
        $S.Rules = $made
    }

    # ----------------------------------------------------------- access

    function Install-Caddy {
        $rel = Get-WebText 'https://api.github.com/repos/caddyserver/caddy/releases/latest' | ConvertFrom-Json
        $v = ([string]$rel.tag_name).TrimStart('v')
        if ($v -notmatch $SemVer) { throw "GitHub names no valid Caddy release ($($rel.tag_name))" }
        $zipName = "caddy_$($v)_windows_$($S.Arch).zip"
        $sumName = "caddy_$($v)_checksums.txt"
        $base = "https://github.com/caddyserver/caddy/releases/download/v$v"
        $zip = Join-Path $S.Tmp $zipName
        $sums = Join-Path $S.Tmp $sumName
        Save-WebFile "$base/$zipName" $zip
        Save-WebFile "$base/$sumName" $sums
        $line = @(Get-Content -LiteralPath $sums | Where-Object { $_ -match ('\s\*?' + [regex]::Escape($zipName) + '$') })
        if ($line.Count -ne 1) { throw "$sumName does not list $zipName" }
        $want = ($line[0] -split '\s+')[0].ToLowerInvariant()
        if ($want.Length -eq 64) { $got = (Get-FileHash -LiteralPath $zip -Algorithm SHA256).Hash.ToLowerInvariant() }
        else { $got = Get-Sha512Hex $zip }
        if ($got -ne $want) { throw "Caddy $v does not match its published checksum" }
        Add-InstallLog "Caddy $v, checksum ok"
        $x = Join-Path $S.Tmp 'caddy'
        Expand-Archive -LiteralPath $zip -DestinationPath $x -Force
        if (-not (Test-Path -LiteralPath (Join-Path $x 'caddy.exe'))) { throw "$zipName has no caddy.exe" }
        if (-not (Test-Path -LiteralPath $ProgramDir)) { $null = New-Item -ItemType Directory -Path $ProgramDir -Force }
        Stop-ServiceAndWait $CaddyService
        Copy-Item -LiteralPath (Join-Path $x 'caddy.exe') -Destination $CaddyExe -Force
    }

    function Set-Caddy {
        if (-not (Test-Path -LiteralPath $CaddyExe)) { Install-Caddy }
        $sid = Get-ServiceSid $CaddyService
        foreach ($d in @($CaddyDir, (Join-Path $CaddyDir 'data'), (Join-Path $CaddyDir 'config'))) {
            if (-not (Test-Path -LiteralPath $d)) { $null = New-Item -ItemType Directory -Path $d -Force }
        }
        Set-OwnAcl $CaddyDir @(
            (New-Rule $SidSystem 'FullControl'),
            (New-Rule $SidAdmins 'FullControl'),
            (New-Rule $sid 'Modify')
        )
        $fwd = ($CaddyDir -replace '\\', '/')
        $lines = @(
            '# Postern Hub, written by the Postern installer. See deploy/caddy/Caddyfile.',
            '{',
            "`tadmin off",
            "`tlog {",
            "`t`toutput file $fwd/caddy.log",
            "`t}",
            '}',
            '',
            "$($S.Domain) {"
        )
        if ($S.Email) { $lines += "`ttls $($S.Email)" }
        $lines += @(
            "`tencode zstd gzip",
            "`trequest_body {",
            "`t`tmax_size 40MB",
            "`t}",
            "`treverse_proxy 127.0.0.1:$($S.Port) {",
            "`t`tflush_interval -1",
            "`t}",
            '}'
        )
        Write-Lines $CaddyFile $lines
        Invoke-Checked $CaddyExe @('validate', '--config', $CaddyFile, '--adapter', 'caddyfile')
        $cmd = '"' + $CaddyExe + '" run --config "' + $CaddyFile + '" --adapter caddyfile'
        Register-Service $CaddyService 'Postern Hub web server (Caddy)' $cmd 'Serves the Postern Hub with HTTPS. Made by the Postern installer.' 'auto'
        Invoke-Checked 'sc.exe' @('config', $CaddyService, 'obj=', "NT SERVICE\$CaddyService")
        Invoke-Checked 'sc.exe' @('sidtype', $CaddyService, 'unrestricted')
        Invoke-Checked 'sc.exe' @('failure', $CaddyService, 'reset=', '86400', 'actions=', 'restart/10000/restart/10000/restart/10000')
        # Certificates and Caddy's own state in its folder, not in a profile.
        $key = "HKLM:\SYSTEM\CurrentControlSet\Services\$CaddyService"
        $envs = [string[]]@("XDG_DATA_HOME=$CaddyDir\data", "XDG_CONFIG_HOME=$CaddyDir\config")
        $null = New-ItemProperty -Path $key -Name 'Environment' -PropertyType MultiString -Value $envs -Force
        $S.CaddyOurs = $true
        Stop-ServiceAndWait $CaddyService
        Start-ServiceAndWait $CaddyService
    }

    function Remove-Caddy {
        Remove-ServiceIfAny $CaddyService
        if (Test-Path -LiteralPath $CaddyExe) { Remove-Item -LiteralPath $CaddyExe -Force }
        Remove-OwnRules "$($RulePrefix)Caddy-"
        $S.CaddyOurs = $false
    }

    function Install-Tailscale {
        $msi = Join-Path $S.Tmp "tailscale-setup-latest-$($S.Arch).msi"
        Save-WebFile "https://pkgs.tailscale.com/stable/tailscale-setup-latest-$($S.Arch).msi" $msi
        if (-not (Test-Publisher $msi 'Tailscale')) { throw 'the Tailscale installer is not signed by Tailscale' }
        # Unattended: Tailscale keeps running when nobody is signed in to Windows.
        Install-Msi $msi @('TS_UNATTENDEDMODE=always')
        $S.TsInstalled = $true
        $deadline = [DateTime]::UtcNow.AddSeconds(60)
        while ([DateTime]::UtcNow -lt $deadline) {
            Find-Tailscale
            if ($S.TsExe) { return }
            Start-Sleep -Seconds 1
        }
        throw 'Tailscale was installed, but tailscale.exe is not there'
    }

    function Connect-Tailscale {
        if ($S.TsState -eq 'ok') { return }
        if ($env:TS_AUTHKEY) {
            Invoke-Step 'Sign in to Tailscale' { Invoke-Checked $S.TsExe @('up', '--unattended', "--auth-key=$env:TS_AUTHKEY") }
        } elseif ($S.Interactive) {
            Out ''
            Out '  Sign in to Tailscale: open the link below in a browser. The install goes on afterwards.'
            $ErrorActionPreference = 'Continue'
            & $S.TsExe up --unattended
            $code = $LASTEXITCODE
            $ErrorActionPreference = 'Stop'
            if ($code -ne 0) { Stop-Installer "Tailscale sign-in did not finish. Run 'tailscale up --unattended', then the installer again." }
        } else {
            Stop-Installer "Tailscale is not signed in. Run 'tailscale up --unattended' (or set TS_AUTHKEY), then the installer again."
        }
        Find-Tailscale
        if ($S.TsState -ne 'ok') { Stop-Installer 'Tailscale is still not signed in' }
    }

    function Install-Cloudflared {
        $msi = Join-Path $S.Tmp 'cloudflared-windows-amd64.msi'
        # Cloudflare publishes an x64 MSI only; Windows on ARM runs it emulated.
        Save-WebFile 'https://github.com/cloudflare/cloudflared/releases/latest/download/cloudflared-windows-amd64.msi' $msi
        if (-not (Test-Publisher $msi 'Cloudflare')) { throw 'the cloudflared installer is not signed by Cloudflare' }
        Install-Msi $msi
        $S.CfInstalled = $true
        Find-Cloudflared
        if (-not $S.CfExe) { throw 'cloudflared was installed, but cloudflared.exe is not there' }
    }

    function Set-Tunnel {
        if (-not $S.CfExe) { Install-Cloudflared }
        if ($null -ne (Get-ServiceInfo 'Cloudflared')) {
            Add-InstallLog 'cloudflared already runs as a service: not replacing it'
            return
        }
        Invoke-Checked $S.CfExe @('service', 'install', $S.TunnelToken)
    }

    function Set-Access {
        if ($S.Access -eq 'domain') { Invoke-Step "Set up Caddy for $($S.Domain)" { Set-Caddy } }
        if ($S.Access -eq 'tailscale') {
            if ($S.TsState -eq 'missing') { Invoke-Step 'Install Tailscale' { Install-Tailscale } }
            Connect-Tailscale
            Invoke-Step 'Serve the Hub on your tailnet' { Invoke-Checked $S.TsExe @('serve', '--bg', $S.Port) }
            Find-Tailscale
            if (-not $S.TsName) { Stop-Installer "could not read this machine's Tailscale name from 'tailscale status'" }
        }
        if ($S.Access -eq 'cloudflare' -and $S.TunnelToken) { Invoke-Step 'Set up the Cloudflare Tunnel' { Set-Tunnel } }
    }

    # Clear-OldAccess: what an earlier run set up for another way in.
    function Clear-OldAccess {
        $old = [string](Get-StateValue 'access')
        if ($S.Access -ne 'domain' -and ($S.CaddyOurs -or $null -ne (Get-ServiceInfo $CaddyService))) {
            Invoke-Step 'Remove Caddy (no longer used)' { Remove-Caddy }
        }
        if ($old -eq 'tailscale' -and $S.Access -ne 'tailscale') {
            Write-Note '  Tailscale still serves the Hub on your tailnet. Stop that with: tailscale serve --https=443 off'
        }
    }

    # ----------------------------------------------------------- state

    function Save-State {
        $o = New-Object PSObject -Property ([ordered]@{
                schema = 1
                access = $S.Access
                address = $S.Address
                domain = $S.Domain
                email = $S.Email
                proxyWhere = $S.ProxyWhere
                port = [int]$S.Port
                channel = $S.Channel
                version = $S.NewVersion
                firewallRules = @($S.Rules)
                caddy = [bool]$S.CaddyOurs
                tailscaleInstalled = [bool]$S.TsInstalled
                cloudflaredInstalled = [bool]$S.CfInstalled
                updated = [DateTime]::UtcNow.ToString('yyyy-MM-ddTHH:mm:ssZ')
            })
        Write-Lines $StateFile @(($o | ConvertTo-Json -Depth 3))
        Reset-FileAcl $StateFile
    }

    # ----------------------------------------------------------- install

    function Invoke-Install {
        Show-Header 5
        Out 'Installing' 'White'
        Out ''
        New-TempDir
        Get-Hub
        Invoke-Step 'Prepare the folders and their permissions' { Set-Layout }
        # Tailscale first: its name is the Hub's address.
        if ($S.Access -eq 'tailscale') { Set-Access }
        Invoke-Step "Install Postern Hub $($S.NewVersion) in $ProgramDir" {
            Stop-ServiceAndWait $HubService
            Install-Program
        }
        Invoke-Step "Write $EnvFile" { Write-HubEnv }
        Invoke-Step "Set up the services $HubService and $UpdateService" { Register-HubServices }
        Clear-OldAccess
        Invoke-Step 'Set up Windows Firewall' { Set-FirewallRules }
        Invoke-Step "Start $HubService" { Start-ServiceAndWait $HubService }
        Save-State
        Invoke-Step 'Wait for the Hub to answer' { Wait-Healthy }
        if ($S.Access -ne 'tailscale') { Set-Access }
        Save-State
        Show-Finish
    }

    function Show-Finish {
        $url = Get-PublicUrl
        $code = Get-SetupCode
        Show-Header 6
        Out "Postern Hub $($S.NewVersion) is running." 'Green'
        Out ''
        Out 'Open        ' -NoNewline
        if ($S.Access -in @('lan', 'tailscale')) {
            Out $url 'Cyan'
        } elseif ($S.Access -eq 'domain') {
            Out $url 'Cyan' -NoNewline
            Out "   (once $($S.Domain) points here and ports 80 and 443 are open)" 'DarkGray'
        } else {
            Out $url 'Cyan' -NoNewline
            Out '   (after the step below)' 'DarkGray'
        }
        if ($code) {
            Out 'Setup code  ' -NoNewline
            Out $code 'White' -NoNewline
            Out '   (the setup page asks for it)' 'DarkGray'
        } elseif ($S.Info -match '"setupRequired"\s*:\s*false') {
            Out 'This Hub is already set up: sign in with your account.'
        }
        $target = '127.0.0.1'
        if ($S.ProxyWhere -eq 'elsewhere') { $target = Get-LanIp }
        if ($S.Access -eq 'proxy') {
            Out ''
            Out 'Point your proxy at the Hub' 'White'
            Out "  Forward https://$($S.Domain) to http://$($target):$($S.Port)"
            Out '  with WebSockets (/api/v1/ws), request bodies up to 40 MB, and the X-Forwarded-For,'
            Out '  X-Forwarded-Proto and X-Forwarded-Host headers. For Caddy that is all of it:'
            Out ''
            Out "    $($S.Domain) {"
            Out "        reverse_proxy $($target):$($S.Port)"
            Out '    }'
            Out ''
            Out "  IIS, nginx and Traefik: $Docs/reach/reverse-proxy/"
            if ($S.ProxyWhere -eq 'elsewhere') {
                Out '  The Hub trusts forwarded headers from private addresses (10/8, 172.16/12, 192.168/16).'
                Out "  Windows Firewall lets port $($S.Port) in from Domain and Private networks."
            }
        } elseif ($S.Access -eq 'cloudflare') {
            Out ''
            Out 'In Cloudflare' 'White'
            Out "  Zero Trust, Networks, Tunnels: give your tunnel the public host name $($S.Domain)"
            Out "  with the service http://localhost:$($S.Port)."
            if (-not $S.TunnelToken) { Out '  (cloudflared on this machine was left as it is.)' }
            Out "  More, including Cloudflare Access: $Docs/reach/cloudflare/"
        } elseif ($S.Access -eq 'lan') {
            Out ''
            Write-Note "Plain HTTP on your network: no passkeys, no Google sign-in. Phones: $Docs/reach/lan/"
            Write-Note "Windows Firewall lets port $($S.Port) in from Domain and Private networks."
            try {
                $public = @(Get-NetConnectionProfile -ErrorAction Stop | Where-Object { "$($_.NetworkCategory)" -eq 'Public' })
                if ($public.Count -gt 0) {
                    Write-Warn "Windows treats the network '$($public[0].Name)' as Public, so devices on it can't reach the Hub. To make it Private: Set-NetConnectionProfile -InterfaceIndex $($public[0].InterfaceIndex) -NetworkCategory Private"
                }
            } catch { $null = $_ }
        }
        if ($TestKey) {
            Out ''
            Write-Warn "this Hub was installed with the test key from POSTERN_UPDATE_TEST_KEY, from $Feed."
        }
        Out ''
        Out 'Next' 'White'
        Out '  1. Open the address and create your account. You become the Hub''s admin.'
        Out '  2. Add a mailbox: the Hub finds the settings for Gmail, Microsoft, iCloud and others.'
        Out "  3. Get the apps: $Downloads"
        Out '  4. Back up the master key, and keep it apart from your data backups:'
        Out "       Copy-Item '$KeyFile' `"`$HOME\hub.key`""
        Out ''
        Out "Updates     automatic; by hand: $OptionsCmd -Update"
        Out "Logs        Get-Content '$HubLog' -Tail 50 -Wait"
        Out "Guide       $Docs/setup/"
        Out ''
    }

    # ----------------------------------------------------------- update and uninstall

    function Test-LayoutComplete {
        return (Test-Path -LiteralPath $StateFile) -and ($null -ne (Get-ServiceInfo $HubService)) -and
            ($null -ne (Get-ServiceInfo $UpdateService)) -and ((Get-EnvValue $EnvFile 'POSTERN_SELF_UPDATE') -eq 'windows')
    }

    function Invoke-Update {
        if (-not $S.Existing) { Stop-Installer "no Postern Hub is installed here. Install one with: $InstallCmd" }
        if (-not (Test-Path -LiteralPath $EnvFile) -and $null -eq $S.Prev) {
            Stop-Installer "this Hub has no settings in $EnvFile. Run the installer without -Update to set it up; data in $DataDir stays."
        }
        if (-not $S.Port) { $S.Port = '8080' }
        if (-not $S.Channel) { $S.Channel = 'stable' }
        if ($S.Channel -notin @('stable', 'beta')) { Stop-Installer '-Channel is stable or beta' }
        if (-not $S.Access) { $S.Access = 'proxy'; $S.ProxyWhere = 'here' }
        $helper = Get-ServiceInfo $UpdateService
        if ($helper -and $helper.State -ne 'Stopped') { Stop-Installer 'the Hub is installing an update right now. Wait a minute and run this again.' }
        Out ''
        Out 'Postern Hub update' 'White' -NoNewline
        Out "   installed: $(Get-VersionText), Windows service, $($S.Channel)" 'DarkGray'
        Out ''
        New-TempDir
        if (-not $S.Version) {
            $m = Get-Manifest
            if ($S.ExistingVersion -and [string]$m.version -eq $S.ExistingVersion -and (Test-LayoutComplete)) {
                Out "Already up to date ($($S.ExistingVersion))."
                return
            }
        }
        Get-Hub
        Invoke-Step 'Check the folders and their permissions' { Set-Layout }
        Invoke-Step 'Stop the Hub' { Stop-ServiceAndWait $HubService }
        Invoke-Step "Install Postern Hub $($S.NewVersion)" { Install-Program }
        Invoke-Step 'Check hub.env and the services' {
            if (-not (Test-Path -LiteralPath $EnvFile)) { Write-HubEnv }
            Set-EnvValue $EnvFile 'POSTERN_SELF_UPDATE' 'windows'
            if (-not (Get-EnvValue $EnvFile 'POSTERN_DATA_DIR')) { Set-EnvValue $EnvFile 'POSTERN_DATA_DIR' $DataDir }
            if (-not (Get-EnvValue $EnvFile 'POSTERN_KEY_FILE')) { Set-EnvValue $EnvFile 'POSTERN_KEY_FILE' $KeyFile }
            Set-FeedSetting
            Reset-FileAcl $EnvFile
            Register-HubServices
        }
        $ok = Invoke-Step "Start Postern Hub $($S.NewVersion)" { Start-ServiceAndWait $HubService } -Soft
        if ($ok) { $ok = Invoke-Step 'Wait for the Hub to answer' { Wait-Healthy } -Soft }
        if (-not $ok) {
            $back = 'the previous version'
            if ($S.ExistingVersion) { $back = $S.ExistingVersion }
            Write-Warn "the new Hub did not start: going back to $back"
            $restored = $false
            try {
                Stop-ServiceAndWait $HubService
                $restored = Restore-Program
                if ($restored) {
                    $S.NewVersion = $S.ExistingVersion
                    Start-ServiceAndWait $HubService
                    Wait-Healthy
                }
            } catch { Add-InstallLog "rollback: $($_.Exception.Message)" }
            if ($restored) { Stop-Installer "the update did not work; the previous version is back. See the Hub's log: $HubLog" }
            Stop-Installer "the update did not work, and there was no previous version to go back to. See the Hub's log: $HubLog"
        }
        Save-State
        Out ''
        Out "Postern Hub $($S.NewVersion) is running." 'Green'
    }

    function Invoke-Uninstall {
        if (-not $S.Existing) { Stop-Installer 'no Postern Hub is installed here' }
        if ($S.Interactive) {
            if (-not (Confirm-Answer 'Remove the Postern Hub from this machine? Your data stays.' 'y')) { return }
        }
        Out ''
        Invoke-Step 'Stop and remove the services' {
            Remove-ServiceIfAny $UpdateService
            Remove-ServiceIfAny $HubService
            Remove-ServiceIfAny $CaddyService
        }
        Invoke-Step 'Remove the firewall rules' { Remove-OwnRules }
        Invoke-Step "Remove $ProgramDir" {
            if (Test-Path -LiteralPath $ProgramDir) { Remove-Item -LiteralPath $ProgramDir -Recurse -Force }
        }
        if (Test-Path -LiteralPath $StateFile) { Remove-Item -LiteralPath $StateFile -Force }
        Out ''
        Out 'Removed the program, its services and firewall rules. Kept:'
        Out "  $EnvFile    settings"
        Out "  $DataDir    mail, database, backups"
        Out "  $KeyDir     the master key"
        Out "  $LogDir    logs"
        if (Test-Path -LiteralPath $CaddyDir) { Out "  $CaddyDir    Caddy's certificates" }
        Out ''
        Out 'To delete the data for good, which cannot be undone:'
        Out "  Remove-Item -Recurse -Force '$RootDir'"
        $old = [string](Get-StateValue 'access')
        if ($old -eq 'tailscale') {
            Out ''
            Out 'Tailscale still serves the old port. Stop that with: tailscale serve --https=443 off'
        }
        if ($old -eq 'cloudflare' -and $null -ne (Get-ServiceInfo 'Cloudflared')) {
            Out ''
            Out 'cloudflared still runs the tunnel. Remove it with: cloudflared service uninstall'
        }
    }

    # ----------------------------------------------------------- main

    function Show-Usage {
        Out @"
Postern Hub installer for Windows

  $InstallCmd
  $OptionsCmd [options]

Run PowerShell as administrator. With no options it asks a few questions. Each answer also
has an option, and -Yes runs without questions.

How people reach it
  -Access MODE          lan         this machine's address on your network (plain HTTP)
                        domain      a domain with HTTPS through Caddy
                        proxy       behind your own reverse proxy
                        tailscale   only on your tailnet, with HTTPS (tailscale serve)
                        cloudflare  a Cloudflare Tunnel
  -Address HOST         lan: the address devices use (default: this machine's IP address)
  -Domain NAME          domain, proxy, cloudflare: the host name, e.g. mail.example.com
  -Email ADDRESS        domain: email for Let's Encrypt notices (optional)
  -ProxyElsewhere       proxy: the proxy runs on another machine
  -TunnelToken TOKEN    cloudflare: the tunnel's token (or POSTERN_TUNNEL_TOKEN). Leave it
                        out when cloudflared already runs on this machine.
                        Tailscale signs in with TS_AUTHKEY when it is set.

Options
  -Port N               the Hub's port on this machine (default 8080)
  -Channel NAME         stable (default) or beta
  -Version X.Y.Z        install this version instead of the newest
  -Yes                  no questions: use the options and the defaults

Other commands
  -Update               update an installed Hub to the newest version
  -Uninstall            remove the Hub; your data and settings stay
  -Help                 this text

The Hub runs as the service $HubService from $ProgramDir;
settings, data, key and logs are in $BaseDir.
The feed is $Feed (POSTERN_UPDATE_FEED). Log: $($S.Log)
Guide: $Docs/setup/
"@
    }

    function Invoke-Main {
        Initialize-Output
        if ($Help) { Show-Usage; return }
        if ($Update -and $Uninstall) { Stop-Installer '-Update and -Uninstall do not go together' }
        if ($S.Version -and $S.Version -notmatch $SemVer) { Stop-Installer '-Version must look like 1.2.3' }
        if ($S.Port -and -not (Test-Port $S.Port)) { Stop-Installer '-Port must be a number from 1 to 65535' }
        if ($TestKey) {
            $k = $null
            try { $k = [Convert]::FromBase64String($PubKey) } catch { $k = $null }
            if ($null -eq $k -or $k.Length -ne 32) { Stop-Installer 'POSTERN_UPDATE_TEST_KEY is not a raw Ed25519 public key in base64 (32 bytes)' }
            Write-Warn 'POSTERN_UPDATE_TEST_KEY is set: downloads are checked against that TEST key, not the Postern release key. For tests only.'
        }
        Initialize-Machine

        if ($S.Action -eq 'update') { Invoke-Update; return }
        if ($S.Action -eq 'uninstall') { Invoke-Uninstall; return }

        if ($S.Existing -and $S.Interactive) {
            Show-Header 1
            Out "A Postern Hub is already installed here ($(Get-VersionText), Windows service)."
            Out ''
            $what = Read-Choice 'update' @(
                @('update', 'Update it', 'Install the newest version. Settings and data stay.'),
                @('change', 'Change how it is set up', 'Go through the questions again. Data stays.'),
                @('uninstall', 'Remove it', 'Data and settings stay.'),
                @('quit', 'Quit', 'Change nothing.')
            )
            if ($what -eq 'update') { $S.Action = 'update'; Invoke-Update; return }
            if ($what -eq 'uninstall') { $S.Action = 'uninstall'; Invoke-Uninstall; return }
            if ($what -eq 'quit') { return }
        }

        if ($S.Interactive) {
            Show-Machine
            Show-Access
            Show-Options
            Resolve-Answers
            if (-not (Show-Review)) { Out 'Nothing was changed.'; return }
        } else {
            if (-not $S.Yes) { Write-Note 'No console to ask questions in: using the options and the defaults (as with -Yes).' }
            Resolve-Answers
            Out "Installing Postern Hub (Windows service), reached $(Get-AccessLabel)."
        }
        Invoke-Install
    }

    try {
        Invoke-Main
        $PosternInstallerResult.Ok = $true
    } catch {
        if ($S.Fatal) {
            try { if ($S.LogReady) { Add-InstallLog ('error: ' + $S.Fatal) } } catch { $null = $_ }
            Out ''
            Out 'error: ' 'Red' -NoNewline
            Out $S.Fatal
        } else {
            $e = $_
            try {
                Add-InstallLog ('error: ' + $e.Exception.Message)
                Add-InstallLog $e.ScriptStackTrace
            } catch { $null = $_ }
            Out ''
            Out 'error: ' 'Red' -NoNewline
            Out "$($e.Exception.Message) (line $($e.InvocationInfo.ScriptLineNumber)). The installer stopped there."
            if ($S.LogReady) { Out "The log is in $($S.Log)." }
        }
    } finally {
        if ($S.Tmp -and (Test-Path -LiteralPath $S.Tmp)) { Remove-Item -LiteralPath $S.Tmp -Recurse -Force -ErrorAction SilentlyContinue }
    }
}

$PosternInstallerOk = $PosternInstallerResult.Ok
Remove-Variable -Name PosternInstallerResult -ErrorAction SilentlyContinue
# Run as a file (powershell -File install.ps1), a failure is exit code 1. Run with "| iex" or as
# a script block, exit would close your PowerShell, so it isn't used. (Marker: postern-install-ps1.)
if (-not $PosternInstallerOk -and $MyInvocation.MyCommand.CommandType -eq 'ExternalScript' -and
    "$($MyInvocation.MyCommand.ScriptContents)".Contains('(Marker: postern-install-ps1.)')) {
    exit 1
}
Remove-Variable -Name PosternInstallerOk -ErrorAction SilentlyContinue
