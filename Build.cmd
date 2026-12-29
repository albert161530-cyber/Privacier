@echo off
setlocal EnableExtensions DisableDelayedExpansion
cd /d "%~dp0" || exit /b 1
where go.exe >nul 2>nul || (echo Install Go 1.25.12 or later. & goto failed)
where dotnet.exe >nul 2>nul || (echo Install the .NET 8 SDK. & goto failed)
set "reuse="
set "publishmode=fresh"
set "PRIVACIER_BUILD_APP=Privacier"
echo Testing the engine, website paths and permissions...
pushd engine || goto failed
go fmt ./... && go vet ./... && go test -count=1 ./...
if errorlevel 1 (popd & goto failed)
popd
if not exist "dist\Privacier" goto fresh
if not exist "dist\onionshare-build-python\python.exe" goto fresh
echo Checking for reusable build files...
"dist\onionshare-build-python\python.exe" -I -B tools\resume.py
if "%errorlevel%"=="10" goto fresh
if not "%errorlevel%"=="0" goto failed
echo Checking the existing OnionShare runtime...
"dist\Privacier\onionshare\python.exe" -I -B dist\Privacier\onionshare\worker.py --self-test
if not "%errorlevel%"=="0" goto fresh
echo Continuing partial build. Reusing native components and OnionShare.
set "reuse=1"
set "publishmode=reuse"
goto publish_desktop
:fresh
if /i "%~1"=="--prepare" (
    powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0native\Prepare.ps1"
    if errorlevel 1 goto failed
)
echo Preparing the pinned build runtime...
powershell.exe -NoProfile -NonInteractive -ExecutionPolicy Bypass -File "onionshare\build.ps1" -BootstrapOnly
if errorlevel 1 goto failed
:publish_desktop
echo Building the Windows desktop in a separate directory...
set "stage=Privacier-new-%RANDOM%-%RANDOM%"
"dist\onionshare-build-python\python.exe" -I -B tools\publish_desktop.py "%stage%" "%publishmode%" dotnet publish desktop\TorSystemController.csproj -c Release -r win-x64 --self-contained true -p:PublishSingleFile=true -p:DebugType=None
if not "%errorlevel%"=="0" goto failed
powershell.exe -NoProfile -NonInteractive -ExecutionPolicy Bypass -File "%~dp0tools\SavePreviousBuild.ps1" -Stage "%stage%"
set "activateResult=%errorlevel%"
if "%activateResult%"=="20" set "PRIVACIER_BUILD_APP=%stage%"
if not "%activateResult%"=="0" if not "%activateResult%"=="20" goto failed
set "app=dist\%PRIVACIER_BUILD_APP%"
if not exist "%app%\Privacier.exe" goto failed
echo Using "%app%" for this build.
if defined reuse goto check_resources
echo Building WFP, the desktop launcher and recovery...
call native\build.cmd "%PRIVACIER_BUILD_APP%" || goto failed
echo Assembling and testing OnionShare...
powershell.exe -NoProfile -NonInteractive -ExecutionPolicy Bypass -File "onionshare\build.ps1" -AssembleOnly -AppName "%PRIVACIER_BUILD_APP%" || goto failed
:check_resources
echo Checking desktop resources and directory...
"%app%\onionshare\python.exe" -I -B tests\check_36.py || goto failed
"%app%\onionshare\python.exe" -I -B tests\check_directory.py || goto failed
"%app%\onionshare\python.exe" -I -B tests\check_37.py || goto failed
"%app%\onionshare\python.exe" -I -B tests\check_38.py || goto failed
"%app%\onionshare\python.exe" -I -B tests\test_theme.py || goto failed
"%app%\onionshare\python.exe" -I -B tests\test_paths.py || goto failed
"%app%\onionshare\python.exe" -I -B tests\test_brave_reader.py || goto failed
"%app%\onionshare\python.exe" -I -B tests\test_curl_dns.py || goto failed
echo AUTO OK
echo Building the Go engine...
pushd engine || goto failed
set "CGO_ENABLED=0"
set "GOARCH=amd64"
go build -trimpath -ldflags="-s -w -H=windowsgui" -o ..\%app%\tsc-engine.exe .
if errorlevel 1 (popd & goto failed)
popd
echo Checking the engine...
"%app%\tsc-engine.exe" --self-test >"dist\engine.log" 2>&1
if not "%errorlevel%"=="0" (
    type "dist\engine.log"
    goto failed
)
echo Checking the desktop and rendering all 58 locales...
"%app%\onionshare\python.exe" -I -B tools\portable.py --test-desktop
if not "%errorlevel%"=="0" (
    if exist "%app%\startup.log" type "%app%\startup.log"
    goto failed
)
echo Creating the portable ZIP...
>%app%\version.txt echo 3.10.0
copy /y BUILDING.md %app%\BUILDING.md >nul || goto failed
copy /y README.md %app%\README.md >nul || goto failed
copy /y USER_GUIDE.md %app%\USER_GUIDE.md >nul || goto failed
copy /y INSTALLER.md %app%\INSTALLER.md >nul || goto failed
copy /y VERIFICATION.md %app%\VERIFICATION.md >nul || goto failed
"%app%\onionshare\python.exe" -I -B tools\portable.py
if errorlevel 1 goto failed
echo Verifying the portable ZIP, extracted files and startup...
setlocal
set "TEMP=%CD%\dist"
set "TMP=%TEMP%"
"%app%\onionshare\python.exe" -I -B tools\portable.py --verify-archive
if not "%errorlevel%"=="0" (
    echo Archive verification failed. See dist\archive.log for the last reported step.
    goto failed
)
endlocal
if /i "%~1"=="--portable-only" goto portable_ready
echo Creating the installer...
call "%~dp0Build-Installer.cmd"
if errorlevel 1 goto failed
echo Ready: dist\Privacier-Setup-x64.exe
:portable_ready
echo Ready: dist\Privacier-Windows-x64.zip
echo Ready: %app%\Privacier.exe
if not defined CI pause
exit /b 0
:failed
echo Build failed. Read the first error above.
if not defined CI pause
exit /b 1
