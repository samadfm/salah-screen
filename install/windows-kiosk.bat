@echo off
rem Salah Screen for Windows: this one file downloads the program, keeps it updated,
rem starts it and shows the prayer screen full screen in Microsoft Edge.
rem Put this file in its own folder, for example C:\SalahScreen, and double click it.
rem To start at logon, put a shortcut to this file in shell:startup.
rem To only show a screen from another device, change URL below.
set URL=http://localhost:8080/display/
cd /d "%~dp0"
powershell -NoProfile -ExecutionPolicy Bypass -Command "try { Invoke-WebRequest 'https://raw.githubusercontent.com/samadfm/salah-screen/main/install/update-windows.ps1' -OutFile '%~dp0update-windows.ps1' -UseBasicParsing } catch { }"
if exist "%~dp0update-windows.ps1" powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0update-windows.ps1"
if exist salah-screen-windows-amd64.exe (
  tasklist /fi "imagename eq salah-screen-windows-amd64.exe" | find /i "salah-screen" >nul || start "" /min salah-screen-windows-amd64.exe -data "%~dp0data"
)
timeout /t 3 /nobreak >nul
start "" msedge --kiosk "%URL%" --edge-kiosk-type=fullscreen --no-first-run
