<#
  rts-db-backup-now.ps1
  Trigger an immediate PostgreSQL backup (outside the schedule) and show where it
  landed. The dump goes to ./backups/last and ./backups/daily on the host.
#>
param([string]$Container = "rts-db-backup")

$ErrorActionPreference = "Stop"
Write-Host "Sauvegarde immediate en cours..."
docker exec $Container sh /db-backup-loop.sh once
if ($LASTEXITCODE -ne 0) { Write-Host "Echec (code $LASTEXITCODE)." -ForegroundColor Red; exit $LASTEXITCODE }

$backupsDir = Join-Path $PSScriptRoot "..\backups"
$latest = Get-ChildItem -Path $backupsDir -Recurse -Filter *.sql.gz -ErrorAction SilentlyContinue |
          Sort-Object LastWriteTime | Select-Object -Last 1
if ($latest) {
    Write-Host ("OK -> {0}  ({1:n0} Ko)" -f $latest.FullName, ($latest.Length / 1KB)) -ForegroundColor Green
} else {
    Write-Host "Sauvegarde lancee, mais aucun fichier .sql.gz trouve dans $backupsDir" -ForegroundColor Yellow
}
