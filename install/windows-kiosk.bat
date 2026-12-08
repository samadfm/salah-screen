@echo off
rem Starts the Salah Screen server and shows the display full screen in Microsoft Edge.
rem Put salah-screen-windows-amd64.exe in the same folder. To start at logon, place a shortcut
rem to this file in shell:startup. To only show a display from another device, change URL.
set URL=http://localhost:8080/display/
cd /d "%~dp0"
if exist salah-screen-windows-amd64.exe start "" /min salah-screen-windows-amd64.exe -data "%~dp0data"
timeout /t 3 /nobreak >nul
start "" msedge --kiosk "%URL%" --edge-kiosk-type=fullscreen --no-first-run
