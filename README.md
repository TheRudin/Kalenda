<p align="center">
  <img src="assets/logo-wordmark.svg" alt="Kalenda — 4K HDR Media Server" width="420" />
</p>

<p align="center">
  <strong>Hochperformanter, selbstgehosteter 4K-HEVC-10-Bit-HDR-Medienserver (Direct-Play-First, GPU-Transcoding-Fallback)</strong><br />
  Single Go Binary · Eingebettete SvelteKit Web-UI · Native Android &amp; Android TV App (Homatics Box R 4K Plus)
</p>

---

## Leitprinzipien

- **Direct-Play-First**: 4K-HEVC-10-Bit-HDR-Streams (inkl. TrueHD Atmos / DTS:X & PGS/ASS) werden im Heimnetz per Zero-Copy HTTP Range (`206 Partial Content` via Go `http.ServeContent` / Linux `sendfile`) mit `< 0,5 %` CPU-Last ausgeliefert.
- **Deterministische 4-Stufen Decision Engine**: Keine Heuristik-Rate-Spiele:
  1. `DIRECT_PLAY` — Zero-Copy Byte-Range-Auslieferung
  2. `REMUX` / `REMUX_P8` / `FALLBACK_HDR10` — Container-Remux (fMP4) bzw. Dolby-Vision-Profile-7-Kompatibilität
  3. `AUDIO_ONLY_TRANSCODE` — Video unverändert (`-c:v copy`), nur Audio-Transcode
  4. `TRANSCODE_VIDEO_TONEMAP` / `TRANSCODE_BITRATE_CAP` — Full GPU-Transcode (VA-API / Intel QSV + Vulkan `libplacebo` HDR→SDR Tone Mapping)
- **Single Binary & Minimaler Footprint**: Go 1.24 Backend inkl. statisch eingebetteter SvelteKit Web-UI (`embed.FS`) und Pure-Go SQLite 3 im WAL-Modus (`< 50 MB` RAM im Idle).
- **Kein Feature-Bloat**: 100 % Fokus auf Filme & Serien.

---

## Monorepo-Architektur

```text
Kalenda/
├── assets/                 # Minimalistisches modernes lila Elefanten-Logo (SVG)
├── server/                 # Go 1.24+ (chi/v5, huma/v2 OpenAPI 3.1, modernc.org/sqlite WAL, sqlc, goose, Argon2id, JWT v5, fsnotify, ffprobe/ffmpeg)
├── web/                    # SvelteKit (@sveltejs/adapter-static), TypeScript, Tailwind CSS, openapi-fetch, hls.js
├── android/                # Kotlin Multi-Module (:core, :app-tv Compose for TV, :app-mobile Compose + Room Offline-Downloads, Media3 SurfaceView)
├── .github/workflows/      # Automatisierte CI/CD-Pipeline (Go Tests, OpenAPI Sync, Playwright, Android APK Build, Multi-Arch Docker)
├── Dockerfile              # Multi-Stage Build (Node 22 + Go 1.24 Alpine + Debian Runtime mit FFmpeg/VA-API/Vulkan)
├── docker-compose.yml      # GPU-Passthrough (/dev/dri), RAM-Disk (/dev/shm/kalenda), Read-Only Medien-Volumes
└── Caddyfile               # Reverse Proxy für TLS/HTTPS Remote-Zugriff
```

---

## Quick Start (Docker Compose)

```bash
export KALENDA_JWT_SECRET="$(openssl rand -hex 32)"
export KALENDA_TMDB_API_KEY="dein-tmdb-api-key" # optional
docker compose up -d --build
```

Öffne danach `http://localhost:8096` im Browser.
Standard-Login beim ersten Start (per Env konfigurierbar): `admin` / `kalenda123`.

---

## Lokale Entwicklung & Tests

### 1. Backend (`kalenda-server`)

```bash
cd server
sqlc diff
go test -race -cover ./...
go run ./cmd/export-openapi ../web/openapi.json
```

### 2. Web-UI (`kalenda-web`, eingebettet via `embed.FS`)

```bash
cd web
npm install
npm run gen:api
npm run check
npm run build   # baut direkt nach ../server/internal/webui/dist
```

Danach Single Binary starten:

```bash
cd server
go run ./cmd/kalenda-server
```

### 3. Android TV & Android Mobile (`kalenda-android`)

```bash
cd android
gradle testDebugUnitTest lint assembleDebug
```

- `:app-tv` — Optimiert für **Homatics Box R 4K Plus** & Android TV (`androidx.tv.material3`, D-Pad Focus, Media3 ExoPlayer auf `SurfaceView`, 24p Frame-Rate-Matching, TrueHD/DTS:X Passthrough, Stats for Nerds, Subtitle-Delay ± ms).
- `:app-mobile` — Touch-UI, einstellbares Bitrate-Limit für unterwegs, Offline-Downloads via Room + DataStore.

---

## Zentrale API-Endpunkte (OpenAPI 3.1 unter `/openapi.json`)

| Bereich | Endpunkte |
| --- | --- |
| **Auth** | `POST /api/v1/auth/login`, `POST /api/v1/auth/refresh`, `GET /api/v1/auth/me` |
| **Profile** | `GET/POST /api/v1/profiles`, `PUT/DELETE /api/v1/profiles/{id}` (`max_fsk`, Auto-Language & Forced-Sub) |
| **Library** | `GET /api/v1/library/items`, `GET /api/v1/library/items/{id}`, `GET /api/v1/library/continue-watching`, `POST /api/v1/library/scan`, `PUT /api/v1/library/items/{id}/rematch` |
| **Playback** | `POST /api/v1/playback/negotiate`, `POST /api/v1/playback/progress` |
| **Streaming** | `GET /stream/direct/{media_id}`, `GET /stream/hls/{session_id}/master.m3u8`, `GET /stream/hls/{session_id}/{segment}`, `DELETE /stream/hls/{session_id}` |
| **Admin** | `GET /api/v1/admin/sessions`, `DELETE /api/v1/admin/sessions/{session_id}`, `POST /api/v1/admin/backup`, `GET/POST/DELETE /api/v1/admin/webhooks` |
