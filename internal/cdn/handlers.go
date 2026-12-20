// Copyright (c) 2026 Atmo
// SPDX-License-Identifier: AGPL-3.0-or-later

package cdn

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"io"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"wii-karaoke-u-nex/internal/config"
	"wii-karaoke-u-nex/internal/db"
	"wii-karaoke-u-nex/internal/media"
)

type songDTO struct {
	db.Song
	AudioURL  string `json:"audio_url"`
	LyricsURL string `json:"lyrics_url"`
}

type handlers struct {
	cfg  *config.Config
	repo *db.Repository
}

func (h *handlers) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// oauthAccessToken serves a local nn::act-compatible OAuth20 XML response so the console
// does not depend on Pretendo's account server for local private server sessions.
func (h *handlers) oauthAccessToken(w http.ResponseWriter, r *http.Request) {
	log.Printf("[Account] Local OAuth20 token issued for %s", r.RemoteAddr)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<OAuth20>
  <access_token>
    <token>local-wku-oauth-access-token</token>
    <refresh_token>local-wku-oauth-refresh-token</refresh_token>
    <expires_in>3600</expires_in>
  </access_token>
</OAuth20>`))
}

// peopleProfile serves a local nn::act-compatible <person> XML profile.
func (h *handlers) peopleProfile(w http.ResponseWriter, r *http.Request) {
	log.Printf("[Account] Local profile served for %s", r.RemoteAddr)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<person>
  <pid>1000000001</pid>
  <user_id>wku_player</user_id>
  <account_id>wku_player</account_id>
  <country>FR</country>
  <language>fr</language>
  <tz_name>Europe/Paris</tz_name>
  <utc_offset>3600</utc_offset>
  <gender>M</gender>
  <birth_date>1995-01-01</birth_date>
  <email>
    <address>player@local.wku</address>
    <reachable>true</reachable>
    <validated>true</validated>
  </email>
  <parental_control_flag>0</parental_control_flag>
  <marketing_flag>N</marketing_flag>
  <off_device_flag>N</off_device_flag>
</person>`))
}

// serviceToken serves a local nn::act-compatible <service_token> XML response.
func (h *handlers) serviceToken(w http.ResponseWriter, r *http.Request) {
	log.Printf("[Account] Local service_token issued (client_id=%s) for %s",
		r.URL.Query().Get("client_id"), r.RemoteAddr)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<service_token>
  <token>local-wku-service-token</token>
</service_token>`))
}

// olvEndpoint serves a local nn_olv / Miiverse discovery endpoint response.
func (h *handlers) olvEndpoint(w http.ResponseWriter, r *http.Request) {
	log.Printf("[OLV] Discovery %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery)
	host := h.cfg.NEXSecurePublicHost
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<result>
  <has_error>0</has_error>
  <version>1</version>
  <endpoint>
    <host>` + host + `</host>
    <api_host>` + host + `</api_host>
    <portal_host>` + host + `</portal_host>
    <n3ds_host>` + host + `</n3ds_host>
  </endpoint>
</result>`))
}

// olvFallback serves an empty valid <result> XML for any OLV community/post API requests.
func (h *handlers) olvFallback(w http.ResponseWriter, r *http.Request) {
	log.Printf("[OLV] API %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusOK)

	reqName := "communities"
	bodyTag := "<communities></communities>"
	switch {
	case strings.Contains(r.URL.Path, "/posts"):
		reqName = "posts"
		bodyTag = `<posts>
    <post>
      <id>1</id>
      <community_id>0</community_id>
      <body>Bienvenue sur Wii Karaoke U NEX!</body>
      <created_at>2026-12-14 12:00:00</created_at>
      <feeling_id>0</feeling_id>
      <is_autopost>0</is_autopost>
      <is_community_private_autopost>0</is_community_private_autopost>
      <is_spoiler>0</is_spoiler>
      <is_app_jumpable>0</is_app_jumpable>
      <empathy_count>0</empathy_count>
      <language_id>2</language_id>
      <pid>1000000001</pid>
      <screen_name>Player</screen_name>
      <country_id>77</country_id>
      <region_id>4</region_id>
      <platform_id>1</platform_id>
    </post>
  </posts>`
	case strings.Contains(r.URL.Path, "/topics"):
		reqName = "topics"
		bodyTag = "<topics></topics>"
	}

	_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<result>
  <version>1</version>
  <has_error>0</has_error>
  <request_name>` + reqName + `</request_name>
  <expire>2100-01-01 10:00:00</expire>
  ` + bodyTag + `
</result>`))
}

// nexToken serves a local Pretendo-compatible /provider/nex_token/@me response.
func (h *handlers) nexToken(w http.ResponseWriter, r *http.Request) {
	log.Printf("[Account] Local nex_token issued: %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery)

	if !strings.Contains(r.Header.Get("Accept"), "json") {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<nex_token>
  <host>` + h.cfg.NEXSecurePublicHost + `</host>
  <port>40000</port>
  <token>local-wku-dev-token</token>
  <nex_password>` + h.cfg.NEXKerberosPassword + `</nex_password>
  <pid>1000000001</pid>
</nex_token>`))
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"token":    "local-wku-dev-token",
		"password": h.cfg.NEXKerberosPassword,
		"host":     h.cfg.NEXSecurePublicHost,
		"port":     40000,
		"pid":      1000000001,
	})
}

func (h *handlers) proxyToPretendo(w http.ResponseWriter, r *http.Request) {
	target, err := url.Parse(h.cfg.PretendoAccountURL)
	if err != nil {
		http.Error(w, "invalid pretendo url", http.StatusBadGateway)
		return
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	origDirector := proxy.Director
	proxy.Director = func(req *http.Request) {
		origDirector(req)
		req.Host = target.Host
	}
	proxy.ModifyResponse = func(resp *http.Response) error {
		log.Printf("[Pretendo-Proxy] %s %s -> %d", r.Method, r.URL.Path, resp.StatusCode)
		return nil
	}
	proxy.ErrorHandler = func(rw http.ResponseWriter, req *http.Request, err error) {
		log.Printf("[Pretendo-Proxy] ERROR %s %s: %v", req.Method, req.URL.Path, err)
		http.Error(rw, err.Error(), http.StatusBadGateway)
	}
	proxy.ServeHTTP(w, r)
}

// orchestraControl handles requests to /control_Orchestra300_EU.php
// (originally hosted at https://ssl.wahp.wah.wup.app.nintendo.net/control_Orchestra300_EU.php).
// All query/form parameters are Base64-encoded by the game client, and responses are raw binary.
func (h *handlers) orchestraControl(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 64*1024))
	_ = r.Body.Close()

	allVals := url.Values{}
	for k, v := range r.URL.Query() {
		allVals[k] = v
	}
	if len(body) > 0 {
		if formVals, err := url.ParseQuery(string(body)); err == nil {
			for k, v := range formVals {
				allVals[k] = v
			}
		}
	}

	decoded := make(map[string]string)
	for k, vals := range allVals {
		if len(vals) == 0 {
			continue
		}
		if b, err := base64.StdEncoding.DecodeString(vals[0]); err == nil {
			decoded[k] = string(b)
		} else {
			decoded[k] = vals[0]
		}
	}

	cmdType := decoded["type"]
	log.Printf("[WAHP] cmd=%s params=%v", cmdType, decoded)
	if cmdType == "" {
		log.Printf("[WAHP] empty request: method=%s body=%d bytes ctype=%q clen=%d headers=%v", r.Method, len(body), r.Header.Get("Content-Type"), r.ContentLength, r.Header)
	}

	w.Header().Set("Content-Type", "application/octet-stream")
	nowStr := time.Now().UTC().Format("20060102150405")
	farFutureStr := "20991231235959"
	baseURL := strings.TrimRight(h.cfg.CDNBaseURL, "/")

	switch cmdType {
	case "SA0001":
		// cGameSendTokenRecvData::Parse (sub_213E0FC) + sub_2117C0C:
		//   byte[0]=0x00 (OK), byte[1]=0x01 (token valid)
		//   str1 = expire_time ("20991231235959"), str2 = current_time ("YYYYMMDDHHMMSS")
		var out bytes.Buffer
		out.Write([]byte{0x00, 0x01})
		out.Write(wahpEncodeString(farFutureStr))
		out.Write(wahpEncodeString(nowStr))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(out.Bytes())

	case "BA0001":
		// cGameGetServicePeriodRecvData::Parse (sub_213EEE4):
		//   byte[0]=0x00, byte[1]=0x01, byte[2]=0x01 (active pass)
		//   str1 = start_time, str2 = end_time, byte = 0x01
		var out bytes.Buffer
		out.Write([]byte{0x00, 0x01, 0x01})
		out.Write(wahpEncodeString("20260101000000"))
		out.Write(wahpEncodeString(farFutureStr))
		out.WriteByte(0x01)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(out.Bytes())

	case "NI0002":
		// UrgentInfo (sub_213E26C / sub_213E3E0):
		//   byte[0]=0x00, byte[1]=0x01, byte[2]=0x00 (no urgent info)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte{0x00, 0x01, 0x00})

	case "GL0001":
		// GetDBPatchList (sub_213E558):
		//   byte[0]=0x00, byte[1]=0x01, uint16 BE count = 0
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte{0x00, 0x01, 0x00, 0x00})

	case "GD0001":
		// GetDBURL (sub_213E758 -> sub_221B170 big-endian DB):
		//   byte[0]=0x00, byte[1]=0x01, str(dbid), uint32 BE size, str(url)
		size, dbID := h.ensureSongDBAsset(r.Context())
		var out bytes.Buffer
		out.Write([]byte{0x00, 0x01})
		out.Write(wahpEncodeString(fmt.Sprintf("%010d", dbID)))
		_ = binary.Write(&out, binary.BigEndian, uint32(size))
		out.Write(wahpEncodeString(baseURL + "/assets/songdb.bin"))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(out.Bytes())

	case "FE0001":
		// GetFeatureURL (sub_213F098):
		//   byte[0]=0x00, byte[1]=0x01, str(featureID), uint32 BE size, str(url)
		size := h.ensureSignedAsset("feature.bin", "", 0)
		var out bytes.Buffer
		out.Write([]byte{0x00, 0x01})
		out.Write(wahpEncodeString("2026121312"))
		_ = binary.Write(&out, binary.BigEndian, uint32(size))
		out.Write(wahpEncodeString(baseURL + "/assets/feature.bin"))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(out.Bytes())

	case "MA0001":
		// GetMagazineURL (sub_213F228):
		//   byte[0]=0x00, byte[1]=0x01, str(magazineID), uint32 BE size, str(url)
		size := h.ensureSignedAsset("magazine.bin", "", 0)
		var out bytes.Buffer
		out.Write([]byte{0x00, 0x01})
		out.Write(wahpEncodeString("2026121312"))
		_ = binary.Write(&out, binary.BigEndian, uint32(size))
		out.Write(wahpEncodeString(baseURL + "/assets/magazine.bin"))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(out.Bytes())

	case "GF0001":
		// GetFirstLineDBURL (sub_213EADC -> sub_21336E0 XOR 0x10113268 -> sub_221B170 big-endian DB + 102400-byte trailer):
		//   byte[0]=0x00, byte[1]=0x01, uint32 BE size, str(url)
		size := h.ensureFirstLineDBAsset(r.Context())
		var out bytes.Buffer
		out.Write([]byte{0x00, 0x01})
		_ = binary.Write(&out, binary.BigEndian, uint32(size))
		out.Write(wahpEncodeString(baseURL + "/assets/firstlinedb.bin"))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(out.Bytes())

	case "MD0001":
		// GetMovieDBURL (sub_213EADC):
		//   byte[0]=0x00, byte[1]=0x01, uint32 BE size, str(url)
		size := h.ensureSignedAsset("moviedb.bin", "", 0)
		var out bytes.Buffer
		out.Write([]byte{0x00, 0x01})
		_ = binary.Write(&out, binary.BigEndian, uint32(size))
		out.Write(wahpEncodeString(baseURL + "/assets/moviedb.bin"))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(out.Bytes())

	case "SD0001":
		// GetMusicURL (sub_213EADC):
		//   byte[0]=0x00, byte[1]=0x01, uint32 BE size, str(url)
		sid := decoded["sid"]
		if sid == "" {
			sid = "100002"
		}
		rel := "audio/" + strings.TrimLeft(sid, "0") + ".bin"
		size := h.assetSize(rel)
		urlStr := baseURL + "/assets/" + rel
		log.Printf("[WAHP] SD0001 sid=%s rel=%s size=%d url=%s", sid, rel, size, urlStr)
		var out bytes.Buffer
		out.Write([]byte{0x00, 0x01})
		_ = binary.Write(&out, binary.BigEndian, uint32(size))
		out.Write(wahpEncodeString(urlStr))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(out.Bytes())

	case "WO0001":
		// GetLyrics (sub_213EADC):
		//   byte[0]=0x00, byte[1]=0x01, uint32 BE size, str(url)
		sid := decoded["sid"]
		if sid == "" {
			sid = "100002"
		}
		rel := "lyrics/" + strings.TrimLeft(sid, "0") + ".bin"
		size := h.assetSize(rel)
		var out bytes.Buffer
		out.Write([]byte{0x00, 0x01})
		_ = binary.Write(&out, binary.BigEndian, uint32(size))
		out.Write(wahpEncodeString(baseURL + "/assets/" + rel))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(out.Bytes())

	default:
		// Binary OK stub (e.g. LG0002..LG0005 SendLog)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte{0x00, 0x01})
	}
}

func (h *handlers) assetSize(rel string) int64 {
	p := filepath.Join(h.cfg.AssetsDir, rel)
	if st, err := os.Stat(p); err == nil {
		return st.Size()
	}
	return 0
}

func (h *handlers) loadCatalogSongs(ctx context.Context) []media.CatalogSong {
	if h.repo == nil {
		return media.DefaultCatalogSongs()
	}
	dbSongs, err := h.repo.ListSongs(ctx, "", "", 500, 0)
	if err != nil || len(dbSongs) == 0 {
		return media.DefaultCatalogSongs()
	}

	var playable []media.CatalogSong
	var all []media.CatalogSong
	for _, s := range dbSongs {
		if s.SongID <= 0 {
			continue
		}
		cs := media.CatalogSong{
			SongID:      uint32(s.SongID),
			Title:       s.Title,
			Artist:      s.Artist,
			Language:    s.Language,
			Genre:       s.Genre,
			DurationSec: s.DurationSec,
		}
		if len(s.Metadata) > 0 {
			var meta struct {
				Year      uint32 `json:"year"`
				FirstLine string `json:"first_line"`
			}
			if err := json.Unmarshal(s.Metadata, &meta); err == nil {
				cs.Year = meta.Year
				cs.FirstLine = meta.FirstLine
			}
		}
		all = append(all, cs)

		idStr := strings.TrimLeft(strconv.FormatInt(s.SongID, 10), "0")
		if fileExists(filepath.Join(h.cfg.AssetsDir, "audio", idStr+".bin")) {
			playable = append(playable, cs)
		}
	}
	if len(playable) > 0 {
		return playable
	}
	if len(all) > 0 {
		return all
	}
	return media.DefaultCatalogSongs()
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir() && st.Size() > 0
}

func (h *handlers) optionalKeyPath(xorKeyFile string) string {
	if xorKeyFile == "" {
		return ""
	}
	p := filepath.Join(h.cfg.AssetsDir, xorKeyFile)
	if fileExists(p) {
		return p
	}
	return ""
}

func writeIfChanged(dstPath string, data []byte) error {
	if existing, err := os.ReadFile(dstPath); err == nil && bytes.Equal(existing, data) {
		return nil
	}
	_ = os.MkdirAll(filepath.Dir(dstPath), 0o755)
	tmp := dstPath + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, dstPath); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// ensureSongDBAsset builds the 69-section JOYSOUND big-endian song DB matching wiiudb.dat,
// updates assets/songdb.bin if changed, and returns (size, dbID).
func (h *handlers) ensureSongDBAsset(ctx context.Context) (int64, uint32) {
	songs := h.loadCatalogSongs(ctx)
	data, dbID, err := media.BuildSongDB(songs, h.optionalKeyPath("songdb_xorkey.bin"))
	if err != nil {
		log.Printf("[WAHP] Failed to build songdb.bin: %v", err)
		return 0, 2026121420
	}
	p := filepath.Join(h.cfg.AssetsDir, "songdb.bin")
	if err := writeIfChanged(p, data); err != nil {
		log.Printf("[WAHP] Failed to write songdb.bin: %v", err)
		return 0, dbID
	}
	return int64(len(data)), dbID
}

// ensureFirstLineDBAsset builds the 2-section JOYSOUND big-endian first-line DB matching song_begin_db.dat,
// updates assets/firstlinedb.bin if changed, and returns its byte size.
func (h *handlers) ensureFirstLineDBAsset(ctx context.Context) int64 {
	songs := h.loadCatalogSongs(ctx)
	data, err := media.BuildFirstLineDB(songs, h.optionalKeyPath("firstlinedb_xorkey.bin"), 102400)
	if err != nil {
		log.Printf("[WAHP] Failed to build firstlinedb.bin: %v", err)
		return 0
	}
	p := filepath.Join(h.cfg.AssetsDir, "firstlinedb.bin")
	if err := writeIfChanged(p, data); err != nil {
		log.Printf("[WAHP] Failed to write firstlinedb.bin: %v", err)
		return 0
	}
	return int64(len(data))
}

// ensureSignedAsset builds a valid JOYSOUND archive (sub_220F250: 12-byte header + 44-byte CRC32-sorted entries)
// with the 32-byte little-endian CRC32 footer checked by sub_210E2A0, optional trailing padding
// (102400 bytes for firstlinedb.bin), and optional 1024-byte XOR with the specified key file (sub_21E6324).
func (h *handlers) ensureSignedAsset(rel string, xorKeyFile string, trailerBytes int) int64 {
	p := filepath.Join(h.cfg.AssetsDir, rel)
	minSize := int64(256 + trailerBytes)
	if st, err := os.Stat(p); err == nil && st.Size() >= minSize {
		return st.Size()
	}
	_ = os.MkdirAll(filepath.Dir(p), 0o755)

	payload := buildJoysoundArchive(map[string][]byte{
		"songlist.tsv":    []byte("100002\tFruit de la passion\tFrancky Vincent\t0\t0\t0\t0\t0\t0\t0\t0\t0\r\n"),
		"artistlist.tsv":  []byte("1\tFrancky Vincent\t0\t0\r\n"),
		"albumlist.tsv":   []byte("1\tBest Of\t0\t0\r\n"),
		"freeword.tsv":    []byte("100002\tFruit de la passion\tFrancky Vincent\r\n"),
		"version.csv":     []byte("300\r\n"),
		"config.csv":      []byte("1,0,0,0\r\n"),
		"info.csv":        []byte("1,Wii Karaoke U Private Server\r\n"),
		"ranking.csv":     []byte("1,100002,Fruit de la passion,Francky Vincent\r\n"),
		"recommend.csv":   []byte("1,100002\r\n"),
		"locale.csv":      []byte("country,lang,id\r\nFR,fr,2\r\n"),
		"alllist.csv":     []byte("100002,Fruit de la passion,Francky Vincent\r\n"),
		"alllistfull.csv": []byte("100002,Fruit de la passion,Francky Vincent\r\n"),
	})

	crc := crc32.ChecksumIEEE(payload)
	buf := make([]byte, len(payload)+32+trailerBytes)
	copy(buf, payload)
	binary.LittleEndian.PutUint32(buf[len(payload):len(payload)+4], crc)

	if xorKeyFile != "" {
		keyPath := filepath.Join(h.cfg.AssetsDir, xorKeyFile)
		if key, err := os.ReadFile(keyPath); err == nil && len(key) >= 1024 {
			limit := len(buf)
			if limit > 1024 {
				limit = 1024
			}
			for i := 0; i < limit; i++ {
				buf[i] ^= key[i]
			}
		}
	}

	_ = os.WriteFile(p, buf, 0o644)
	return int64(len(buf))
}

type archiveItem struct {
	name string
	crc  uint32
	data []byte
}

// buildJoysoundArchive packs files into the binary archive format parsed by sub_220F250:
//   Header (12 bytes): [uint32 LE version=1][uint32 LE count][uint32 LE data_start]
//   Entries (44 bytes each, sorted ascending by IEEE CRC32 of name):
//     [uint32 LE offset][uint32 LE size][uint32 LE name_crc32][32-byte null-padded name]
func buildJoysoundArchive(files map[string][]byte) []byte {
	items := make([]archiveItem, 0, len(files))
	for name, data := range files {
		items = append(items, archiveItem{
			name: name,
			crc:  crc32.ChecksumIEEE([]byte(name)),
			data: data,
		})
	}
	sort.Slice(items, func(i, j int) bool {
		return items[i].crc < items[j].crc
	})

	headerSize := 12
	tableSize := len(items) * 44
	dataOffset := headerSize + tableSize

	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.LittleEndian, uint32(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(len(items)))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(dataOffset))

	curOffset := uint32(dataOffset)
	for _, it := range items {
		_ = binary.Write(&buf, binary.LittleEndian, curOffset)
		_ = binary.Write(&buf, binary.LittleEndian, uint32(len(it.data)))
		_ = binary.Write(&buf, binary.LittleEndian, it.crc)
		var nameBuf [32]byte
		copy(nameBuf[:], it.name)
		buf.Write(nameBuf[:])
		curOffset += uint32(len(it.data))
	}

	for _, it := range items {
		buf.Write(it.data)
	}
	return buf.Bytes()
}

// wahpEncodeString encodes a string as URL-escaped Base64 terminated by CRLF,
// matching sub_213DDE0 (sub_213DD68 -> sub_2113A28 URL-decode -> sub_2113800 Base64-decode).
func wahpEncodeString(s string) []byte {
	b64 := base64.StdEncoding.EncodeToString([]byte(s))
	return []byte(url.QueryEscape(b64) + "\r\n")
}

func (h *handlers) catalog(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	lang := q.Get("lang")
	search := q.Get("q")
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))

	songs, err := h.repo.ListSongs(r.Context(), lang, search, limit, offset)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	out := make([]songDTO, 0, len(songs))
	base := strings.TrimRight(h.cfg.CDNBaseURL, "/")
	for _, s := range songs {
		out = append(out, songDTO{
			Song:      s,
			AudioURL:  base + "/assets/" + strings.TrimLeft(s.AudioPath, "/"),
			LyricsURL: base + "/assets/" + strings.TrimLeft(s.LyricsPath, "/"),
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"count": len(out),
		"songs": out,
	})
}

func (h *handlers) getSong(w http.ResponseWriter, r *http.Request) {
	idStr := strings.TrimPrefix(r.URL.Path, "/api/songs/")
	songID, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid song_id"})
		return
	}

	song, err := h.repo.GetSong(r.Context(), songID)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "song not found"})
		return
	}

	base := strings.TrimRight(h.cfg.CDNBaseURL, "/")
	writeJSON(w, http.StatusOK, songDTO{
		Song:      *song,
		AudioURL:  base + "/assets/" + strings.TrimLeft(song.AudioPath, "/"),
		LyricsURL: base + "/assets/" + strings.TrimLeft(song.LyricsPath, "/"),
	})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
