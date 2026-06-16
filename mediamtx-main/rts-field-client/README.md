# RTS Field Client (.NET / WPF)

Studio portable pour les journalistes de terrain de la RTS. Capture la webcam / carte
d'acquisition + le micro, encode en **H.264/AAC** (GPU si disponible) et publie le flux
vers **MediaMTX** en **SRT**. Ouvre dans **Rider** (ou Visual Studio).

## Fonctionnalités

- **Authentification** : écran de connexion → API Go (`POST /auth/login`) renvoyant un jeton
  de session + un *Stream ID* unique. Repli **mode démo** : si l'API est injoignable, le client
  dérive un Stream ID local et publie directement vers MediaMTX (utile en développement).
- **Sélection des sources** : détection automatique des caméras / micros (DirectShow via ffmpeg).
- **Aperçu local** : retour vidéo temps réel pour cadrer avant de prendre l'antenne.
- **Encodage matériel** : détection automatique `h264_nvenc` (NVIDIA) / `h264_qsv` (Intel) /
  `h264_amf` (AMD), repli `libx264` (CPU).
- **Réglages adaptatifs** : résolution / FPS / bitrate (1080p, 720p, 480p « 4G faible »).
- **Télémétrie** : voyant vert/rouge, débit d'envoi, images/s, images perdues, durée du direct.

## Prérequis

1. **.NET 8 SDK** (`winget install Microsoft.DotNet.SDK.8`).
2. **ffmpeg.exe** accessible. Le client le cherche dans cet ordre :
   `Ffmpeg.Path` (appsettings) → `./ffmpeg/ffmpeg.exe` à côté de l'exe → `PATH` →
   `C:\ffmpeg\bin`. Sinon, bouton **« Localiser ffmpeg… »** dans l'UI.
   Installation : `winget install Gyan.FFmpeg` ou déposer `ffmpeg.exe` dans le dossier de l'app.
3. **MediaMTX** en écoute SRT sur `:8890/udp` (voir le déploiement Docker du dépôt).

## Lancer

```powershell
dotnet run --project src/RtsFieldClient
```

Connexion (mode démo coché) → choisir caméra/micro → **Aperçu** → **Passer à l'antenne**.
Le flux est alors lisible sur :

- WebRTC : `http://localhost:8889/<streamId>`
- HLS    : `http://localhost:8888/<streamId>/`

## Configuration — `appsettings.json`

```json
{
  "Api":   { "BaseUrl": "http://localhost:8080", "AllowOfflineMode": true },
  "Media": { "SrtHost": "localhost", "SrtPort": 8890 },
  "Ffmpeg":{ "Path": "" }
}
```

## Architecture

| Couche | Élément |
|--------|---------|
| Vues (WPF) | `Views/LoginWindow`, `Views/MainWindow` |
| ViewModels | `LoginViewModel`, `MainViewModel` (MVVM, sans framework) |
| Services | `ApiClient` (auth), `DeviceEnumerator`, `EncoderDetector`, `PreviewService`, `StreamingEngine` (ffmpeg → SRT), `FfmpegLocator` |

Le flux SRT est publié vers `srt://<host>:<port>?streamid=publish:<streamId>` — format
attendu par MediaMTX.

## Contrat attendu de l'API Go (à implémenter côté serveur)

`POST /auth/login`  ·  body `{ "email": "...", "password": "..." }`
→ `200 { "token": "...", "streamId": "..." }`

 reporter@rts.ch / reporter123
 Serveur  : 192.168.1.233   Port : 8081
 Login    : reporter@rts.ch   Mot de passe : reporter123
 (ou admin@rts.ch / 2fa0f6b0d08b687fc69416c6)
