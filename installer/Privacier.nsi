Unicode true
ManifestDPIAware true
ManifestSupportedOS all
RequestExecutionLevel admin
SetCompressor /FINAL zlib
CRCCheck force
SetDatablockOptimize on
ShowInstDetails nevershow
ShowUninstDetails nevershow
!include "MUI2.nsh"
!include "WinVer.nsh"
!include "x64.nsh"
!include "LogicLib.nsh"

Var SetupMutex
Var Result
Var DoneText
Var Upgrade
!define REGAPP "Software\Microsoft\Windows\CurrentVersion\Uninstall\Privacier"
!define DIST "..\dist"
Name "Privacier"
OutFile "${DIST}\Privacier-Setup-x64.exe"
InstallDir "$PROGRAMFILES64\Privacier"
BrandingText "Privacier   /   ${APPVER}   /   x64"
VIProductVersion "${APPVER}.0"
VIAddVersionKey "ProductName" "Privacier"
VIAddVersionKey "ProductVersion" "${APPVER}"
VIAddVersionKey "FileDescription" "Privacier · Windows x64 Setup"
VIAddVersionKey "FileVersion" "${APPVER}.0"
VIAddVersionKey "LegalCopyright" "Privacier and respective contributors"
VIAddVersionKey "OriginalFilename" "Privacier-Setup-x64.exe"
!define MUI_ICON "assets\privacier.ico"
!define MUI_UNICON "assets\privacier.ico"
!define MUI_WELCOMEFINISHPAGE_BITMAP "assets\wizard.bmp"
!define MUI_UNWELCOMEFINISHPAGE_BITMAP "assets\wizard.bmp"
!define MUI_HEADERIMAGE
!define MUI_HEADERIMAGE_RIGHT
!define MUI_HEADERIMAGE_BITMAP "assets\header.bmp"
!define MUI_ABORTWARNING
!define MUI_UNABORTWARNING
!define MUI_WELCOMEPAGE_TITLE "$(WelcomeTitle)"
!define MUI_WELCOMEPAGE_TEXT "$(WelcomeBody)"
!insertmacro MUI_PAGE_WELCOME
!define MUI_COMPONENTSPAGE_SMALLDESC
!define MUI_COMPONENTSPAGE_TEXT_TOP "$(Options)"
!insertmacro MUI_PAGE_COMPONENTS
!insertmacro MUI_PAGE_INSTFILES
!define MUI_FINISHPAGE_TEXT "$(Finished)"
!define MUI_FINISHPAGE_RUN "$INSTDIR\Privacier.exe"
!define MUI_FINISHPAGE_RUN_NOTCHECKED
!insertmacro MUI_PAGE_FINISH

!define MUI_UNWELCOMEPAGE_TITLE "$(RemoveTitle)"
!define MUI_UNWELCOMEPAGE_TEXT "$(RemoveBody)"
!insertmacro MUI_UNPAGE_WELCOME
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!define MUI_UNFINISHPAGE_TEXT "$DoneText"
!insertmacro MUI_UNPAGE_FINISH
!insertmacro MUI_LANGUAGE "English"
!insertmacro MUI_LANGUAGE "Spanish"
!include "Strings.nsh"


!macro BeginWizard
 SetRegView 64
 SetShellVarContext current
 StrCpy $INSTDIR "$PROGRAMFILES64\Privacier"
 ${IfNot} ${AtLeastWin10}
 ${OrIfNot} ${IsNativeAMD64}
   MessageBox MB_ICONSTOP|MB_OK "$(Platform)" /SD IDOK
   SetErrorLevel 2
   Abort
 ${EndIf}
 System::Call 'kernel32::CreateMutexW(p 0, i 0, w "Global\Privacier.Setup.x64") p.r1 ?e'
 Pop $0
 StrCpy $SetupMutex $1
 ${If} $1 == 0
 ${OrIf} $0 == 183
   MessageBox MB_ICONSTOP|MB_OK "$(InUse)" /SD IDOK
   SetErrorLevel 3
   Abort
 ${EndIf}
!macroend

Function .onInit
 !insertmacro BeginWizard
 ReadRegStr $0 HKLM "${REGAPP}" "InstallLocation"
 StrCpy $Upgrade 0
 ${If} $0 == $INSTDIR
 ${AndIf} ${FileExists} "$INSTDIR\Privacier.install"
 ${AndIf} ${FileExists} "$INSTDIR\Uninstall.exe"
   StrCpy $Upgrade 1
 ${ElseIf} $0 != ""
 ${OrIf} ${FileExists} "$INSTDIR\*.*"
   MessageBox MB_ICONSTOP|MB_OK "$(Present)" /SD IDOK
   SetErrorLevel 11
   Abort
 ${EndIf}
FunctionEnd

Function un.onInit
 !insertmacro BeginWizard
 ReadRegStr $0 HKLM "${REGAPP}" "InstallLocation"
 ${If} $0 != $INSTDIR
 ${OrIfNot} ${FileExists} "$INSTDIR\Privacier.install"
   MessageBox MB_ICONSTOP|MB_OK "$(Unknown)" /SD IDOK
   SetErrorLevel 12
   Abort
 ${EndIf}
FunctionEnd

!macro HelperFiles
 InitPluginsDir
 SetOutPath "$PLUGINSDIR"
 File "/oname=maint.exe" "${DIST}\setup\maint.exe"
 File "/oname=manifest.json" "${DIST}\setup\manifest.json"
!macroend
!macro Invoke mode
 StrCpy $Result 10
 ClearErrors
 ExecWait '"$PLUGINSDIR\maint.exe" ${mode} "$INSTDIR"' $Result
 ${If} ${Errors}
   StrCpy $Result 10
 ${EndIf}
!macroend
!macro StopWizard langid exitcode
 MessageBox MB_OK|MB_ICONSTOP "$(${langid})" /SD IDOK
 SetErrorLevel ${exitcode}
 Abort
!macroend
!macro RequireOK
 ${If} $Result == 22
   !insertmacro StopWizard InUse 22
 ${ElseIf} $Result == 11
   !insertmacro StopWizard Present 11
 ${ElseIf} $Result == 12
   !insertmacro StopWizard Unknown 12
 ${ElseIf} $Result == 23
   !insertmacro StopWizard RestoreNeeded 23
 ${ElseIf} $Result == 20
   !insertmacro StopWizard StillPending 20
 ${ElseIf} $Result != 0
   !insertmacro StopWizard CannotContinue 10
 ${EndIf}
!macroend

Section "Privacier ${APPVER}   ·   x64" Core
 SectionIn RO
 AddSize ${SIZEKB}
 !insertmacro HelperFiles
 SetCompress off
 File "/oname=Privacier.zip" "${DIST}\Privacier-Windows-x64.zip"
 SetCompress auto
 ClearErrors
 WriteUninstaller "$PLUGINSDIR\Uninstall.exe"
 ${If} ${Errors}
   !insertmacro StopWizard CannotContinue 10
 ${EndIf}
 DetailPrint "$(Installing)"
 ${If} $Upgrade == 1
   !insertmacro Invoke upgrade
   !insertmacro RequireOK
   WriteRegDWORD HKLM "${REGAPP}" "EstimatedSize" ${SIZEKB}
 ${Else}
 !insertmacro Invoke install
 !insertmacro RequireOK
 ClearErrors
 WriteRegStr HKLM "${REGAPP}" "DisplayName" "Privacier (x64)"
 WriteRegStr HKLM "${REGAPP}" "DisplayVersion" "${APPVER}"
 WriteRegStr HKLM "${REGAPP}" "Publisher" "Privacier"
 WriteRegStr HKLM "${REGAPP}" "URLInfoAbout" "https://github.com/AlbertoRosarioRochitts/Privacier"
 WriteRegStr HKLM "${REGAPP}" "InstallLocation" "$INSTDIR"
 WriteRegStr HKLM "${REGAPP}" "DisplayIcon" "$INSTDIR\Uninstall.exe,0"
 WriteRegStr HKLM "${REGAPP}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
 WriteRegDWORD HKLM "${REGAPP}" "NoModify" 1
 WriteRegDWORD HKLM "${REGAPP}" "NoRepair" 1
 WriteRegDWORD HKLM "${REGAPP}" "EstimatedSize" ${SIZEKB}
 ${If} ${Errors}
   !insertmacro Invoke rollback
   ${If} $Result == 0
   ${OrIf} $Result == 21
    DeleteRegKey HKLM "${REGAPP}"
   ${EndIf}
   !insertmacro StopWizard CannotContinue 10
 ${EndIf}
 ${EndIf}
 Delete "$PLUGINSDIR\Privacier.zip"
 SetOutPath "$INSTDIR"
 CreateDirectory "$SMPROGRAMS\Privacier"
 ClearErrors
 ${IfNot} ${FileExists} "$SMPROGRAMS\Privacier\Privacier.lnk"
  CreateShortCut "$SMPROGRAMS\Privacier\Privacier.lnk" "$INSTDIR\Privacier.exe" "" "$INSTDIR\Uninstall.exe" 0
 ${EndIf}
 ${IfNot} ${FileExists} "$SMPROGRAMS\Privacier\Repair.lnk"
  CreateShortCut "$SMPROGRAMS\Privacier\Repair.lnk" "$INSTDIR\Privacier.exe" "--original --repair" "$INSTDIR\Uninstall.exe" 0 SW_SHOWNORMAL "" "$(Repair)"
 ${EndIf}
 ${IfNot} ${FileExists} "$SMPROGRAMS\Privacier\Uninstall.lnk"
  CreateShortCut "$SMPROGRAMS\Privacier\Uninstall.lnk" "$INSTDIR\Uninstall.exe"
 ${EndIf}
 ${If} ${Errors}
   MessageBox MB_OK|MB_ICONEXCLAMATION "$(ShortcutIssue)" /SD IDOK
 ${EndIf}
SectionEnd

Section "$(Desktop)" DesktopIcon
 ClearErrors
 ${IfNot} ${FileExists} "$DESKTOP\Privacier.lnk"
  CreateShortCut "$DESKTOP\Privacier.lnk" "$INSTDIR\Privacier.exe" "" "$INSTDIR\Uninstall.exe" 0
 ${EndIf}
 ${If} ${Errors}
   MessageBox MB_OK|MB_ICONEXCLAMATION "$(ShortcutIssue)" /SD IDOK
 ${EndIf}
SectionEnd
!insertmacro MUI_FUNCTION_DESCRIPTION_BEGIN
 !insertmacro MUI_DESCRIPTION_TEXT ${Core} "$(CoreDetails)"
 !insertmacro MUI_DESCRIPTION_TEXT ${DesktopIcon} "$(DesktopDetails)"
!insertmacro MUI_FUNCTION_DESCRIPTION_END

Section "Uninstall"
 !insertmacro HelperFiles
 DetailPrint "$(CheckNetwork)"
 !insertmacro Invoke inspect
 ${If} $Result == 20
   MessageBox MB_YESNO|MB_DEFBUTTON2|MB_ICONEXCLAMATION "$(AskRecovery)" /SD IDNO IDYES recover
    SetErrorLevel 20
    Abort
   recover:
   ClearErrors
   ExecWait '"$INSTDIR\Privacier.exe" --original --repair' $0
   ${If} ${Errors}
     !insertmacro StopWizard StillPending 20
   ${EndIf}
   !insertmacro Invoke inspect
 ${EndIf}
 !insertmacro RequireOK
 DetailPrint "$(Removing)"
 !insertmacro Invoke remove
 ${If} $Result == 21
   StrCpy $DoneText "$(Saved)"
 ${Else}
   !insertmacro RequireOK
   StrCpy $DoneText "$(Removed)"
 ${EndIf}
 RMDir "$SMPROGRAMS\Privacier"
 ClearErrors
 DeleteRegKey HKLM "${REGAPP}"
 ${If} ${Errors}
   MessageBox MB_ICONEXCLAMATION|MB_OK "$(RegIssue)" /SD IDOK
   SetErrorLevel 23
   Abort
 ${EndIf}
SectionEnd
