# RTS SDI Playout Agent

Sortie **programme régie** vers une carte **Blackmagic DeckLink** (SDI/HDMI) installée
sur le **serveur**. La régie choisit, depuis le dashboard, quel direct envoyer à
l'antenne ; cet agent le joue sur la carte.

## Pourquoi un agent sur l'hôte ?

Une carte DeckLink est une carte **PCIe physique**. Docker Desktop (Windows) ne peut
pas la passer dans un conteneur Linux. La sortie SDI doit donc tourner **sur l'hôte**,
là où sont installés la carte et le **Blackmagic Desktop Video** driver. L'agent fait le
lien entre l'API (conteneur) et la carte (hôte).

```
Dashboard régie ─► API (rts-api, conteneur) ◄─ heartbeat ─ playout-agent.ps1 (HÔTE) ─► ffmpeg ─► carte DeckLink ─► régie TV
        "→ SDI"        garde le "programme"                interroge + joue
```

## Prérequis (sur le serveur)

1. Carte **Blackmagic DeckLink** + **Desktop Video** driver installés.
2. **ffmpeg** compilé avec DeckLink (le build *gyan.dev full* l'inclut).
3. La stack `rts-api` + `mediamtx` en marche.

## Lancer

```powershell
cd rts-playout
.\playout-agent.ps1
```

Options (ou variables d'env `RTS_API_URL`, `RTS_PLAYOUT_TOKEN`, `RTS_MEDIAMTX_HOST`, `RTS_FFMPEG`) :

| Paramètre | Défaut | Rôle |
|-----------|--------|------|
| `-ApiUrl` | `http://localhost:8080` | API RTS |
| `-Token` | `rts-playout-secret` | doit = `OUTPUT_AGENT_TOKEN` de l'API |
| `-MediaMtxHost` | `localhost` | hôte MediaMTX (lecture RTSP `:8554`) |
| `-Ffmpeg` | auto | chemin de `ffmpeg.exe` |
| `-FormatCode` | (vide) | mode de sortie carte, ex. `Hi50`, `Hp50` (si ffmpeg ne l'auto-détecte pas) |

L'agent envoie un *heartbeat* toutes les 2 s : il **remonte les cartes détectées** (visible
dans le dashboard) et **reçoit le programme** à jouer. Quand la régie route un direct vers
le SDI, il lance :

```
ffmpeg -rtsp_transport tcp -i rtsp://<mediamtx>:8554/<path> -pix_fmt uyvy422 -f decklink "<carte>"
```

## Côté API

`OUTPUT_AGENT_TOKEN` (env de `rts-api`, défaut `rts-playout-secret`) protège l'endpoint
`POST /v1/output/heartbeat`. Endpoints régie (admin) : `GET/POST/DELETE /v1/output`.
