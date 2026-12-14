@echo off
setlocal
cd /d "%~dp0"

set GOOS=windows
set GOARCH=amd64
set CGO_ENABLED=0

if not exist "bundle\ffmpeg-essentials.zip" (
    echo.
    echo Missing bundle\ffmpeg-essentials.zip
    echo Download it from https://www.gyan.dev/ffmpeg/builds/ffmpeg-release-essentials.zip
    exit /b 1
)

go build -trimpath -ldflags "-s -w -H=windowsgui" -o VideoConv.exe .
if errorlevel 1 (
    echo.
    echo Build failed.
    exit /b 1
)

echo Built VideoConv.exe
