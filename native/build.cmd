@echo off
setlocal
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
cl /nologo /std:c11 /W4 /O2 /MT /LD /Fodist\wfp.obj native\wfp.c dist\desktop.obj /link /out:dist\Privacier\privacier-wfp.dll /implib:dist\privacier-wfp.lib
if errorlevel 1 exit /b 1
cl /nologo /std:c11 /W4 /O2 /MT /DTSC_RECOVERY /Fodist\recovery.obj native\wfp.c /link user32.lib /subsystem:windows /out:dist\Privacier\Privacier-Recovery.exe /implib:dist\privacier-recovery.lib /MANIFESTUAC:"level='requireAdministrator' uiAccess='false'"
exit /b %errorlevel%
:missing
echo Install Visual Studio Build Tools with Desktop development with C++ and the Windows SDK.
exit /b 1
