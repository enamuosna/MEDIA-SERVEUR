<#
  rts-db-restore.ps1
  Restore a PostgreSQL dump (.sql.gz produced by the db-backup service) back into
  the running 'rts' database.

  DESTRUCTIVE: the dumps are made with --clean --if-exists, so restoring replaces
  the current schema and data. Always confirm before running in production.

  Examples:
    .\rts-db-restore.ps1                              # list available backups
    .\rts-db-restore.ps1 -File ..\backups\daily\rts-2026-06-14.sql.gz
#>
param(
    [string]$File,
    [string]$Container = "rts-postgres",
    [string]$Db = "rts",
    [string]$DbUser = "rts",
    [switch]$Force
)

$ErrorActionPreference = "Stop"
$backupsDir = Join-Path $PSScriptRoot "..\backups"

if (-not $File) {
    Write-Host "Sauvegardes disponibles (plus récentes en bas) :"
    Get-ChildItem -Path $backupsDir -Recurse -Filter *.sql.gz -ErrorAction SilentlyContinue |
        Sort-Object LastWriteTime |
        ForEach-Object { "  {0}  ({1:n0} Ko, {2})" -f $_.FullName, ($_.Length / 1KB), $_.LastWriteTime }
    Write-Host "`nUsage : .\rts-db-restore.ps1 -File <chemin\vers\dump.sql.gz>"
    return
}

if (-not (Test-Path -LiteralPath $File)) { throw "Fichier introuvable : $File" }

if (-not $Force) {
    Write-Host "ATTENTION : ceci ECRASE la base '$Db' (donnees actuelles remplacees)." -ForegroundColor Yellow
    if ((Read-Host "Taper OUI pour confirmer") -ne "OUI") { Write-Host "Annule."; return }
}

# Password from .env (used as PGPASSWORD inside the container).
$pw = ""
$envFile = Join-Path $PSScriptRoot "..\.env"
if (Test-Path $envFile) {
    $m = Select-String -Path $envFile -Pattern '^POSTGRES_PASSWORD=(.*)$' | Select-Object -First 1
    if ($m) { $pw = $m.Matches[0].Groups[1].Value.Trim() }
}

Write-Host "Restauration de $File -> base '$Db'..."
docker cp -- "$File" "${Container}:/tmp/rts-restore.sql.gz"
# Handle both real-gzip dumps and plain-SQL dumps (detected by magic bytes).
docker exec -e PGPASSWORD=$pw $Container sh -c "if gzip -t /tmp/rts-restore.sql.gz 2>/dev/null; then gunzip -c /tmp/rts-restore.sql.gz; else cat /tmp/rts-restore.sql.gz; fi | psql -v ON_ERROR_STOP=1 -U $DbUser -d $Db"

if ($LASTEXITCODE -eq 0) {
    Write-Host "Restauration terminee dans '$Db'." -ForegroundColor Green
    Write-Host "Redemarrez l'API pour repartir propre :  docker restart rts-api"
} else {
    Write-Host "Echec de la restauration (code $LASTEXITCODE)." -ForegroundColor Red
}
