# RTS Control API (Go + PostgreSQL)

Backend de contrôle pour l'infrastructure RTS : authentification des reporters,
**webhook de validation SRT** pour MediaMTX, et **IAM** (gestion des comptes
journalistes) sur PostgreSQL. Sans dépendance lourde : `net/http` (routeur Go 1.22),
`pgx` (PostgreSQL), `bcrypt`.

## Démarrer

```powershell
cd rts-api
docker compose up -d --build
```

Démarre PostgreSQL + l'API sur `http://localhost:8080`. Au premier lancement, la base
est migrée et amorcée avec :

| Compte | Email | Mot de passe | Rôle | Stream ID |
|--------|-------|--------------|------|-----------|
| Admin | `admin@rts.ch` | `admin123` | admin | admin |
| Reporter démo | `reporter@rts.ch` | `reporter123` | reporter | reporter |

## Endpoints

### `POST /auth/login` (public)
```json
// requête
{ "email": "reporter@rts.ch", "password": "reporter123" }
// réponse 200
{ "token": "...", "streamId": "reporter", "streamKey": "ab12…", "role": "reporter" }
```
Le client .NET utilise `streamId` + `streamKey` pour publier en SRT :
`srt://host:8890?streamid=publish:<streamId>:<streamId>:<streamKey>`.

### `POST /v1/mediamtx/auth` (appelé par MediaMTX)
Reçoit `{ip,user,password,token,action,path,protocol,query,...}`.
- `action != publish` → **200** (lectures/playback ouverts).
- `action == publish` → **200** seulement si `path` correspond à un reporter **actif**
  et que le mot de passe SRT == `streamKey`. Sinon **401**.

### IAM — `*/v1/users` (réservé admin, `Authorization: Bearer <token admin>`)
| Méthode | Route | Rôle |
|---------|-------|------|
| GET | `/v1/users` | liste |
| POST | `/v1/users` | créer `{email,password,streamId?,role?}` |
| GET | `/v1/users/{id}` | détail |
| PATCH | `/v1/users/{id}` | modifier `{email?,password?,role?,active?}` |
| DELETE | `/v1/users/{id}` | supprimer |

### Dashboard superviseur & DVR (réservé admin)
- **`GET /`** — page web de supervision (régie / chef d'édition). Login admin, liste des
  directs en cours auto-rafraîchie, bouton **Déconnecter** par flux, onglet **Enregistrements**.
- **`GET /v1/streams`** — directs entrants (via l'API de contrôle MediaMTX), enrichis du reporter.
- **`POST /v1/streams/{name}/kick`** — déconnexion forcée d'un flux.
- **`GET /v1/recordings`** — enregistrements DVR par reporter (via le serveur de playback).

### DVR (enregistrement automatique)
Activé dans `mediamtx.yml` (`record: yes`, `recordFormat: fmp4` → `.mp4`). Les segments sont
écrits dans `mediamtx-main/recordings/<path>/…` (volume Docker). Le chemin de démo `test`
n'est pas enregistré. Téléchargement via le proxy **`GET /v1/recordings/download`** (admin).

### Sécurité des ports
L'**API de contrôle** MediaMTX (`:9997`) et le **serveur de playback** (`:9996`) ne sont **pas**
exposés sur l'hôte : ils ne sont accessibles que sur le réseau Docker interne. Le dashboard Go
(authentifié admin) est l'**unique porte d'entrée** — il les interroge en interne et relaie les
téléchargements. Seuls les ports de flux restent ouverts (RTSP 8554, RTMP 1935, HLS 8888,
WebRTC 8889, SRT 8890/udp).

### `GET /healthz`
État du service.

## Brancher MediaMTX sur le webhook

Dans `mediamtx.yml` :
```yaml
authMethod: http
authHTTPAddress: http://host.docker.internal:8080/v1/mediamtx/auth
authHTTPExclude:
  - action: api
  - action: metrics
  - action: pprof
  - action: read
  - action: playback
  - { action: publish, path: test }   # laisse le chemin de démo publier sans clé
```
Puis `docker compose restart mediamtx`. Désormais tout publish SRT est validé par l'API ;
sans clé valide, MediaMTX refuse la connexion.

## Architecture

```
cmd/server          point d'entrée + arrêt gracieux
internal/config     configuration (env)
internal/token      jetons HMAC-SHA256 (stdlib)
internal/store      PostgreSQL (pgx) : users, seed, requêtes
internal/httpapi    routeur, middleware admin, handlers (login / webhook / IAM)
```
