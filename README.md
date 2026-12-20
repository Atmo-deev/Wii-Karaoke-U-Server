# Wii Karaoke U by JOYSOUND — Private Server (NEX + WAHP/CDN)

Replacement private server and track-building toolkit for **Wii Karaoke U by JOYSOUND** on Wii U (EUR, title ID `0005000010149600`).

Created by **Atmo** — Copyright © 2026 Atmo.  
Built in Go on top of the [Pretendo Network](https://github.com/PretendoNetwork) NEX v2 libraries, with a custom WAHP/CDN backend, dynamic JOYSOUND database generator, UJK0/TPSA AAC audio packager, and JOY-U2 timed lyrics renderer.

> **Status:** Tested end-to-end on **Cemu** (EUR v48): menus, song catalog download, track playback, scrolling/color-wiped lyrics, and animated Miis. Real Wii U console testing is still pending.

## Features

- **NEX v2 Server (`internal/nexv2`)**: PRUDP authentication + secure servers (`nex-go` v2) implementing `TicketGranting`, `SecureConnection`, `Utility` (`AcquireNexUniqueID`), and `Ranking` (`UploadScore`, `GetRanking`, `GetCommonData`, `UploadCommonData`, `GetStats`).
- **WAHP & Local CDN (`internal/cdn`)**: Handles `control_Orchestra300_EU.php` over HTTPS (TLS 1.2 with RSA `AES256-SHA` support for Wii U / Cemu compatibility), unlimited virtual pass responses, and on-the-fly generation of `songdb.bin` (69 sections) and `firstlinedb.bin` from PostgreSQL.
- **Track Converter & Indexer (`cmd/wku-tool`)**: Converts audio (`.mp3`, `.wav`, `.flac`, etc.) and `.lrc` lyrics into Wii Karaoke U's `UJK0` container (MPEG-2 ADTS AAC `TPSA` + `JOY-U2` lyrics + pre-rendered 4-bit glyph bitmaps) and indexes tracks into PostgreSQL.
- **Cemu Workaround (`cemu/graphicPacks/WiiKaraokeU_AXVoiceProtectFix`)**: Graphic pack fixing the white-screen freeze caused by Cemu's `AXVoiceIsProtected` behavior.

## Architecture

```text
Wii U / Cemu ──HTTPS :443──> WAHP / CDN server (control_Orchestra300_EU.php + /assets/)
Wii U / Cemu ──UDP :40000──> NEX Authentication server
Wii U / Cemu ──UDP :40001──> NEX Secure server (Ranking, Utility, SecureConnection)
                               └── PostgreSQL (catalog, users, virtual tickets, scores)
```

## Requirements

- **Go** 1.26+ (see `go.mod`)
- **PostgreSQL** 16 (or Docker + Docker Compose via `docker-compose.yml`)
- **FFmpeg & FFprobe** in `PATH` (for converting audio with `wku-tool`)
- **Python 3.10+** (optional, for `tools/romanize_lrc.py`)
- Your own copy of **Wii Karaoke U by JOYSOUND (EUR)**

## Quick Start

### 1. Start PostgreSQL

```bash
docker compose up -d
```

This starts PostgreSQL 16 and automatically applies [`migrations/001_init.sql`](migrations/001_init.sql).

### 2. Configure `.env`

```bash
cp .env.example .env
```

Edit `.env` to match your environment:

| Variable | Description |
| --- | --- |
| `PRETENDO_ACCOUNT_URL` | Upstream account server URL (e.g. `https://account.pretendo.cc`). |
| `CDN_ADDR` | HTTP bind address for local CDN/API (default `0.0.0.0:8080`). |
| `CDN_HTTPS_ADDR` | HTTPS bind address for WAHP (default `0.0.0.0:443`). |
| `CDN_BASE_URL` | Base URL sent to the client for downloading catalogs and tracks (default `https://ssl.wahp.wah.wup.app.nintendo.net`). |
| `ASSETS_DIR` | Directory where generated DBs and `audio/<id>.bin` live (default `./assets`). |
| `DATABASE_URL` | PostgreSQL connection string for the CDN/catalog backend. |
| `PN_WKU_AUTH_PORT` | UDP port for the NEX Auth server (default `40000`). |
| `PN_WKU_SECURE_PORT` | UDP port for the NEX Secure server (default `40001`). |
| `PN_WKU_SECURE_HOST` | Public IPv4 (or `127.0.0.1` locally) sent to clients for the secure server. |
| `PN_WKU_POSTGRES_URI` | PostgreSQL connection string for the NEX ranking tables. |
| `PN_WKU_KERBEROS_PASSWORD` | Random password for internal NEX system accounts. |
| `PN_WKU_LEGACY_SIGNATURE` | **Must be `0`** for Wii Karaoke U's NEX 3.4.0 build (`1` causes infinite `CONNECT` retransmits). |
| `PN_WKU_LOCAL_MODE` | `1` skips `nex_token` signature verification (local testing only); `0` validates tokens against your account server's keys. |
| `PN_WKU_NEX_TOKEN_AES_KEY` | 64-char hex AES-256 key shared with the account server (required when `PN_WKU_LOCAL_MODE=0`). |
| `PN_WKU_NEX_PASSWORD_SECRET` | Hex password secret (>= 32 bytes) shared with the account server (required when `PN_WKU_LOCAL_MODE=0`). |

### 3. Database XOR Keys (from your own game dump)

No proprietary game files are included in this repository. If your game build requires XOR-obfuscated catalog databases, extract the two 1024-byte XOR tables from your own `app.rpx` dump and place them in:

- `assets/songdb_xorkey.bin`
- `assets/firstlinedb_xorkey.bin`

The server automatically detects and applies them when generating `assets/songdb.bin` and `assets/firstlinedb.bin`.

### 4. Run the Server

```bash
go run ./cmd/server
```

On first startup, if `certs/wku-local.crt` and `certs/wku-local.key` do not exist, the server generates a self-signed RSA certificate automatically.

## Adding Custom Tracks

No audio or lyric files are bundled. You add your own tracks using `wku-tool`.

### CLI (`wku-tool`)

Build a single track and index it in PostgreSQL:

```bash
go run ./cmd/wku-tool build-track \
  -id 100002 \
  -mp3 "song.mp3" \
  -lrc "song.lrc" \
  -title "My Song" \
  -artist "My Artist" \
  -lang en \
  -genre Pop \
  -bpm 120
```

Other subcommands:

- `convert-audio` — Convert an audio file (+ optional `.lrc`) to a `UJK0` `.bin` (or raw ADTS with `-raw`).
- `pack-ujk` — Wrap an existing raw AAC ADTS file + `.lrc` into a `UJK0` container.
- `convert-lrc` — Convert an `.lrc` file to a standalone lyrics `.bin`.
- `index` — Batch-convert and index a folder of `.mp3` / `.lrc` pairs.

Set `WKU_LYRIC_FONT` to override the font used to rasterize lyric glyphs (defaults to `C:\Windows\Fonts\YuGothB.ttc` on Windows).

### Japanese LRC Romanization (optional)

To romanize Japanese `.lrc` files into Hepburn romaji while preserving timestamps (`pip install pykakasi`):

```bash
python tools/romanize_lrc.py input_ja.lrc output_romaji.lrc
```

## Cemu Setup

See [`cemu/README_CEMU.md`](cemu/README_CEMU.md) and [`CHANGES.md`](CHANGES.md) for full details:

1. **Graphic Pack**: Copy [`cemu/graphicPacks/WiiKaraokeU_AXVoiceProtectFix`](cemu/graphicPacks/WiiKaraokeU_AXVoiceProtectFix) into Cemu's `graphicPacks/` folder and enable it to prevent the white screen after setup.
2. **Hosts Redirect**: Map `127.0.0.1 ssl.wahp.wah.wup.app.nintendo.net` (see [`cemu/hosts_wku.txt`](cemu/hosts_wku.txt)).
3. **TLS Trust**: Sign `certs/wku-local.crt` with your own CA and replace Cemu's `sys/scerts/CACERT_NINTENDO_CLASS2_CA_G3.der` with your CA certificate in DER format (keep a backup of the original).

## Building & Testing

```bash
go test ./...
go build -o build/server ./cmd/server
go build -o build/wku-tool ./cmd/wku-tool
```

## Game Constants & Reverse Engineering Notes

| Parameter | Value |
| --- | --- |
| Title ID (EUR) | `0005000010149600` |
| NEX Access Key | `dfc5a4ac` |
| Game Server ID | `10100d01` |
| NEX Version | `3.4.0` (`PN_WKU_LEGACY_SIGNATURE=0`) |
| WAHP Host | `ssl.wahp.wah.wup.app.nintendo.net` |

Reverse-engineering notes for the `JOY-U2` lyric format are documented in [`docs/JOYU2.md`](docs/JOYU2.md).

## Copyright & License

Copyright © 2026 **Atmo**.

Licensed under the **GNU Affero General Public License v3.0 (AGPL-3.0)** — see [`LICENSE`](LICENSE) and [`NOTICE`](NOTICE).  
If you run a modified version of this server publicly, you must make its source code available under the AGPL-3.0.

Not affiliated with Nintendo, JOYSOUND, or XING Inc. No proprietary game code, keys, audio, or lyrics are included.
