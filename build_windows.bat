@echo off
setlocal
cd /d "%~dp0"
if not exist dist mkdir dist
cd src
set GOOS=windows
set GOARCH=amd64
set CGO_ENABLED=0
go build -trimpath -ldflags "-s -w -H=windowsgui" -o ..\dist\VideoConv.exe .\os\windows
if errorlevel 1 (
    echo Build failed.
    exit /b 1
)
cd ..
echo Built dist\VideoConv.exe
