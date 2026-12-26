@echo off
setlocal
cd /d "%~dp0" || exit /b 1
if not exist "Compile.cmd" (
    echo Extract the fix into the original Privacier 3.7.0 source folder, next to Compile.cmd.
    pause
    exit /b 1
)
call "%~dp0Compile.cmd" --resume-desktop
exit /b %errorlevel%
