# Sauvegardes PostgreSQL — RTS

La base `rts` (comptes/IAM, programme SDI, réglages) est sauvegardée
automatiquement par le service **`db-backup`** (image `postgres:16-alpine` +
`scripts/db-backup-loop.sh`).

## Ce qui tourne tout seul

- **Quoi** : un `pg_dump --clean --if-exists` complet de la base `rts`,
  **réellement gzippé** (`rts-<horodatage>.sql.gz`). `pg_dump` est de la **même
  version** que le serveur (postgres 16).
- **Quand** : une sauvegarde **au démarrage**, puis toutes les
  `BACKUP_INTERVAL_SEC` secondes (défaut `86400` = quotidien).
- **Où** : dans **`rts-api/backups/daily/`** sur l'hôte (bind-mount) → **survit à
  la perte du conteneur ou du volume**. `backups/rts-latest.sql.gz` pointe sur le
  dernier dump.
- **Rétention** : les dumps de plus de `BACKUP_KEEP_DAYS` jours (défaut 7) sont
  purgés automatiquement.

Réglages dans `.env` (voir `.env.example`) : `BACKUP_INTERVAL_SEC`,
`BACKUP_KEEP_DAYS`.

## Sauvegarder maintenant (hors planning)

```powershell
.\scripts\rts-db-backup-now.ps1
# ou directement :
docker exec rts-db-backup sh /db-backup-loop.sh once
```

## Restaurer

> ⚠️ **Destructif** : remplace les données actuelles de `rts`.

```powershell
# 1) lister les sauvegardes
.\scripts\rts-db-restore.ps1

# 2) restaurer un fichier précis
.\scripts\rts-db-restore.ps1 -File .\backups\daily\rts-20260614-213029.sql.gz

# 3) repartir propre
docker restart rts-api
```

## Reprise après sinistre (machine neuve / volume perdu)

1. Réinstaller la stack (`docker compose up -d --build`) avec le **même `.env`**
   (surtout `POSTGRES_PASSWORD`). Postgres recrée le rôle `rts` + la base vide à
   l'init.
2. Restaurer le dernier dump : `.\scripts\rts-db-restore.ps1 -File <dump>`.
3. `docker restart rts-api`.

> Garder une **copie hors-site** des `backups/` (cloud, disque externe) pour une
> vraie résilience : le bind-mount protège de la perte du volume Docker, pas de la
> perte de la machine.
