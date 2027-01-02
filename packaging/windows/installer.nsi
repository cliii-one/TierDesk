; TierDesk Windows 安装程序脚本（NSIS）
; 构建时通过命令行传入：VERSION、ARCH、STAGE_DIR（运行时文件目录）、OUT_FILE、ICON_FILE
; 功能：安装到 Program Files、创建桌面与开始菜单快捷方式、注册卸载信息、卸载时可清理用户数据。
Unicode True
!include "MUI2.nsh"
!include "LogicLib.nsh"
!include "x64.nsh"
!include "FileFunc.nsh"

!ifndef VERSION
  !define VERSION "0.0.0"
!endif
!ifndef ARCH
  !define ARCH "amd64"
!endif
!ifndef STAGE_DIR
  !error "STAGE_DIR is required"
!endif
!ifndef OUT_FILE
  !error "OUT_FILE is required"
!endif
!ifndef ICON_FILE
  !error "ICON_FILE is required"
!endif

!define APP_NAME "TierDesk"
!define APP_EXE "TierDesk.exe"
!define COMPANY "cliii_one"
!define PROJECT_URL "https://github.com/cliii-one/TierDesk"
!define UNINST_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\TierDesk"
!define APP_REG_KEY "Software\TierDesk"

Name "${APP_NAME} ${VERSION}"
OutFile "${OUT_FILE}"
InstallDir "$PROGRAMFILES64\TierDesk"
InstallDirRegKey HKLM "${APP_REG_KEY}" "InstallDir"
RequestExecutionLevel admin
Icon "${ICON_FILE}"
UninstallIcon "${ICON_FILE}"
ShowInstDetails show
ShowUninstDetails show
BrandingText "TierDesk"
Var AutoUpdate

VIProductVersion "${VERSION}.0"
VIAddVersionKey /LANG=2052 "ProductName" "TierDesk"
VIAddVersionKey /LANG=2052 "FileDescription" "TierDesk 安装程序"
VIAddVersionKey /LANG=2052 "FileVersion" "${VERSION}"
VIAddVersionKey /LANG=2052 "ProductVersion" "${VERSION}"
VIAddVersionKey /LANG=2052 "CompanyName" "${COMPANY}"
VIAddVersionKey /LANG=2052 "LegalCopyright" "MIT License"

!define MUI_ICON "${ICON_FILE}"
!define MUI_UNICON "${ICON_FILE}"
!define MUI_ABORTWARNING
!define MUI_WELCOMEPAGE_TITLE "欢迎安装 TierDesk"
!define MUI_WELCOMEPAGE_TEXT "TierDesk 是 EasyTier 异地组网管理工具。$\r$\n$\r$\n安装程序会把程序安装到本机，并在桌面和开始菜单创建 TierDesk 快捷方式。$\r$\n$\r$\n点击“下一步”继续。"
!define MUI_FINISHPAGE_RUN "$INSTDIR\${APP_EXE}"
!define MUI_FINISHPAGE_RUN_TEXT "立即运行 TierDesk"
!define MUI_FINISHPAGE_LINK "项目主页与使用说明"
!define MUI_FINISHPAGE_LINK_LOCATION "${PROJECT_URL}"

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES

!insertmacro MUI_LANGUAGE "SimpChinese"
!insertmacro MUI_LANGUAGE "English"

Function .onInit
  ; 架构检查：避免在错误架构的设备上安装（x64 与 ARM64 安装包分开提供）。
  !if "${ARCH}" == "arm64"
    ${IfNot} ${IsNativeARM64}
      MessageBox MB_ICONSTOP|MB_OK "此安装包适用于 Windows ARM64 设备。当前设备为 x64，请下载 x64 安装包。" /SD IDOK
      Abort
    ${EndIf}
  !else
    ${If} ${IsNativeARM64}
      MessageBox MB_ICONSTOP|MB_OK "此安装包适用于 Windows x64 设备。当前设备为 ARM64，请下载 ARM64 安装包。" /SD IDOK
      Abort
    ${EndIf}
  !endif

  ; 应用内更新：TierDesk 更新器传入 /AUTOUPDATE 时，安装完成后自动启动新版。
  StrCpy $AutoUpdate "0"
  ${GetParameters} $R0
  ${GetOptions} $R0 "/AUTOUPDATE" $R1
  ${IfNot} ${Errors}
    StrCpy $AutoUpdate "1"
  ${EndIf}
FunctionEnd

Section "TierDesk 主程序" SecMain
  SectionIn RO
  ; 安装前结束正在运行的旧实例，避免文件被占用
  nsExec::ExecToLog 'taskkill /F /IM TierDesk.exe'
  nsExec::ExecToLog 'taskkill /F /IM easytier-core.exe'
  Sleep 500

  SetOutPath "$INSTDIR"
  File "${STAGE_DIR}\TierDesk.exe"
  File "${STAGE_DIR}\easytier-core.exe"
  File "${STAGE_DIR}\easytier-cli.exe"
  File "${STAGE_DIR}\wintun.dll"
  File "${STAGE_DIR}\WinDivert64.sys"
  File "${STAGE_DIR}\Packet.dll"
  File "${STAGE_DIR}\WebView2Loader.dll"
  File "${STAGE_DIR}\README-Windows.txt"

  ; 快捷方式安装到“所有用户”范围，避免管理员提权后只出现在管理员账户桌面
  SetShellVarContext all
  CreateShortCut "$DESKTOP\TierDesk.lnk" "$INSTDIR\${APP_EXE}" "" "$INSTDIR\${APP_EXE}" 0
  CreateDirectory "$SMPROGRAMS\TierDesk"
  CreateShortCut "$SMPROGRAMS\TierDesk\TierDesk.lnk" "$INSTDIR\${APP_EXE}" "" "$INSTDIR\${APP_EXE}" 0
  CreateShortCut "$SMPROGRAMS\TierDesk\卸载 TierDesk.lnk" "$INSTDIR\Uninstall.exe"
  SetShellVarContext current

  WriteUninstaller "$INSTDIR\Uninstall.exe"

  ; 注册表：卸载信息与安装目录
  WriteRegStr HKLM "${APP_REG_KEY}" "InstallDir" "$INSTDIR"
  WriteRegStr HKLM "${UNINST_KEY}" "DisplayName" "TierDesk"
  WriteRegStr HKLM "${UNINST_KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKLM "${UNINST_KEY}" "Publisher" "${COMPANY}"
  WriteRegStr HKLM "${UNINST_KEY}" "URLInfoAbout" "${PROJECT_URL}"
  WriteRegStr HKLM "${UNINST_KEY}" "DisplayIcon" "$INSTDIR\${APP_EXE},0"
  WriteRegStr HKLM "${UNINST_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKLM "${UNINST_KEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegStr HKLM "${UNINST_KEY}" "QuietUninstallString" '"$INSTDIR\Uninstall.exe" /S'
  WriteRegDWORD HKLM "${UNINST_KEY}" "NoModify" 1
  WriteRegDWORD HKLM "${UNINST_KEY}" "NoRepair" 1

  ; 应用内更新：文件替换完成后启动新版，让用户无需手动打开
  ${If} $AutoUpdate == "1"
    Exec '"$INSTDIR\${APP_EXE}"'
  ${EndIf}
SectionEnd

Section "Uninstall"
  nsExec::ExecToLog 'taskkill /F /IM TierDesk.exe'
  nsExec::ExecToLog 'taskkill /F /IM easytier-core.exe'
  Sleep 500

  SetShellVarContext all
  Delete "$DESKTOP\TierDesk.lnk"
  Delete "$SMPROGRAMS\TierDesk\TierDesk.lnk"
  Delete "$SMPROGRAMS\TierDesk\卸载 TierDesk.lnk"
  RMDir "$SMPROGRAMS\TierDesk"
  SetShellVarContext current

  Delete "$INSTDIR\TierDesk.exe"
  Delete "$INSTDIR\easytier-core.exe"
  Delete "$INSTDIR\easytier-cli.exe"
  Delete "$INSTDIR\wintun.dll"
  Delete "$INSTDIR\WinDivert64.sys"
  Delete "$INSTDIR\Packet.dll"
  Delete "$INSTDIR\WebView2Loader.dll"
  Delete "$INSTDIR\README-Windows.txt"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"

  DeleteRegKey HKLM "${UNINST_KEY}"
  DeleteRegKey HKLM "${APP_REG_KEY}"

  ; 用户配置与日志默认保留，询问后再删除
  MessageBox MB_YESNO|MB_ICONQUESTION|MB_DEFBUTTON2 "是否同时删除 TierDesk 的配置与日志数据（%APPDATA%\TierDesk）？" /SD IDNO IDNO skip_data
    RMDir /r "$APPDATA\TierDesk"
  skip_data:
SectionEnd
