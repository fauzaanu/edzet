; Edzet per-user Windows installer (NSIS Modern UI 2).
; Built headlessly via makensis in build/windows/package.sh.
; Installs into %LOCALAPPDATA%\Programs\Edzet so no UAC prompt is needed
; and Edzet's in-app self-updater can replace edzet-core.exe cleanly.

Unicode True

!include "MUI2.nsh"

!ifndef VERSION
  !error "VERSION must be defined"
!endif
!ifndef VERSION4
  !error "VERSION4 must be defined"
!endif
!ifndef ARCH
  !error "ARCH must be defined"
!endif
!ifndef SRCDIR
  !error "SRCDIR must be defined"
!endif
!ifndef ICON
  !error "ICON must be defined"
!endif
!ifndef OUTFILE
  !error "OUTFILE must be defined"
!endif

Name "Edzet ${VERSION}"
OutFile "${OUTFILE}"
InstallDir "$LOCALAPPDATA\Programs\Edzet"
InstallDirRegKey HKCU "Software\Edzet" "InstallDir"
RequestExecutionLevel user
SetCompressor /SOLID lzma

VIProductVersion "${VERSION4}"
VIAddVersionKey "ProductName" "Edzet"
VIAddVersionKey "CompanyName" "Edzet"
VIAddVersionKey "FileDescription" "Edzet Installer (${ARCH})"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "LegalCopyright" "Edzet"

!define MUI_ICON "${ICON}"
!define MUI_UNICON "${ICON}"
!define MUI_ABORTWARNING
!define MUI_FINISHPAGE_RUN "$INSTDIR\edzet-core.exe"
!define MUI_FINISHPAGE_RUN_TEXT "Launch Edzet"

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES

!insertmacro MUI_LANGUAGE "English"

!define UNINST_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\Edzet"

Section "Edzet" SecMain
  SetOutPath "$INSTDIR"
  File "${SRCDIR}\edzet-core.exe"
  File "${SRCDIR}\README.txt"

  WriteUninstaller "$INSTDIR\Uninstall.exe"

  CreateDirectory "$SMPROGRAMS\Edzet"
  CreateShortcut "$SMPROGRAMS\Edzet\Edzet.lnk" "$INSTDIR\edzet-core.exe" "" "$INSTDIR\edzet-core.exe" 0
  CreateShortcut "$SMPROGRAMS\Edzet\Uninstall Edzet.lnk" "$INSTDIR\Uninstall.exe"
  CreateShortcut "$DESKTOP\Edzet.lnk" "$INSTDIR\edzet-core.exe" "" "$INSTDIR\edzet-core.exe" 0

  WriteRegStr HKCU "Software\Edzet" "InstallDir" "$INSTDIR"
  WriteRegStr HKCU "${UNINST_KEY}" "DisplayName" "Edzet"
  WriteRegStr HKCU "${UNINST_KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINST_KEY}" "Publisher" "Edzet"
  WriteRegStr HKCU "${UNINST_KEY}" "URLInfoAbout" "https://edzet.com"
  WriteRegStr HKCU "${UNINST_KEY}" "DisplayIcon" "$INSTDIR\edzet-core.exe"
  WriteRegStr HKCU "${UNINST_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINST_KEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegStr HKCU "${UNINST_KEY}" "QuietUninstallString" '"$INSTDIR\Uninstall.exe" /S'
  WriteRegDWORD HKCU "${UNINST_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINST_KEY}" "NoRepair" 1
SectionEnd

Section "Uninstall"
  Delete "$INSTDIR\edzet-core.exe"
  Delete "$INSTDIR\edzet-core.exe.old"
  Delete "$INSTDIR\README.txt"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"

  Delete "$SMPROGRAMS\Edzet\Edzet.lnk"
  Delete "$SMPROGRAMS\Edzet\Uninstall Edzet.lnk"
  RMDir "$SMPROGRAMS\Edzet"
  Delete "$DESKTOP\Edzet.lnk"

  DeleteRegKey HKCU "${UNINST_KEY}"
  DeleteRegKey HKCU "Software\Edzet"
SectionEnd
