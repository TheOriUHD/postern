; Postern for Windows: the per-user installer (Inno Setup 6.3+). Built by scripts/package.ps1, which passes:
;   /DAppVersion=0.9.0          the version (semver; a prerelease such as 0.9.1-beta.1 is fine)
;   /DFileVersion=0.9.0.0       numeric, for the Windows version resource
;   /DArch=x64 | arm64
;   /DSourceDir=<folder>        the published app (Postern.exe, engine\postern-hub.exe, …)
;   /DOutputDir=<folder>
; Output: Postern-<version>-Setup-<arch>.exe
;
; No admin rights: everything goes to %LOCALAPPDATA%\Programs\Postern and HKCU. Uninstall removes
; what Postern registered for this user (mailto handler, Default apps entry, sign-in start,
; notification activator) and asks whether to keep the mail data in %LOCALAPPDATA%\Postern.
;
; Silent updates (Services/Updates/Installation.cs) run it with
;   /VERYSILENT /SUPPRESSMSGBOXES /NORESTART /NOCANCEL /CLOSEAPPLICATIONS /LOG=… [/RELAUNCH=1]
; It waits until Postern (the "PosternAppRunning" mutex) and its engine have exited, and with
; /RELAUNCH=1 starts the new Postern afterwards.

#ifndef AppVersion
  #error Pass /DAppVersion=<version> (scripts/package.ps1 does)
#endif
#ifndef FileVersion
  #define FileVersion "0.0.0.0"
#endif
#ifndef Arch
  #define Arch "x64"
#endif
#ifndef SourceDir
  #error Pass /DSourceDir=<published app folder>
#endif
#ifndef OutputDir
  #define OutputDir "."
#endif

#define AppName "Postern"
#define AppExe "Postern.exe"
#define AppPublisher "Postern"
#define AppURL "https://posternmail.app"
; The same AppId as Services/Updates/Installation.cs (its uninstall key is {AppId}_is1). Never change it.
#define AppId "{C05536D6-CE25-4AFB-B64A-CD0B8292D342}"

[Setup]
AppId={{#AppId}
AppName={#AppName}
AppVersion={#AppVersion}
AppVerName={#AppName} {#AppVersion}
AppPublisher={#AppPublisher}
AppPublisherURL={#AppURL}
AppSupportURL={#AppURL}
AppUpdatesURL={#AppURL}
AppCopyright=© 2026 {#AppPublisher}
VersionInfoVersion={#FileVersion}
VersionInfoProductVersion={#FileVersion}
VersionInfoProductTextVersion={#AppVersion}
VersionInfoTextVersion={#AppVersion}
VersionInfoCompany={#AppPublisher}
VersionInfoProductName={#AppName}
VersionInfoDescription={#AppName} Setup
VersionInfoCopyright=© 2026 {#AppPublisher}
; Per user, no elevation, never offers "for all users".
PrivilegesRequired=lowest
DefaultDirName={userpf}\{#AppName}
DisableDirPage=yes
DisableProgramGroupPage=yes
DisableReadyPage=yes
UsePreviousAppDir=yes
UsePreviousTasks=yes
UninstallDisplayName={#AppName}
UninstallDisplayIcon={app}\{#AppExe}
SetupIconFile=..\src\Postern.App\Assets\Postern.ico
WizardStyle=modern
WizardSizePercent=100
Compression=lzma2/max
SolidCompression=yes
LZMANumBlockThreads=4
OutputDir={#OutputDir}
OutputBaseFilename=Postern-{#AppVersion}-Setup-{#Arch}
MinVersion=10.0.17763
#if Arch == "arm64"
ArchitecturesAllowed=arm64
ArchitecturesInstallIn64BitMode=arm64
#else
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
#endif
; Files in use are handled in [Code] (it waits for Postern); the Restart Manager is the fallback.
CloseApplications=yes
CloseApplicationsFilter=*.exe,*.dll
RestartApplications=no
ChangesAssociations=yes
SetupLogging=yes
; One Postern installer at a time (an update and a manual install could otherwise overlap).
SetupMutex=PosternSetupRunning

[Languages]
Name: "en"; MessagesFile: "compiler:Default.isl"
Name: "de"; MessagesFile: "compiler:Languages\German.isl"

[CustomMessages]
en.DesktopIcon=Create a desktop shortcut
en.ShortcutsGroup=Shortcuts:
en.AppComment=Mail for all your mailboxes
en.OpenPostern=Open Postern
de.DesktopIcon=Verknüpfung auf dem Desktop erstellen
de.ShortcutsGroup=Verknüpfungen:
de.AppComment=E-Mails für alle deine Postfächer
de.OpenPostern=Postern öffnen

[Messages]
en.WelcomeLabel2=This will install [name/ver] on your computer, for you only. It doesn't need administrator rights.
de.WelcomeLabel2=[name/ver] wird nur für dich auf diesem Computer installiert. Dafür sind keine Administratorrechte nötig.

[Tasks]
Name: "desktopicon"; Description: "{cm:DesktopIcon}"; GroupDescription: "{cm:ShortcutsGroup}"; Flags: unchecked

[InstallDelete]
; The previous version's files: everything the app ships is replaced as a whole.
Type: filesandordirs; Name: "{app}\engine"
Type: filesandordirs; Name: "{app}\Assets"
Type: files; Name: "{app}\*.dll"
Type: files; Name: "{app}\*.json"
Type: files; Name: "{app}\*.pri"
Type: files; Name: "{app}\*.winmd"

[Files]
Source: "{#SourceDir}\*"; DestDir: "{app}"; Flags: ignoreversion recursesubdirs createallsubdirs

[Icons]
Name: "{userprograms}\{#AppName}"; Filename: "{app}\{#AppExe}"; WorkingDir: "{app}"; Comment: "{cm:AppComment}"
Name: "{userdesktop}\{#AppName}"; Filename: "{app}\{#AppExe}"; WorkingDir: "{app}"; Tasks: desktopicon

[Registry]
; Written by Postern itself at start (Services/Desktop/Registration.cs); listed here so that uninstalling
; removes them even when "Postern.exe --unregister" can't run.
Root: HKCU; Subkey: "Software\Classes\Postern.mailto"; Flags: uninsdeletekey dontcreatekey
Root: HKCU; Subkey: "Software\Classes\postern"; Flags: uninsdeletekey dontcreatekey
Root: HKCU; Subkey: "Software\Postern"; Flags: uninsdeletekey dontcreatekey
Root: HKCU; Subkey: "Software\RegisteredApplications"; ValueType: none; ValueName: "Postern"; Flags: uninsdeletevalue dontcreatekey
Root: HKCU; Subkey: "Software\Microsoft\Windows\CurrentVersion\Run"; ValueType: none; ValueName: "Postern"; Flags: uninsdeletevalue dontcreatekey

[Run]
; Interactive install: offer to open Postern at the end.
Filename: "{app}\{#AppExe}"; Description: "{cm:OpenPostern}"; Flags: nowait postinstall skipifsilent
; Silent update from "Restart to update" (/RELAUNCH=1): start the new version.
Filename: "{app}\{#AppExe}"; Flags: nowait; Check: ShouldRelaunch

[UninstallRun]
; Postern removes its own registrations, including the notification activator the Windows App SDK wrote.
Filename: "{app}\{#AppExe}"; Parameters: "--unregister"; Flags: runhidden waituntilterminated skipifdoesntexist; RunOnceId: "PosternUnregister"

[UninstallDelete]
; Downloaded updates are never worth keeping; the mail data is asked about below.
Type: filesandordirs; Name: "{localappdata}\Postern\updates"
Type: dirifempty; Name: "{app}"

[Code]
const
  RunningMutex = 'PosternAppRunning';

function ShouldRelaunch: Boolean;
begin
  Result := WizardSilent and (ExpandConstant('{param:RELAUNCH|0}') = '1');
end;

{ Waits up to Seconds for Postern to quit. True when it isn't running (any more). }
function WaitForPostern(Seconds: Integer): Boolean;
var
  I: Integer;
begin
  I := 0;
  while CheckForMutexes(RunningMutex) and (I < Seconds * 4) do
  begin
    Sleep(250);
    I := I + 1;
  end;
  Result := not CheckForMutexes(RunningMutex);
end;

{ Asks (or, silent, waits) until Postern isn't running. False to stop. }
function EnsurePosternClosed(Uninstalling: Boolean): Boolean;
var
  Verb: String;
begin
  Result := True;
  if not CheckForMutexes(RunningMutex) then Exit;
  if (not Uninstalling and WizardSilent) or (Uninstalling and UninstallSilent) then
  begin
    { An update: Postern started this installer as it quit. }
    Result := WaitForPostern(120);
    if not Result then Log('Postern is still running after 120 seconds; stopping.');
    Exit;
  end;
  if Uninstalling then Verb := 'uninstalling' else Verb := 'installing';
  while CheckForMutexes(RunningMutex) do
  begin
    if MsgBox('Postern is open. Quit it (from its window, or from its icon in the notification area) and click OK to continue ' + Verb + '.',
              mbInformation, MB_OKCANCEL) = IDCANCEL then
    begin
      Result := False;
      Exit;
    end;
    WaitForPostern(5);
  end;
end;

{ The engine (engine\postern-hub.exe) ends by itself a moment after Postern; waits for it, then ends it. }
procedure WaitForEngine(AppDir: String);
var
  Locator, Service, Procs, P: Variant;
  Query, Path: String;
  I, J, N: Integer;
begin
  Path := AddBackslash(AppDir) + 'engine\postern-hub.exe';
  StringChangeEx(Path, '\', '\\', True);
  StringChangeEx(Path, '''', '\''', True);
  Query := 'SELECT ProcessId, ExecutablePath FROM Win32_Process WHERE Name = ''postern-hub.exe'' AND ExecutablePath = ''' + Path + '''';
  try
    Locator := CreateOleObject('WbemScripting.SWbemLocator');
    Service := Locator.ConnectServer('.', 'root\CIMV2');
    for I := 0 to 59 do
    begin
      Procs := Service.ExecQuery(Query);
      N := Procs.Count;
      if N = 0 then Exit;
      if I = 0 then Log(Format('Waiting for %d engine process(es) to exit', [N]));
      Sleep(250);
    end;
    { Still there after 15 s: end it (it holds no state a quit Postern still needs). }
    Procs := Service.ExecQuery(Query);
    for J := 0 to Procs.Count - 1 do
    begin
      P := Procs.ItemIndex(J);
      Log(Format('Ending engine process %d', [Integer(P.ProcessId)]));
      P.Terminate();
    end;
    Sleep(500);
  except
    Log('Could not check for the engine: ' + GetExceptionMessage);
  end;
end;

function InitializeSetup: Boolean;
begin
  Result := EnsurePosternClosed(False);
end;

function PrepareToInstall(var NeedsRestart: Boolean): String;
begin
  Result := '';
  if not EnsurePosternClosed(False) then
  begin
    Result := 'Postern is still running.';
    Exit;
  end;
  WaitForEngine(ExpandConstant('{app}'));
end;

function InitializeUninstall: Boolean;
begin
  Result := EnsurePosternClosed(True);
end;

procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
var
  Data, Aumid, Guid: String;
  Remove: Boolean;
begin
  if CurUninstallStep = usUninstall then
    WaitForEngine(ExpandConstant('{app}'));
  if CurUninstallStep <> usPostUninstall then Exit;
  { The notification activator: Postern.exe --unregister removes it; these are its keys in case it couldn't. }
  RegDeleteKeyIncludingSubkeys(HKCU, 'Software\Classes\Postern.mailto');
  RegDeleteKeyIncludingSubkeys(HKCU, 'Software\Classes\postern');
  RegDeleteKeyIncludingSubkeys(HKCU, 'Software\Postern');
  RegDeleteValue(HKCU, 'Software\RegisteredApplications', 'Postern');
  RegDeleteValue(HKCU, 'Software\Microsoft\Windows\CurrentVersion\Run', 'Postern');
  { The Windows App SDK names an unpackaged app by its path ("C:.Users.….Postern.exe") and keeps the
    notification activator's class id beside it. }
  Aumid := ExpandConstant('{app}\{#AppExe}');
  StringChangeEx(Aumid, '\', '.', True);
  if RegQueryStringValue(HKCU, 'Software\Classes\AppUserModelId\' + Aumid, 'NotificationGUID', Guid) and (Guid <> '') then
    RegDeleteKeyIncludingSubkeys(HKCU, 'Software\Classes\CLSID\' + Guid);
  RegDeleteKeyIncludingSubkeys(HKCU, 'Software\Classes\AppUserModelId\' + Aumid);
  Data := ExpandConstant('{localappdata}\Postern');
  if not DirExists(Data) then Exit;
  if UninstallSilent then
    Remove := ExpandConstant('{param:REMOVEDATA|0}') = '1'
  else
    Remove := MsgBox('Also delete Postern''s data on this computer?' + #13#10#13#10 +
                     'This is the local copy of your mail, your sign-in and Postern''s settings for this computer (' + Data + '). ' +
                     'Your mail stays on your Hub either way.' + #13#10#13#10 +
                     'Click Yes to delete it, or No to keep it for a later install.',
                     mbConfirmation, MB_YESNO or MB_DEFBUTTON2) = IDYES;
  if Remove then
  begin
    if DelTree(Data, True, True, True) then Log('Deleted ' + Data)
    else Log('Could not delete all of ' + Data);
  end
  else
    Log('Kept ' + Data);
end;
