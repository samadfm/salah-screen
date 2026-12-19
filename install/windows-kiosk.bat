@echo off
setlocal
rem Salah Screen for Windows: this single file downloads the newest release,
rem verifies its SHA256 checksum, locks data folder permissions, starts the server
rem and opens the prayer screen full screen in Microsoft Edge.
rem Put this file in its own folder, for example C:\SalahScreen, and double click it.
rem To start at logon, put a shortcut to this file in shell:startup.
rem To only show a screen from another device, change URL below.
set "URL=http://localhost:8080/display/"
set "SALAH_DIR=%~dp0"
cd /d "%SALAH_DIR%"
if not exist "%SALAH_DIR%data" mkdir "%SALAH_DIR%data"
icacls "%SALAH_DIR%data" /inheritance:r /grant:r "*S-1-5-32-544:(OI)(CI)F" "*S-1-5-18:(OI)(CI)F" "%USERNAME%:(OI)(CI)F" >nul 2>&1
if errorlevel 1 echo Warning: could not restrict permissions on the data folder.
powershell -NoProfile -ExecutionPolicy Bypass -Command "$ErrorActionPreference='Stop'; $dir=$env:SALAH_DIR; $exe=Join-Path $dir 'salah-screen-windows-amd64.exe'; $tmp=Join-Path $dir 'salah-screen-windows-amd64.exe.new'; $sum=Join-Path $dir 'salah-screen-SHA256SUMS.txt.tmp'; try { [Net.ServicePointManager]::SecurityProtocol=[Net.SecurityProtocolType]::Tls12; $rel=Invoke-RestMethod 'https://api.github.com/repos/samadfm/salah-screen/releases/latest' -TimeoutSec 20; $tag=[string]$rel.tag_name; if ($tag -notmatch '^v\d+\.\d+\.\d+(-[A-Za-z0-9.]+)?$') { exit 0 }; $cur=''; if (Test-Path -LiteralPath $exe) { $cur=((& $exe -version) -split ' ')[-1] }; if ($cur -eq $tag) { exit 0 }; $base='https://github.com/samadfm/salah-screen/releases/download/' + $tag + '/'; Invoke-WebRequest ($base + 'salah-screen-windows-amd64.exe') -OutFile $tmp -UseBasicParsing; Invoke-WebRequest ($base + 'SHA256SUMS.txt') -OutFile $sum -UseBasicParsing; $ln=Get-Content -LiteralPath $sum | Where-Object { $_ -match '^([a-fA-F0-9]{64})\s+\*?salah-screen-windows-amd64\.exe$' } | Select-Object -First 1; Remove-Item -LiteralPath $sum -Force -ErrorAction SilentlyContinue; if (-not $ln) { Remove-Item -LiteralPath $tmp -Force -ErrorAction SilentlyContinue; exit 0 }; $want=($ln -split '\s+')[0].ToLower(); $got=(Get-FileHash -LiteralPath $tmp -Algorithm SHA256).Hash.ToLower(); if ($want -ne $got) { Write-Host 'Checksum check failed, update skipped'; Remove-Item -LiteralPath $tmp -Force -ErrorAction SilentlyContinue; exit 0 }; Get-Process salah-screen-windows-amd64 -ErrorAction SilentlyContinue | Stop-Process -Force; Start-Sleep 1; Move-Item -LiteralPath $tmp -Destination $exe -Force } catch { Remove-Item -LiteralPath $tmp -Force -ErrorAction SilentlyContinue; Remove-Item -LiteralPath $sum -Force -ErrorAction SilentlyContinue }"
if exist "%SALAH_DIR%salah-screen-windows-amd64.exe" (
  tasklist /fi "imagename eq salah-screen-windows-amd64.exe" | find /i "salah-screen" >nul || start "" /min "%SALAH_DIR%salah-screen-windows-amd64.exe" -data "%SALAH_DIR%data"
)
timeout /t 3 /nobreak >nul
start "" msedge --kiosk "%URL%" --edge-kiosk-type=fullscreen --no-first-run --autoplay-policy=no-user-gesture-required
