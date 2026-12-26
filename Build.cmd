@echo off
setlocal
cd /d "%~dp0"
where go.exe >nul 2>nul || (echo Install Go 1.23 or later. & goto failed)
where dotnet.exe >nul 2>nul || (echo Install the .NET 8 SDK. & goto failed)
if /i "%~1"=="--resume-desktop" goto resume_desktop
echo Testing the engine, website paths and permissions...
pushd engine || goto failed
go fmt ./... && go vet ./... && go test -count=1 ./...
if errorlevel 1 (popd & goto failed)
popd
if exist "dist\Privacier" (echo Move the previous dist\Privacier folder before rebuilding. & goto failed)
if /i "%~1"=="--prepare" (
    powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0native\Prepare.ps1"
    if errorlevel 1 goto failed
)
mkdir "dist\Privacier" || goto failed
set "publishOptions="
goto publish_desktop
:resume_desktop
if not exist "dist\Privacier\onionshare\python.exe" (
    echo Resume requires the original source folder with the partial dist directory.
    goto failed
)
"dist\Privacier\onionshare\python.exe" -I -B tools\resume.py || goto failed
echo Checking the existing OnionShare runtime...
"dist\Privacier\onionshare\python.exe" -I -B dist\Privacier\onionshare\worker.py --self-test || goto failed
set "publishOptions="
if exist "desktop\obj\project.assets.json" set "publishOptions=--no-restore"
:publish_desktop
echo Building the Windows desktop...
dotnet publish desktop\TorSystemController.csproj -c Release -r win-x64 --self-contained true -p:PublishSingleFile=true -p:DebugType=None -o dist\Privacier %publishOptions% || goto failed
if /i "%~1"=="--resume-desktop" goto check_resources
echo Building WFP, the desktop launcher and recovery...
call native\build.cmd || goto failed
echo Assembling and testing OnionShare...
powershell.exe -NoProfile -NonInteractive -ExecutionPolicy Bypass -File "onionshare\build.ps1" || goto failed
:check_resources
echo Checking desktop resources and directory...
"dist\Privacier\onionshare\python.exe" -I -B tests\check_36.py || goto failed
"dist\Privacier\onionshare\python.exe" -I -B tests\check_directory.py || goto failed
"dist\Privacier\onionshare\python.exe" -I -B tests\check_37.py || goto failed
if /i "%~1"=="--resume-desktop" goto check_engine
echo Building the Go engine...
pushd engine || goto failed
set "CGO_ENABLED=0"
set "GOARCH=amd64"
go build -trimpath -ldflags="-s -w -H=windowsgui" -o ..\dist\Privacier\tsc-engine.exe .
if errorlevel 1 (popd & goto failed)
popd
:check_engine
echo Checking the engine...
"dist\Privacier\tsc-engine.exe" --self-test >"dist\engine.log" 2>&1
if not "%errorlevel%"=="0" (
    type "dist\engine.log"
    goto failed
)
echo Checking the desktop...
"dist\Privacier\Privacier.exe" --self-test >"dist\desktop.log" 2>&1
if not "%errorlevel%"=="0" (
    type "dist\desktop.log"
    if exist "dist\Privacier\startup.log" type "dist\Privacier\startup.log"
    goto failed
)
echo Creating the portable ZIP...
>dist\Privacier\version.txt echo 3.7.0
copy /y BUILDING.md dist\Privacier\BUILDING.md >nul || goto failed
copy /y README.md dist\Privacier\README.md >nul || goto failed
copy /y USER_GUIDE.md dist\Privacier\USER_GUIDE.md >nul || goto failed
copy /y INSTALLER.md dist\Privacier\INSTALLER.md >nul || goto failed
copy /y VERIFICATION.md dist\Privacier\VERIFICATION.md >nul || goto failed
"dist\Privacier\onionshare\python.exe" -I -B tools\portable.py
if errorlevel 1 goto failed
echo Verifying the portable archive...
setlocal
set "TEMP=%CD%\dist"
set "TMP=%TEMP%"
"dist\Privacier\tsc-engine.exe" --verify-archive "%CD%\dist\Privacier-Windows-x64.zip" >"dist\archive.log" 2>&1
if not "%errorlevel%"=="0" (
    type "dist\archive.log"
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
echo Ready: dist\Privacier\Privacier.exe
if not defined CI pause
exit /b 0
:failed
echo Build failed. Read the first error above.
if not defined CI pause
exit /b 1
