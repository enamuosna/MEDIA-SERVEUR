<#
RTS SDI Playout Agent
=====================
Runs on the SERVER HOST (where the Blackmagic DeckLink card is installed — a PCIe
card cannot be passed into a Docker container, so playout must run on the host).

It polls the RTS API for the "program" (which live stream the régie routed to the
SDI output) and plays it out to the DeckLink card with ffmpeg:

    ffmpeg -rtsp_transport tcp -i rtsp://<mediamtx>:8554/<path> -pix_fmt uyvy422 -f decklink "<card>"

Usage:
    .\playout-agent.ps1
    .\playout-agent.ps1 -ApiUrl http://localhost:8080 -MediaMtxHost localhost -FormatCode Hi50
#>

param(
  [string]$ApiUrl       = $(if ($env:RTS_API_URL) { $env:RTS_API_URL } else { "http://localhost:8080" }),
  [string]$Token        = $(if ($env:RTS_PLAYOUT_TOKEN) { $env:RTS_PLAYOUT_TOKEN } else { "rts-playout-secret" }),
  [string]$MediaMtxHost = $(if ($env:RTS_MEDIAMTX_HOST) { $env:RTS_MEDIAMTX_HOST } else { "localhost" }),
  [string]$Ffmpeg       = $env:RTS_FFMPEG,
  [string]$FormatCode   = ""   # e.g. Hi50 (1080i50), Hp50 (1080p50)… match your card's output mode
)

if (-not $Ffmpeg) {
  $cmd = (Get-Command ffmpeg -ErrorAction SilentlyContinue).Source
  if ($cmd) { $Ffmpeg = $cmd }
  else {
    $guess = Get-ChildItem "$env:LOCALAPPDATA\Microsoft\WinGet\Packages" -Filter ffmpeg.exe -Recurse -ErrorAction SilentlyContinue | Select-Object -First 1
    if ($guess) { $Ffmpeg = $guess.FullName }
  }
}
if (-not $Ffmpeg) { Write-Error "ffmpeg introuvable — passez -Ffmpeg <chemin>"; exit 1 }

function Get-DeckLinkOutputs {
  try {
    $out = & $Ffmpeg -hide_banner -sinks decklink 2>&1 | Out-String
    if ($out -match 'Unknown input format|not found|Could not') { return @() }
    return @([regex]::Matches($out, "'([^']+)'") | ForEach-Object { $_.Groups[1].Value } | Select-Object -Unique)
  } catch { return @() }
}

Write-Host "RTS Playout agent → API $ApiUrl · MediaMTX $MediaMtxHost · ffmpeg $Ffmpeg"

$current = ""
$proc = $null
$lastErr = ""

while ($true) {
  $devices = Get-DeckLinkOutputs
  $playing = if ($proc -and -not $proc.HasExited) { $current } else { "" }
  $body = @{ devices = $devices; playing = $playing; error = $lastErr } | ConvertTo-Json -Compress

  try {
    $prog = Invoke-RestMethod -Method Post "$ApiUrl/v1/output/heartbeat" `
      -Headers @{ Authorization = "Bearer $Token" } -ContentType 'application/json' -Body $body -TimeoutSec 5
  } catch {
    Write-Host "[$(Get-Date -Format HH:mm:ss)] API injoignable: $($_.Exception.Message)"
    Start-Sleep -Seconds 2; continue
  }

  $want   = if ($prog.active -and $prog.path) { [string]$prog.path } else { "" }
  $device = [string]$prog.device
  if (-not $device -and $devices.Count -gt 0) { $device = $devices[0] }

  $needRestart = ($want -ne $current) -or ($want -and ($null -eq $proc -or $proc.HasExited))
  if ($needRestart) {
    if ($proc -and -not $proc.HasExited) { try { Stop-Process -Id $proc.Id -Force } catch {} }
    $proc = $null; $lastErr = ""

    if ($want) {
      if (-not $device) { $lastErr = "aucune carte DeckLink de sortie détectée"; $current = $want; Start-Sleep 2; continue }
      $read = "rtsp://${MediaMtxHost}:8554/$want"
      $ffArgs = @("-hide_banner","-loglevel","warning","-rtsp_transport","tcp","-i",$read,"-pix_fmt","uyvy422","-f","decklink")
      if ($FormatCode) { $ffArgs += @("-format_code",$FormatCode) }
      $ffArgs += $device
      Write-Host "[$(Get-Date -Format HH:mm:ss)] → SORTIE SDI: '$want' sur '$device'"
      try { $proc = Start-Process $Ffmpeg -PassThru -WindowStyle Hidden -ArgumentList $ffArgs }
      catch { $lastErr = $_.Exception.Message; Write-Host "  échec ffmpeg: $lastErr" }
    } else {
      Write-Host "[$(Get-Date -Format HH:mm:ss)] sortie SDI coupée"
    }
    $current = $want
  }

  Start-Sleep -Seconds 2
}
