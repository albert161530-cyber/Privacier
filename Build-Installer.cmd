@echo off
setlocal
cd /d "%~dp0"
where go.exe >nul 2>nul || (echo Install Go 1.25.12 or later. & exit /b 1)
if not exist "dist\Privacier-Windows-x64.zip" (echo Run Build.cmd first or supply the release ZIP. & exit /b 1)
set "PRIVACIER_TEST_ARCHIVE=%CD%\dist\Privacier-Windows-x64.zip"
pushd installer || exit /b 1
go vet ./... && go test -count=1 ./... && go run ./cmd/build
if errorlevel 1 (popd & exit /b 1)
popd
exit /b 0
