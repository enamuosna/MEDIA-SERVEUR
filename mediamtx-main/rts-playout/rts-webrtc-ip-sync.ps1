<#
  rts-webrtc-ip-sync.ps1
  Keeps MediaMTX's `webrtcAdditionalHosts` in sync with the server's current LAN
  IPv4 address(es), so the régie WebRTC multiview keeps working when the server's
  DHCP address changes. It only touches anything when the IP actually changes —
  then it rewrites mediamtx.yml and restarts the MediaMTX container.

  Usage:
    rts-webrtc-ip-sync.ps1            # run one check and exit
    rts-webrtc-ip-sync.ps1 -Watch     # run forever, checking every 5 min
#>
param(
    [string]$Yml = "$PSScriptRoot\..\mediamtx-main\mediamtx.yml",
    [string]$Container = "mediamtx",
    [switch]$Watch,
    [int]$IntervalSeconds = 300
)

$ErrorActionPreference = 'SilentlyContinue'
$log = Join-Path $env:TEMP 'rts_webrtc_ip_sync.log'

function Write-Log($msg) {
    Add-Content -LiteralPath $log -Value ("[{0}] {1}" -f (Get-Date -Format s), $msg)
}

function Sync-Once {
    if (-not (Test-Path -LiteralPath $Yml)) { Write-Log "yml introuvable: $Yml"; return }

    # Real LAN IPv4 only: keep 192.168.x / 10.x, drop Docker (172.x), loopback,
    # APIPA. (Extra candidates are harmless; missing ones break WebRTC.)
    $ips = Get-NetIPAddress -AddressFamily IPv4 -ErrorAction SilentlyContinue |
        Where-Object { $_.IPAddress -match '^(192\.168\.|10\.)' } |
        Select-Object -ExpandProperty IPAddress -Unique |
        Sort-Object
    if (-not $ips) { return }

    $desired = 'webrtcAdditionalHosts: [' + (($ips | ForEach-Object { '"' + $_ + '"' }) -join ', ') + ']'

    $content = [IO.File]::ReadAllText($Yml)
    $m = [regex]::Match($content, '(?m)^webrtcAdditionalHosts:.*$')
    if (-not $m.Success) { Write-Log "ligne webrtcAdditionalHosts absente"; return }
    if ($m.Value -eq $desired) { return }   # unchanged → nothing to do (common case)

    # IP changed: rewrite the line and restart MediaMTX so it re-advertises ICE.
    $new = $content.Substring(0, $m.Index) + $desired + $content.Substring($m.Index + $m.Length)
    [IO.File]::WriteAllText($Yml, $new, (New-Object Text.UTF8Encoding $false))
    Write-Log ("MAJ: {0} -> {1}" -f $m.Value.Trim(), $desired)
    try {
        docker restart $Container | Out-Null
        Write-Log "MediaMTX redemarre OK"
    } catch {
        Write-Log "echec docker restart: $($_.Exception.Message)"
    }
}

if ($Watch) {
    # Single instance only: if a watcher already holds the mutex, exit quietly
    # (prevents watchers stacking up across logons / manual launches).
    $mutex = New-Object System.Threading.Mutex($false, "Global\RtsWebrtcIpSync")
    if (-not $mutex.WaitOne(0)) { exit 0 }
    Write-Log "watch demarre (intervalle ${IntervalSeconds}s)"
    while ($true) {
        try { Sync-Once } catch { Write-Log "erreur: $($_.Exception.Message)" }
        Start-Sleep -Seconds $IntervalSeconds
    }
} else {
    Sync-Once
}
