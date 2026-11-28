; Kameleo Installer Script for Inno Setup 6
#define MyAppName "Kameleo"
#define MyAppVersion "1.0.0"
#define MyAppPublisher "Kameleo Project"
#define MyAppExeName "Kameleo.exe"

[Setup]
AppId={{8F4C7B2E-9D13-4E56-A82C-5E1B9072C4A1}
AppName={#MyAppName}
AppVersion={#MyAppVersion}
AppVerName={#MyAppName} {#MyAppVersion}
AppPublisher={#MyAppPublisher}
DefaultDirName={autopf}\{#MyAppName}
DefaultGroupName={#MyAppName}
DisableProgramGroupPage=yes
PrivilegesRequired=admin
UsedUserAreasWarning=no
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
OutputDir=..\dist
OutputBaseFilename=Kameleo_Setup
SetupIconFile=..\assets\kameleo.ico
UninstallDisplayIcon={app}\{#MyAppExeName}
UninstallDisplayName={#MyAppName} — Công cụ chuyển đổi định dạng tệp siêu nhẹ
Compression=lzma2/ultra64
SolidCompression=yes
WizardStyle=modern
CloseApplications=force

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"

[Tasks]
Name: "autostart"; Description: "Khởi động Kameleo cùng Windows (Chạy siêu nhẹ <15MB ở System Tray)"; GroupDescription: "Tùy chọn hệ thống:"
Name: "win11classic"; Description: "Bật Menu chuột phải nhanh trên Windows 11 (Hiện Kameleo ngay lập tức)"; GroupDescription: "Tùy chọn Windows 11:"; MinVersion: 10.0.22000; Flags: unchecked

[Files]
Source: "..\dist\Kameleo.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\bin\ffmpeg.exe"; DestDir: "{app}\bin"; Flags: ignoreversion
Source: "..\assets\kameleo.ico"; DestDir: "{app}\assets"; Flags: ignoreversion
Source: "..\assets\kameleo.png"; DestDir: "{app}\assets"; Flags: ignoreversion
Source: "..\assets\kameleo.svg"; DestDir: "{app}\assets"; Flags: ignoreversion

[Icons]
Name: "{autoprograms}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"; Parameters: "--tray"; Comment: "Kameleo — Chuyển đổi định dạng tệp siêu nhẹ"

[Registry]
Root: HKCU; Subkey: "Software\Microsoft\Windows\CurrentVersion\Run"; ValueType: string; ValueName: "Kameleo"; ValueData: """{app}\{#MyAppExeName}"" --tray"; Flags: uninsdeletevalue; Tasks: autostart
Root: HKCU; Subkey: "Software\Classes\CLSID\{{86ca1aa0-34aa-4e8b-a509-50c905bae2a2}\InprocServer32"; ValueType: string; ValueName: ""; ValueData: ""; Tasks: win11classic

[Run]
Filename: "{app}\{#MyAppExeName}"; Parameters: "--register-menu"; Flags: runhidden waituntilterminated
Filename: "{app}\{#MyAppExeName}"; Parameters: "--tray"; Description: "Khởi chạy Kameleo ở khay hệ thống ngay bây giờ"; Flags: nowait postinstall skipifsilent

[UninstallRun]
Filename: "taskkill.exe"; Parameters: "/f /im {#MyAppExeName}"; Flags: runhidden; RunOnceId: "KillKameleoTray"
Filename: "{app}\{#MyAppExeName}"; Parameters: "--unregister-menu"; Flags: runhidden waituntilterminated; RunOnceId: "UnregKameleoMenu"

[Code]
function PrepareToInstall(var NeedsRestart: Boolean): String;
var
  ResultCode: Integer;
begin
  Exec('taskkill.exe', '/f /im Kameleo.exe', '', SW_HIDE, ewWaitUntilTerminated, ResultCode);
  Result := '';
end;
