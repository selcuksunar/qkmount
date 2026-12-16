; QKMount per-user Windows installer.
; Built only by GitHub Actions; WinFsp is detected but never installed.

#ifndef AppVersion
  #define AppVersion "0.0.0-dev"
#endif
#ifndef MyArch
  #define MyArch "amd64"
#endif
#ifndef QKMountExe
  #define QKMountExe "..\..\dist\qkmount.exe"
#endif
#ifndef LauncherExe
  #define LauncherExe "..\..\dist\qkmount-launcher.exe"
#endif

[Setup]
AppId={{8E54BC93-4A89-4E52-98F7-3F2AC45A357A}
AppName=QKMount
AppVersion={#AppVersion}
AppPublisher=QKMount
AppPublisherURL=https://github.com/selcuksunar/qkmount
AppSupportURL=https://github.com/selcuksunar/qkmount/issues
AppUpdatesURL=https://github.com/selcuksunar/qkmount/releases
DefaultDirName={localappdata}\Programs\QKMount
DefaultGroupName=QKMount
DisableProgramGroupPage=yes
PrivilegesRequired=lowest
OutputBaseFilename=qkmount_{#AppVersion}_windows_{#MyArch}_setup
Compression=lzma2/max
SolidCompression=yes
WizardStyle=modern
CloseApplications=yes
RestartApplications=no
UninstallDisplayIcon={app}\qkmount.exe
MinVersion=10.0.10240
#if MyArch == "arm64"
ArchitecturesAllowed=arm64
ArchitecturesInstallIn64BitMode=arm64
#else
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
#endif

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"
Name: "turkish"; MessagesFile: "compiler:Languages\Turkish.isl"

[Tasks]
Name: "autostart"; Description: "Start QKMount when I sign in to Windows"; GroupDescription: "Startup:"; Flags: checkedonce
Name: "desktopicon"; Description: "Create a desktop shortcut"; GroupDescription: "Shortcuts:"; Flags: unchecked

[Files]
Source: "{#QKMountExe}"; DestDir: "{app}"; DestName: "qkmount.exe"; Flags: ignoreversion
Source: "{#LauncherExe}"; DestDir: "{app}"; DestName: "qkmount-launcher.exe"; Flags: ignoreversion
Source: "..\..\README.md"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\..\LICENSE"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{group}\QKMount"; Filename: "{app}\qkmount-launcher.exe"; Parameters: "ui"; WorkingDir: "{app}"; Comment: "Open QKMount"
Name: "{group}\QKMount Logs"; Filename: "{userappdata}\qkmount\logs"; Comment: "Open QKMount logs"
Name: "{group}\Uninstall QKMount"; Filename: "{uninstallexe}"
Name: "{autodesktop}\QKMount"; Filename: "{app}\qkmount-launcher.exe"; Parameters: "ui"; WorkingDir: "{app}"; Tasks: desktopicon; Comment: "Open QKMount"

[Run]
Filename: "{app}\qkmount-launcher.exe"; Parameters: "ui"; Description: "Launch QKMount"; Flags: postinstall nowait skipifsilent
Filename: "https://winfsp.dev/rel/"; Description: "Download WinFsp (required for mounting drives)"; Flags: postinstall shellexec skipifsilent; Check: WinFspMissing

[UninstallRun]
Filename: "{app}\qkmount.exe"; Parameters: "stop"; Flags: runhidden waituntilterminated skipifdoesntexist

[Code]
var
  NeedWinFsp: Boolean;

function WinFspMissing: Boolean;
begin
  Result := NeedWinFsp;
end;

function IsWinFspInstalled: Boolean;
var
  InstallDir: String;
begin
  Result := RegQueryStringValue(HKLM32, 'SOFTWARE\WinFsp', 'InstallDir', InstallDir);
  if Result then
    Result := FileExists(AddBackslash(InstallDir) + 'bin\winfsp-x64.dll');
end;

function InitializeSetup: Boolean;
begin
  NeedWinFsp := not IsWinFspInstalled;
  Result := True;
  if NeedWinFsp then
    MsgBox(
      'WinFsp was not detected. QKMount can be installed, but mounting a drive requires WinFsp.' + #13#10 + #13#10 +
      'The official WinFsp download page will be offered when setup finishes. QKMount Setup will not install a driver automatically.',
      mbInformation, MB_OK);
end;

function PrepareToInstall(var NeedsRestart: Boolean): String;
var
  ResultCode: Integer;
  ExistingExe: String;
begin
  Result := '';
  ExistingExe := ExpandConstant('{app}\qkmount.exe');
  if FileExists(ExistingExe) then
    Exec(ExistingExe, 'stop', '', SW_HIDE, ewWaitUntilTerminated, ResultCode);
end;

procedure CurStepChanged(CurStep: TSetupStep);
begin
  if CurStep = ssPostInstall then
  begin
    if WizardIsTaskSelected('autostart') then
      RegWriteStringValue(HKCU, 'Software\Microsoft\Windows\CurrentVersion\Run', 'QKMount', '"' + ExpandConstant('{app}\qkmount-launcher.exe') + '"')
    else
      RegDeleteValue(HKCU, 'Software\Microsoft\Windows\CurrentVersion\Run', 'QKMount');
  end;
end;

procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
begin
  if CurUninstallStep = usUninstall then
    RegDeleteValue(HKCU, 'Software\Microsoft\Windows\CurrentVersion\Run', 'QKMount');
end;
