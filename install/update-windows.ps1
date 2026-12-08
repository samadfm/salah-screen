# Salah Screen updater for Windows. Downloads the newest release if it is missing or newer,
# checks the SHA256 checksum, then replaces the program. Called by windows-kiosk.bat.
$ErrorActionPreference = 'Stop'
$repo = 'samadfm/salah-screen'
$dir  = $PSScriptRoot
$exe  = Join-Path $dir 'salah-screen-windows-amd64.exe'
try {
  [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
  $rel = Invoke-RestMethod "https://api.github.com/repos/$repo/releases/latest" -TimeoutSec 20
  $latest = $rel.tag_name
  $current = ''
  if (Test-Path $exe) { $current = ((& $exe -version) -split ' ')[-1] }
  if ($current -eq $latest) { Write-Host "Salah Screen is up to date ($current)"; exit 0 }
  $tmp = Join-Path $env:TEMP 'salah-screen-new.exe'
  Invoke-WebRequest "https://github.com/$repo/releases/download/$latest/salah-screen-windows-amd64.exe" -OutFile $tmp -UseBasicParsing
  $sumFile = Join-Path $env:TEMP 'salah-screen-SHA256SUMS.txt'
  Invoke-WebRequest "https://github.com/$repo/releases/download/$latest/SHA256SUMS.txt" -OutFile $sumFile -UseBasicParsing
  $line = Get-Content $sumFile | Where-Object { $_ -match 'salah-screen-windows-amd64\.exe$' } | Select-Object -First 1
  if (-not $line) { Write-Host 'Checksum list has no Windows entry, update skipped'; exit 0 }
  $want = ($line -split '\s+')[0].ToLower()
  $got = (Get-FileHash $tmp -Algorithm SHA256).Hash.ToLower()
  if ($want -ne $got) { Write-Host 'Checksum check failed, update skipped'; Remove-Item $tmp; exit 0 }
  Get-Process salah-screen-windows-amd64 -ErrorAction SilentlyContinue | Stop-Process -Force
  Start-Sleep 1
  Move-Item $tmp $exe -Force
  Write-Host "Salah Screen updated to $latest"
} catch {
  Write-Host "Update check skipped: $($_.Exception.Message)"
}
