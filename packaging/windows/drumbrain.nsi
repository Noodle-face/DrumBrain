; DrumBrain installer for Windows (NSIS 3). Built by scripts/release.sh:
;   makensis -DVERSION=v0.2.0 -DSRC=<folder with the files> -DOUTFILE=<setup.exe> drumbrain.nsi
; Installs for the current user only (no admin rights, no UAC prompt) into
; %LOCALAPPDATA%\Programs\DrumBrain, with Start menu and desktop shortcuts
; and an entry in "Installed apps" to uninstall it.
; DrumBrain's updater runs it as:  DrumBrain-Setup.exe /S /RELAUNCH
; (silent; waits for DrumBrain to close, replaces it, and opens it again).

Unicode true
!include "MUI2.nsh"
!include "FileFunc.nsh"

!ifndef VERSION
  !define VERSION "dev"
!endif
!ifndef SRC
  !define SRC "."
!endif
!ifndef OUTFILE
  !define OUTFILE "DrumBrain-Setup-windows-amd64.exe"
!endif

!define UNINSTKEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\DrumBrain"

Name "DrumBrain"
OutFile "${OUTFILE}"
InstallDir "$LOCALAPPDATA\Programs\DrumBrain"
RequestExecutionLevel user
SetCompressor /SOLID lzma
BrandingText "DrumBrain ${VERSION}"

!define MUI_ICON "${SRC}\drumbrain.ico"
!define MUI_UNICON "${SRC}\drumbrain.ico"
!define MUI_WELCOMEPAGE_TEXT "DrumBrain writes drum parts (MIDI) from your riffs and plain-English requests.$\r$\n$\r$\nIt installs for you only and doesn't need admin rights. It opens in your web browser and runs entirely on this computer.$\r$\n$\r$\nClick Next to install."
!define MUI_FINISHPAGE_RUN "$INSTDIR\drumbrain.exe"
!define MUI_FINISHPAGE_RUN_TEXT "Open DrumBrain now"
!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"

Var Relaunch

Function .onInit
  StrCpy $Relaunch "0"
  ${GetParameters} $R0
  ClearErrors
  ${GetOptions} $R0 "/RELAUNCH" $R1
  IfErrors +2 0
    StrCpy $Relaunch "1"
FunctionEnd

Section "DrumBrain"
  SetOutPath "$INSTDIR"
  ; An update starts this while DrumBrain is still closing: wait (up to 20 s)
  ; until its program file can be replaced.
  StrCpy $R2 0
  waitclose:
    IfFileExists "$INSTDIR\drumbrain.exe" 0 install
    ClearErrors
    Delete "$INSTDIR\drumbrain.exe"
    IfErrors 0 install
    IntOp $R2 $R2 + 1
    IntCmp $R2 40 install
    Sleep 500
    Goto waitclose
  install:
  File "${SRC}\drumbrain.exe"
  File "${SRC}\yt-dlp.exe"
  File "${SRC}\drumbrain.ico"
  File "${SRC}\README.txt"
  File "${SRC}\LICENSE.txt"
  File "${SRC}\THIRD-PARTY.txt"
  File "${SRC}\GPL-3.0.txt"
  File "${SRC}\yt-dlp-THIRD_PARTY_LICENSES.txt"
  WriteUninstaller "$INSTDIR\Uninstall DrumBrain.exe"

  CreateShortcut "$SMPROGRAMS\DrumBrain.lnk" "$INSTDIR\drumbrain.exe" "" "$INSTDIR\drumbrain.ico"
  CreateShortcut "$DESKTOP\DrumBrain.lnk" "$INSTDIR\drumbrain.exe" "" "$INSTDIR\drumbrain.ico"

  WriteRegStr HKCU "${UNINSTKEY}" "DisplayName" "DrumBrain"
  WriteRegStr HKCU "${UNINSTKEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINSTKEY}" "Publisher" "DrumBrain"
  WriteRegStr HKCU "${UNINSTKEY}" "DisplayIcon" "$INSTDIR\drumbrain.ico"
  WriteRegStr HKCU "${UNINSTKEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINSTKEY}" "URLInfoAbout" "https://github.com/Noodle-face/DrumBrain"
  WriteRegStr HKCU "${UNINSTKEY}" "UninstallString" '"$INSTDIR\Uninstall DrumBrain.exe"'
  WriteRegStr HKCU "${UNINSTKEY}" "QuietUninstallString" '"$INSTDIR\Uninstall DrumBrain.exe" /S'
  WriteRegDWORD HKCU "${UNINSTKEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINSTKEY}" "NoRepair" 1

  StrCmp $Relaunch "1" 0 +2
    Exec '"$INSTDIR\drumbrain.exe"'
SectionEnd

Section "Uninstall"
  Delete "$INSTDIR\drumbrain.exe"
  Delete "$INSTDIR\yt-dlp.exe"
  Delete "$INSTDIR\drumbrain.ico"
  Delete "$INSTDIR\README.txt"
  Delete "$INSTDIR\LICENSE.txt"
  Delete "$INSTDIR\THIRD-PARTY.txt"
  Delete "$INSTDIR\GPL-3.0.txt"
  Delete "$INSTDIR\yt-dlp-THIRD_PARTY_LICENSES.txt"
  Delete "$INSTDIR\Uninstall DrumBrain.exe"
  RMDir "$INSTDIR"
  Delete "$SMPROGRAMS\DrumBrain.lnk"
  Delete "$DESKTOP\DrumBrain.lnk"
  ; DrumBrain's settings and its own copy of yt-dlp. Sessions in the user's
  ; folder (%USERPROFILE%\DrumBrain) are their work and stay.
  RMDir /r "$APPDATA\DrumBrain"
  DeleteRegKey HKCU "${UNINSTKEY}"
SectionEnd
