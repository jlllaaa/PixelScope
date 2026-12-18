#ifndef AppVersion
  #define AppVersion "2026.12.18"
#endif
#ifndef OutputTag
  #define OutputTag "20261218"
#endif
#ifndef StageDir
  #define StageDir "..\..\dist\staging-20261218"
#endif

[Setup]
AppId={{B4A8D3C2-9E41-4F27-9B6A-5E8C3F2D1A90}
AppName=PixelScope
AppVersion={#AppVersion}
AppPublisher=PixelScope
DefaultDirName={autopf}\PixelScope
DefaultGroupName=PixelScope
PrivilegesRequired=lowest
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
OutputDir=..\..\dist
OutputBaseFilename=PixelScope-Setup-x64-{#OutputTag}
SetupIconFile=PixelScope.ico
UninstallDisplayIcon={app}\PixelScope-Float.exe
Compression=lzma2/max
SolidCompression=yes
WizardStyle=modern
CloseApplications=yes
AppMutex=Local\PixelScopeFloatV1

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"

[Tasks]
Name: "desktopicon"; Description: "Create a desktop shortcut"; GroupDescription: "Additional options:"
Name: "autostart"; Description: "Start PixelScope automatically with Windows"; GroupDescription: "Additional options:"; Flags: unchecked

[Files]
Source: "{#StageDir}\PixelScope-Float.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#StageDir}\bui_kit.dll"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#StageDir}\README.md"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#StageDir}\licenses\*"; DestDir: "{app}\licenses"; Flags: ignoreversion recursesubdirs createallsubdirs

[Icons]
Name: "{group}\PixelScope"; Filename: "{app}\PixelScope-Float.exe"; IconFilename: "{app}\PixelScope-Float.exe"
Name: "{group}\Uninstall PixelScope"; Filename: "{uninstallexe}"
Name: "{autodesktop}\PixelScope"; Filename: "{app}\PixelScope-Float.exe"; IconFilename: "{app}\PixelScope-Float.exe"; Tasks: desktopicon

[Registry]
Root: HKCU; Subkey: "Software\Microsoft\Windows\CurrentVersion\Run"; ValueType: string; ValueName: "PixelScope"; ValueData: """{app}\PixelScope-Float.exe"""; Flags: uninsdeletevalue; Tasks: autostart
Root: HKCU; Subkey: "Software\Microsoft\Windows\CurrentVersion\Run"; ValueType: none; ValueName: "PixelScope"; Flags: dontcreatekey uninsdeletevalue

[Run]
Filename: "{app}\PixelScope-Float.exe"; Description: "Launch PixelScope"; Flags: nowait postinstall skipifsilent
Filename: "{app}\PixelScope-Float.exe"; Flags: nowait skipifnotsilent
