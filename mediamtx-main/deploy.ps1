<#
  deploy.ps1 — Déploiement de la plateforme RTS sur une machine avec Docker
  Desktop. À lancer depuis la racine du projet (le dossier qui contient rts-api/,
  mediamtx-main/ et rts-playout/).

  Exemples :
    .\deploy.ps1                    # build + démarre tout
    .\deploy.ps1 -InstallWatchers   # + installe les gardiens au démarrage de session
    .\deploy.ps1 -SkipBuild         # redémarre sans reconstruire les images
#>
param([switch]$InstallWatchers, [switch]$SkipBuild)

# 'Continue' (not 'Stop'): docker compose writes progress to stderr, which under
# 'Stop' aborts the script. Critical failures use explicit throw / $LASTEXITCODE.
$ErrorActionPreference = 'Continue'
$root    = $PSScriptRoot
$apiDir  = Join-Path $root 'rts-api'
$mtxDir  = Join-Path $root 'mediamtx-main'
$playDir = Join-Path $root 'rts-playout'

function Step($m) { Write-Host "`n=== $m ===" -ForegroundColor Cyan }
function Rand($n) { -join ((1..$n) | ForEach-Object { '{0:x2}' -f (Get-Random -Maximum 256) }) }

# 0) Sanity
foreach ($d in $apiDir, $mtxDir) { if (-not (Test-Path $d)) { throw "Dossier manquant : $d (lance le script depuis la racine du projet)" } }

# 1) Docker
Step "Vérification de Docker"
docker info *> $null 2>&1
if ($LASTEXITCODE -ne 0) { throw "Docker Desktop n'est pas démarré. Lance-le (mode Linux containers) puis relance ce script." }
Write-Host "Docker OK"

# 2) Secrets (.env) — généré seulement s'il manque
Step "Configuration des secrets (.env)"
$envFile = Join-Path $apiDir '.env'
if (Test-Path $envFile) {
    Write-Host ".env déjà présent — conservé."
} else {
    $adminPw = Rand 12
    @(
        "POSTGRES_PASSWORD=$(Rand 18)"
        "JWT_SECRET=$(Rand 32)"
        "ADMIN_EMAIL=admin@rts.ch"
        "ADMIN_PASSWORD=$adminPw"
        "SEED_DEMO_REPORTER=true"
        "OUTPUT_AGENT_TOKEN=$(Rand 20)"
        "LOGIN_RATE_MAX=10"
        "LOGIN_RATE_WINDOW_SEC=60"
        "RECORDINGS_RETENTION_DAYS=0"
        "BACKUP_INTERVAL_SEC=86400"
        "BACKUP_KEEP_DAYS=7"
        "TZ=Europe/Zurich"
    ) -join "`n" | Set-Content -Path $envFile -Encoding ascii -NoNewline
    Write-Host "  .env créé." -ForegroundColor Green
    Write-Host "  >>> MOT DE PASSE ADMIN : $adminPw  (note-le, c'est la seule copie !)" -ForegroundColor Yellow
}

# Dossiers bind-mount (créés s'ils manquent)
foreach ($d in (Join-Path $mtxDir 'recordings'), (Join-Path $apiDir 'backups')) {
    if (-not (Test-Path $d)) { New-Item -ItemType Directory -Force -Path $d | Out-Null }
}

# 3) rts-api d'abord (crée le réseau que MediaMTX rejoint), puis MediaMTX
Step "Démarrage de rts-api (API + PostgreSQL + sauvegardes)"
Push-Location $apiDir
$o = if ($SkipBuild) { docker compose up -d 2>&1 } else { docker compose up -d --build 2>&1 }
Pop-Location
if ($LASTEXITCODE -ne 0) { Write-Host ($o | Out-String) -ForegroundColor Red; throw "Échec du démarrage de rts-api" }
Write-Host "rts-api OK"

Step "Démarrage de MediaMTX"
Push-Location $mtxDir
$o = if ($SkipBuild) { docker compose up -d 2>&1 } else { docker compose up -d --build 2>&1 }
Pop-Location
if ($LASTEXITCODE -ne 0) { Write-Host ($o | Out-String) -ForegroundColor Red; throw "Échec du démarrage de MediaMTX" }
Write-Host "MediaMTX OK"

# 4) WebRTC régie : annonce l'IP LAN de CETTE machine
Step "WebRTC régie — IP LAN de cette machine"
& (Join-Path $playDir 'rts-webrtc-ip-sync.ps1')

# 5) (option) gardiens au démarrage de session : maintien de la stack + suivi IP
if ($InstallWatchers) {
    Step "Installation des gardiens (démarrage de session)"
    $startup = [Environment]::GetFolderPath('Startup')
    foreach ($s in 'rts-webrtc-ip-sync', 'rts-stack-keepalive') {
        $ps1 = Join-Path $playDir "$s.ps1"
        $vbs = Join-Path $startup "$s.vbs"
        $line = 'CreateObject("WScript.Shell").Run "powershell.exe -NoProfile -ExecutionPolicy Bypass -WindowStyle Hidden -File ""' + $ps1 + '"" -Watch", 0, False'
        Set-Content -Path $vbs -Value $line -Encoding ascii
        Start-Process wscript.exe -ArgumentList "`"$vbs`""
        Write-Host "  installé + lancé : $s"
    }
}

# 6) Vérification + infos d'accès
Step "Vérification"
Start-Sleep -Seconds 5
try { $code = (Invoke-WebRequest "http://localhost:8081/healthz" -UseBasicParsing -TimeoutSec 8).StatusCode } catch { $code = "ECHEC" }
$ip = (Get-NetIPAddress -AddressFamily IPv4 | Where-Object { $_.IPAddress -like '192.168.*' -or $_.IPAddress -like '10.*' } | Select-Object -First 1).IPAddress
$adminPwShown = (Select-String -Path $envFile -Pattern '^ADMIN_PASSWORD=(.*)$').Matches.Groups[1].Value

Write-Host "`nAPI /healthz : $code"
Write-Host "`n========================================" -ForegroundColor Green
Write-Host " RTS déployé — accès régie web :" -ForegroundColor Green
Write-Host "   sur ce PC     : http://localhost:8081"
Write-Host "   sur le réseau : http://$ip`:8081"
Write-Host "   login         : admin@rts.ch / $adminPwShown"
Write-Host "========================================" -ForegroundColor Green
