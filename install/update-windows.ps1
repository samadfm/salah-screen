# Salah Screen updater for Windows. Downloads the newest release if it is missing or newer,
# checks the SHA256 checksum inside the installation folder, then replaces the program.
$ErrorActionPreference = 'Stop'
$repo = 'samadfm/salah-screen'
$dir  = if ($env:SALAH_DIR) { $env:SALAH_DIR } else { $PSScriptRoot }
$exe  = Join-Path $dir 'salah-screen-windows-amd64.exe'
$tmp  = Join-Path $dir 'salah-screen-windows-amd64.exe.new'
$sumFile = Join-Path $dir 'salah-screen-SHA256SUMS.txt.tmp'
try {
  [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
  $rel = Invoke-RestMethod "https://api.github.com/repos/$repo/releases/latest" -TimeoutSec 20
  $latest = [string]$rel.tag_name
  if ($latest -notmatch '^v\d+\.\d+\.\d+(-[A-Za-z0-9.]+)?$') { Write-Host "Unexpected release tag, update skipped"; exit 0 }
  $current = ''
  if (Test-Path -LiteralPath $exe) { $current = ((& $exe -version) -split ' ')[-1] }
  if ($current -eq $latest) { Write-Host "Salah Screen is up to date ($current)"; exit 0 }
  Invoke-WebRequest "https://github.com/$repo/releases/download/$latest/salah-screen-windows-amd64.exe" -OutFile $tmp -UseBasicParsing
  Invoke-WebRequest "https://github.com/$repo/releases/download/$latest/SHA256SUMS.txt" -OutFile $sumFile -UseBasicParsing
  $line = Get-Content -LiteralPath $sumFile | Where-Object { $_ -match '^([a-fA-F0-9]{64})\s+\*?salah-screen-windows-amd64\.exe$' } | Select-Object -First 1
  Remove-Item -LiteralPath $sumFile -Force -ErrorAction SilentlyContinue
  if (-not $line) { Write-Host 'Checksum list has no Windows entry, update skipped'; Remove-Item -LiteralPath $tmp -Force -ErrorAction SilentlyContinue; exit 0 }
  $want = ($line -split '\s+')[0].ToLower()
  $got = (Get-FileHash -LiteralPath $tmp -Algorithm SHA256).Hash.ToLower()
  if ($want -ne $got) { Write-Host 'Checksum check failed, update skipped'; Remove-Item -LiteralPath $tmp -Force -ErrorAction SilentlyContinue; exit 0 }
  Get-Process salah-screen-windows-amd64 -ErrorAction SilentlyContinue | Stop-Process -Force
  Start-Sleep 1
  Move-Item -LiteralPath $tmp -Destination $exe -Force
  Write-Host "Salah Screen updated to $latest"
} catch {
  Remove-Item -LiteralPath $tmp -Force -ErrorAction SilentlyContinue
  Remove-Item -LiteralPath $sumFile -Force -ErrorAction SilentlyContinue
  Write-Host "Update check skipped: $($_.Exception.Message)"
}
