# Déployer RTS sur une autre machine (Docker Desktop)

La partie **serveur** tourne entièrement dans Docker (API Go + PostgreSQL +
MediaMTX + sauvegardes). Le **client de terrain** est une appli Windows séparée
(voir tout en bas).

## 1. Prérequis sur la nouvelle machine

- **Docker Desktop** installé et **démarré**, en mode **Linux containers** (WSL2).
- **PowerShell** (déjà présent sous Windows).
- Le **dossier du projet** copié sur la machine (voir §2).

## 2. Copier le projet

Copie tout le dossier racine (celui qui contient `rts-api/`, `mediamtx-main/`,
`rts-playout/`, `deploy.ps1`). Tu peux le zipper, le mettre sur clé USB, ou le
cloner s'il est sur Git.

**À NE PAS copier** (propre à l'ancienne machine / regénéré) :

- `rts-api/.env` (secrets — un nouveau sera généré)
- `rts-api/backups/`, `mediamtx-main/recordings/` (données)
- `rts-api/.../bin/`, `obj/` (artefacts de build)

## 3. Déploiement en une commande

Dans PowerShell, à la **racine du projet** :

```powershell
# build + démarre tout, et installe les gardiens (maintien stack + suivi IP)
.\deploy.ps1 -InstallWatchers
```

Le script :

1. vérifie que Docker tourne ;
2. **génère `rts-api/.env`** avec des secrets forts et **affiche le mot de passe
   admin** (note-le !) ;
3. construit et démarre **rts-api d'abord** (il crée le réseau Docker que MediaMTX
   rejoint), **puis MediaMTX** ;
4. règle le **WebRTC régie** sur l'IP LAN de la machine ;
5. (avec `-InstallWatchers`) installe au démarrage de session : le **maintien de
   la stack** (relance si elle s'arrête) et le **suivi d'IP** (met à jour le
   WebRTC si l'IP change) ;
6. affiche l'**URL d'accès + les identifiants**.

> Première fois : le build (images Go + MediaMTX compilé depuis les sources) peut
> prendre quelques minutes.

## 4. Vérifier / accéder

- Sur le PC serveur : **`http://localhost:8081`**
- Depuis le réseau : **`http://<IP-DU-SERVEUR>:8081`**
- Login régie : `admin@rts.ch` / *(le mot de passe affiché par `deploy.ps1`)*

Onglets : Directs · Enregistrements (DVR) · Comptes · Supervision (NOC).

## 5. Déploiement manuel (si tu n'utilises pas `deploy.ps1`)

```powershell
# 1) secrets
Copy-Item rts-api\.env.example rts-api\.env   # puis édite .env (mots de passe forts)

# 2) rts-api EN PREMIER (crée le réseau rts-api_default)
cd rts-api;        docker compose up -d --build; cd ..

# 3) MediaMTX (rejoint ce réseau)
cd mediamtx-main;  docker compose up -d --build; cd ..

# 4) WebRTC régie : IP LAN de la machine
.\rts-playout\rts-webrtc-ip-sync.ps1
```

## 6. Ports utilisés

| Port | Usage |
|---|---|
| **8081** | Régie web (l'app) |
| 8554 / 1935 / 8888 / 8889(+8189/udp) | RTSP / RTMP / HLS / WebRTC |
| 8890/udp | SRT (publication des reporters) |

> 8081 (et pas 8080) car sur l'ancienne machine 8080 était squatté. Sur une
> machine propre tu peux repasser à 8080 en changeant `0.0.0.0:8081:8080` dans
> `rts-api/docker-compose.yml`.

## 7. IP du serveur (important)

Donne au serveur une **IP fixe** (réservation DHCP sur la box, ou IP statique
Windows). Sinon l'IP change (DHCP) et l'URL réseau change à chaque fois. Le
gardien de suivi d'IP met le WebRTC à jour tout seul, mais l'URL que tu tapes,
elle, suit l'IP. `localhost:8081` marche toujours sur le serveur.

## 8. Sauvegardes & restauration

Automatiques (voir `rts-api/BACKUP.md`). Pense à copier `rts-api/backups/`
hors-site.

## 9. Client de terrain (machines reporters) — hors Docker

C'est une appli **Windows (.NET 8 + WPF)**, à installer sur chaque PC reporter :

1. Installer **.NET 8 Desktop Runtime** et **ffmpeg** (et pointer son chemin dans
   `appsettings.json` → `Ffmpeg.Path`).
2. Copier le dossier `rts-field-client\src\RtsFieldClient\bin\Debug\net8.0-windows\`
   (ou faire `dotnet publish -c Release` pour un paquet autonome).
3. Lancer `RtsFieldClient.exe` → écran **« Connexion au serveur »** : saisir
   l'**IP du serveur** + le port **8081** → login → go-live.

Le client mémorise le serveur ; plus besoin de toucher à `appsettings.json`.
