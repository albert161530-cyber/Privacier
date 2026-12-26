@echo off
setlocal
cd /d "%~dp0" || exit /b 1
rem Refresh standard install paths even in a console opened before WinGet ran.
set "PATH=%ProgramFiles%\Go\bin;%ProgramFiles%\dotnet;%PATH%"
set "CI=1"
echo Privacier 3.7.0 - Windows x64
echo Project directory "%CD%"
if /i "%~1"=="--resume-desktop" (
    call "%~dp0Build.cmd" --resume-desktop
) else (
    call "%~dp0Build.cmd" --prepare
)
if errorlevel 1 goto failed
if not exist "dist\Privacier-Windows-x64.zip" goto failed
if not exist "dist\Privacier-Setup-x64.exe" goto failed
echo Build complete. Opening dist...
start "" "%SystemRoot%\explorer.exe" "%~dp0dist"
exit /b 0
:failed
echo Build stopped. Check the first error in this window.
pause
exit /b 1
