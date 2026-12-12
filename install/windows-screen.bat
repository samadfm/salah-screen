@echo off
rem Salah Screen screen only: shows a site from a central Salah Screen server
rem full screen in Microsoft Edge. No server runs on this computer.
rem 1. Change the address below to the screen link from your admin console.
rem 2. To start at logon, put a shortcut to this file in shell:startup.
set "URL=http://192.168.1.20:8080/display/?site=main"
start "" msedge --kiosk "%URL%" --edge-kiosk-type=fullscreen --no-first-run --autoplay-policy=no-user-gesture-required
