#!/bin/sh
# RTS PostgreSQL backup loop. Produces a REAL gzipped pg_dump (--clean --if-exists)
# of the 'rts' database into /backups/daily, with age-based retention. Runs in a
# postgres:16-alpine container (pg_dump version matches the server). Connection
# comes from PG* env (PGHOST/PGUSER/PGPASSWORD/PGDATABASE).
set -u

DIR=/backups/daily
KEEP_DAYS="${BACKUP_KEEP_DAYS:-7}"
INTERVAL="${BACKUP_INTERVAL_SEC:-86400}"

backup() {
    mkdir -p "$DIR"
    ts=$(date +%Y%m%d-%H%M%S)
    out="$DIR/rts-$ts.sql.gz"
    if pg_dump --clean --if-exists | gzip -9 > "$out.partial"; then
        mv "$out.partial" "$out"
        ln -sf "daily/rts-$ts.sql.gz" /backups/rts-latest.sql.gz
        echo "$(date -Iseconds) [backup] OK $out ($(wc -c < "$out") octets)"
        # retention: drop daily dumps older than KEEP_DAYS
        find "$DIR" -name 'rts-*.sql.gz' -type f -mtime "+$KEEP_DAYS" -delete 2>/dev/null || true
    else
        echo "$(date -Iseconds) [backup] ECHEC pg_dump" >&2
        rm -f "$out.partial"
        return 1
    fi
}

# One-shot mode (used by rts-db-backup-now.ps1): `... once`
if [ "${1:-}" = "once" ]; then
    backup
    exit $?
fi

echo "$(date -Iseconds) [backup] demarrage (intervalle ${INTERVAL}s, retention ${KEEP_DAYS}j)"
backup || true
while true; do
    sleep "$INTERVAL"
    backup || true
done
