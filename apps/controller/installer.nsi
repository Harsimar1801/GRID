Unicode true
RequestExecutionLevel user
!include "MUI2.nsh"
!include "x64.nsh"
!include "LogicLib.nsh"
!define KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\GRIDController"
Name "GRID Controller"
OutFile "${OUTPUT}"
InstallDir "$LOCALAPPDATA\Programs\GRID Controller"
Icon "${ICONFILE}"
UninstallIcon "${ICONFILE}"
VIProductVersion "${VERSION}.0"
VIAddVersionKey "ProductName" "GRID Controller"
VIAddVersionKey "FileDescription" "GRID Controller setup"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "LegalCopyright" "GRID"
SetCompressor /SOLID lzma
!define MUI_ABORTWARNING
!define MUI_WELCOMEPAGE_TEXT "Install GRID Controller for this account. Close GRID before upgrading. Profile files, keys and Docker volumes stay outside the application folder.$\r$\n$\r$\nUse the installed setup window to review dependencies. Nothing starts at sign-in."
!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"

Function .onInit
  ${IfNot} ${RunningX64}
    MessageBox MB_ICONSTOP "An x64 system is required."
    Abort
  ${EndIf}
FunctionEnd

!macro CheckClosed
  System::Call 'kernel32::OpenMutexW(i 0x100000, i 0, w "Local\GRID.Controller.Setup") p.r0'
  ${If} $0 != 0
    System::Call 'kernel32::CloseHandle(p r0)'
    MessageBox MB_ICONSTOP "Stop and close GRID Controller first."
    Abort
  ${EndIf}
!macroend

Section "Controller"
  !insertmacro CheckClosed
  SetShellVarContext current
  ; v0.2.0 shipped a different set of dashboard manifests. Remove only
  ; those known package-owned files and the empty build directory.
  Delete "$INSTDIR\dashboard\_next\static\5_2YFRubHDoSWcAGSTE_e\_buildManifest.js"
  Delete "$INSTDIR\dashboard\_next\static\5_2YFRubHDoSWcAGSTE_e\_clientMiddlewareManifest.js"
  Delete "$INSTDIR\dashboard\_next\static\5_2YFRubHDoSWcAGSTE_e\_ssgManifest.js"
  RMDir "$INSTDIR\dashboard\_next\static\5_2YFRubHDoSWcAGSTE_e"
  RMDir "$INSTDIR\dashboard\_next\5_2YFRubHDoSWcAGSTE_e"
  SetOutPath "$INSTDIR"
  File /r "${PAYLOAD}\*"
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  CreateShortcut "$SMPROGRAMS\GRID Controller.lnk" "$INSTDIR\GRID Controller.exe"
  WriteRegStr HKCU "${KEY}" "DisplayName" "GRID Controller"
  WriteRegStr HKCU "${KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${KEY}" "DisplayIcon" "$INSTDIR\GRID Controller.exe"
  WriteRegStr HKCU "${KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${KEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegDWORD HKCU "${KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${KEY}" "NoRepair" 1
SectionEnd
Section "Uninstall"
  !insertmacro CheckClosed
  SetShellVarContext current
  Delete "$SMPROGRAMS\GRID Controller.lnk"
  DeleteRegKey HKCU "${KEY}"
  !include "${REMOVEFILES}"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
SectionEnd
