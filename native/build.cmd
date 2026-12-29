@echo off
setlocal
set "app=dist\Privacier"
if "%~1"=="" goto target_ready
if /I "%~1"=="Privacier" goto target_ready
echo(%~1|"%SystemRoot%\System32\findstr.exe" /r /x "Privacier-new-[0-9][0-9]*-[0-9][0-9]*" >nul || exit /b 1
set "app=dist\%~1"
:target_ready
if /i "%VSCMD_ARG_TGT_ARCH%"=="x64" goto compile
set "finder=%ProgramFiles(x86)%\Microsoft Visual Studio\Installer\vswhere.exe"
if not exist "%finder%" goto missing
pushd "%ProgramFiles(x86)%\Microsoft Visual Studio\Installer" || goto missing
for /f "usebackq tokens=*" %%V in (`vswhere.exe -latest -products * -requires Microsoft.VisualStudio.Component.VC.Tools.x86.x64 -property installationPath`) do set "VSROOT=%%V"
popd
if not defined VSROOT goto missing
call "%VSROOT%\VC\Auxiliary\Build\vcvars64.bat" || exit /b 1
:compile
cl /nologo /std:c++17 /EHsc /W4 /O2 /MT /c /Fodist\desktop.obj native\desktop.cpp
if errorlevel 1 exit /b 1
cl /nologo /std:c11 /W4 /O2 /MT /LD /Fodist\wfp.obj native\wfp.c dist\desktop.obj /link /out:"%app%\privacier-wfp.dll" /implib:dist\privacier-wfp.lib
if errorlevel 1 exit /b 1
cl /nologo /std:c11 /W4 /O2 /MT /DTSC_RECOVERY /Fodist\recovery.obj native\wfp.c /link user32.lib /subsystem:windows /out:"%app%\Privacier-Recovery.exe" /implib:dist\privacier-recovery.lib /MANIFESTUAC:"level='requireAdministrator' uiAccess='false'"
exit /b %errorlevel%
:missing
echo Install Visual Studio Build Tools with Desktop development with C++ and the Windows SDK.
exit /b 1
