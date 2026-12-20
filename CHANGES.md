# Correctifs (déc. 2026) — testé de bout en bout sur Cemu

Avec ces correctifs, on va du menu au morceau joué : audio, paroles qui défilent et se colorent, Mii animés.
Tout a été vérifié sur Cemu ; c'est à confirmer sur console.

## 1. NEX réécrit sur nex-go v2 (`internal/nexv2`)
- L'ancien `internal/nex` (v1) est supprimé et remplacé par une base Pretendo v2 : nex-go 2.1.3,
  nex-protocols-common-go 2.4.0 (fork patché dans `third_party/`) et nex-protocols-go 2.2.1.
- Config tirée de l'app.rpx :
  - clé d'accès `dfc5a4ac`, ID serveur de jeu `10100d01`, NEX 3.4.0 ;
  - protocoles : Ranking, Utility (AcquireNexUniqueId) et SecureConnection.
  - Pas de ServiceItem : les tickets passent par WAHP.
- **`PN_WKU_LEGACY_SIGNATURE=0` est obligatoire.** Avec 1, le CONNECT est retransmis à l'infini, puis le jeu coupe
  le réseau et reste bloqué sur l'écran « The first singer is… ».
- Les variables `PN_WKU_*` sont maintenant lues après le chargement du `.env`. Avant, elles étaient lues dans un
  `init()` Go, avant le chargement du `.env`, donc ignorées.
- **`Ranking::GetStats` est ajouté.** Le jeu l'appelle avant chaque morceau ; sans lui, chargement infini.
  Pour l'instant, il renvoie 0 pour toutes les stats.
- Tokens : soit `PN_WKU_LOCAL_MODE=1` (pas de validation), soit la clé AES et le secret du serveur de comptes
  qui émet le nex_token pour `10100d01` (voir `.env.example`).

## 2. Audio TPSA (crash Cemu au lancement d'un morceau)
L'ancien TPSA posait plusieurs problèmes : 1 seul flux, blocs big-endian de 4096 octets, débit et canaux à 0,
48 kHz en `FF F1`. Il est réécrit selon le guide FESTA (`buildTPSAChunk`) :
- en-tête BE `TPSA`, 3 flux (musique + 2 silencieux), 8 mots par flux ;
- blocs LE `{taille ≤ 0x800, n° de bloc, offset, id du flux}` en round-robin ;
- AAC **MPEG-2 ADTS (`FF F9`)**, LC, 44,1 kHz stéréo, chaque trame < 640 octets.

ffmpeg essaie d'abord `aac_mf` (Windows MediaFoundation, 128k), car l'encodeur `aac` natif sort des trames trop
grosses.

## 3. Paroles : générateur JOY-U2 + glyphes (`internal/media/joyu2.go`)
`build-track -lrc fichier.lrc` produit maintenant les vraies paroles affichées :
- trois mises en page (TV, GamePad, grand affichage), avec les lignes alternées sur 2 rangées ;
- les glyphes sont pré-rendus en 4 bits avec Yu Gothic Bold : remplissage, contour et transparent ;
  changer de police avec `WKU_LYRIC_FONT` ;
- les événements : titre retiré, affichage/effacement des lignes en FIFO, et balayage de couleur à la bonne vitesse.

Ce qui a été trouvé dans l'app.rpx :
- **X d'une ligne :** le jeu soustrait lui-même un centre d'écran (360 pour la TV, sinon le texte part à droite).
- **Couleurs :** palette en RGB555 ; ordre des cases = remplissage avant, remplissage après, contour avant,
  contour après.
- **Section info :** drapeaux = 33, comme les chansons d'origine.
- **BPM au `u16` de l'offset 32 de la section info.** Le jeu fait vitesse d'anim × BPM / 120 :
  **un BPM à 0 laisse les Mii en T-pose.** Il est fixé à 120 pour l'instant.

Les détails du format sont dans `docs/JOYU2.md`.

`tools/romanize_lrc.py` transforme un `.lrc` japonais en romaji, en gardant les timings (`pip install pykakasi`).

## 4. Cemu
- **`cemu/graphicPacks/WiiKaraokeU_AXVoiceProtectFix` :** dans Cemu, `AXVoiceIsProtected` répond « protégé » pour
  une voix libre, et le jeu reste sur un écran blanc après le setup. Le pack force la réponse à 0.
- **WAHP en HTTPS (TLS 1.2, RSA AES256-SHA) :** Cemu doit faire confiance au certificat du serveur. Il faut créer
  sa propre CA, signer `certs/wku-local.crt` avec, et remplacer
  `Cemu/.../sys/scerts/CACERT_NINTENDO_CLASS2_CA_G3.der` par la CA en DER (garde une copie de l'original).
- **Hosts :** `127.0.0.1 ssl.wahp.wah.wup.app.nintendo.net`.

## Exemple
```
go run ./cmd/wku-tool build-track -id 100003 -mp3 "chanson.wav" -lrc "chanson.lrc" -title "..." -artist "..." -lang ja -genre Anime
```
Aucun fichier audio ni aucune parole n'est inclus : chacun ajoute ses propres chansons.
