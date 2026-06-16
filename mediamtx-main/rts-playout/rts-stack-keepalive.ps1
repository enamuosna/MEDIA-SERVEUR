<#
  rts-stack-keepalive.ps1
  Keeps the whole RTS stack running. Some environments (Docker Desktop resource
  saver, sleep/wake, engine cycling) stop the compose project and `restart:
  unless-stopped` does not always bring it back. This watcher runs
  `docker compose up -d` periodically — idempotent (no-op when already up), and
  restarts the stack within a couple of minutes if anything stopped it.

  Usage:
    rts-stack-keepalive.ps1            # ensure once and exit
    rts-stack-keepalive.ps1 -Watch     # run forever, checking every 2 min
#>
param(
    # Default to the repo layout relative to this script (portable across machines).
    [string]$ApiDir = (Join-Path $PSScriptRoot "..\rts-api"),
    [string]$MtxDir = (Join-Path $PSScriptRoot "..\mediamtx-main"),
    [switch]$Watch,
    [int]$IntervalSeconds = 120
)

$ErrorActionPreference = 'SilentlyContinue'
$log = Join-Path $env:TEMP 'rts_stack_keepalive.log'
function Write-Log($m) { Add-Content -LiteralPath $log -Value ("[{0}] {1}" -f (Get-Date -Format s), $m) }

function Ensure-Stack {
    # Wait until the Docker engine answers.
    docker info *> $null 2>&1
    if ($LASTEXITCODE -ne 0) { Write-Log "moteur Docker pas pret"; return }

    # rts-api project first (it creates the network mediamtx joins). `up -d` is
    # idempotent: nothing happens if everything is already running.
    Push-Location $ApiDir
    $before = (docker ps --filter "name=rts-api" --filter "status=running" -q 2>$null)
    docker compose up -d *> $null 2>&1
    Pop-Location
    if (-not $before) { Write-Log "stack rts-api (re)demarree" }

    # mediamtx (separate compose project; needs the rts-api network to exist).
    if (Test-Path $MtxDir) {
        Push-Location $MtxDir
        docker compose up -d *> $null 2>&1
        Pop-Location
    }
}

if ($Watch) {
    $mutex = New-Object System.Threading.Mutex($false, "Global\RtsStackKeepalive")
    if (-not $mutex.WaitOne(0)) { exit 0 }   # only one watcher
    Write-Log "keepalive demarre (intervalle ${IntervalSeconds}s)"
    while ($true) {
        try { Ensure-Stack } catch { Write-Log "erreur: $($_.Exception.Message)" }
        Start-Sleep -Seconds $IntervalSeconds
    }
} else {
    Ensure-Stack
}
