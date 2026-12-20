// Copyright (c) 2026 Atmo
// SPDX-License-Identifier: AGPL-3.0-or-later

package media

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
)

const (
	dbMagicV3      = uint32(0x03000000)
	dbTimestamp14  = "20261214200000"
	defaultTieupID = uint32(30000001)
)

var (
	rankLanguages = []string{"en", "fr", "de", "it", "es", "nl", "pt", "ru"}
	alpha50Keys   = []string{
		"0", "1", "2", "3", "4", "5", "6", "7", "8", "9",
		"A", "B", "C", "D", "E", "F", "G", "H", "I", "J",
		"K", "L", "M", "N", "Ñ", "O", "P", "Q", "R", "S",
		"T", "U", "V", "W", "X", "Y", "Z",
	}
	alpha1406Keys = build1406Keys()
)

// CatalogSong describes a single song entry exported into songdb.bin and firstlinedb.bin.
type CatalogSong struct {
	SongID      uint32
	Title       string
	Artist      string
	Language    string
	Genre       string
	Year        uint32
	FirstLine   string
	DurationSec int
}

// DefaultCatalogSongs returns the built-in fallback song list used when the database catalog is empty.
func DefaultCatalogSongs() []CatalogSong {
	return []CatalogSong{
		{
			SongID:      100002,
			Title:       "Fruit de la passion",
			Artist:      "Francky Vincent",
			Language:    "fr",
			Genre:       "Pop",
			Year:        1991,
			FirstLine:   "Moi j'ai envie de toi",
			DurationSec: 238,
		},
	}
}

// DBSection describes one indexed binary section in a JOYSOUND big-endian DB container.
type DBSection struct {
	Name    string
	CRC     uint32 // Optional explicit CRC32 override when Name is unknown.
	Type    uint32 // Section type written to container header (defaults to 1).
	Payload []byte
}

func (s DBSection) effectiveCRC() uint32 {
	if s.CRC != 0 {
		return s.CRC
	}
	return crc32.ChecksumIEEE([]byte(s.Name))
}

func build1406Keys() []string {
	keys := make([]string, 0, len(alpha50Keys)*(len(alpha50Keys)+1))
	for _, c1 := range alpha50Keys {
		keys = append(keys, c1)
		for _, c2 := range alpha50Keys {
			keys = append(keys, c1+c2)
		}
	}
	return keys
}

// buildDBSection builds one 16-byte-aligned JOYSOUND type=1 table section matching wiiudb.dat.
// Header (80 bytes):
//   +0..+4:   chunk_count = 1 (uint32 BE)
//   +4..+44:  max field lengths (uint16 BE per column; 4 for uint32, buffer cap for strings)
//   +44:      record_size = len(cols) * 4
//   +45..+64: column types (1=string pool offset relative to +80, 3=uint32, 4=uint32 timestamp)
//   +64..+68: chunk0 row_count (uint32 BE)
//   +68..+72: chunk0 chunk_size (uint32 BE, 16-byte aligned)
func buildDBSection(cols []uint8, lens []uint16, rows [][]any) ([]byte, error) {
	if len(cols) == 0 || len(cols) > 19 || len(cols) != len(lens) {
		return nil, fmt.Errorf("invalid column definition: cols=%d lens=%d", len(cols), len(lens))
	}

	recSize := len(cols) * 4
	recBytes := make([]byte, len(rows)*recSize)
	var strPool bytes.Buffer
	strOffsets := make(map[string]uint32)
	poolBase := uint32(len(recBytes))

	for r, row := range rows {
		if len(row) != len(cols) {
			return nil, fmt.Errorf("row %d length %d != cols %d", r, len(row), len(cols))
		}
		for c, ct := range cols {
			off := r*recSize + c*4
			switch ct {
			case 1:
				s, _ := row[c].(string)
				s = truncateUTF8Bytes(s, int(lens[c])-1)
				relOff, ok := strOffsets[s]
				if !ok {
					relOff = poolBase + uint32(strPool.Len())
					strOffsets[s] = relOff
					strPool.WriteString(s)
					strPool.WriteByte(0)
				}
				binary.BigEndian.PutUint32(recBytes[off:off+4], relOff)
			case 3, 4:
				val, err := toUint32(row[c])
				if err != nil {
					return nil, fmt.Errorf("row %d col %d: %w", r, c, err)
				}
				binary.BigEndian.PutUint32(recBytes[off:off+4], val)
			default:
				return nil, fmt.Errorf("unsupported column type %d", ct)
			}
		}
	}

	rawChunkLen := len(recBytes) + strPool.Len()
	chunkSize := (rawChunkLen + 15) &^ 0xF
	if chunkSize == 0 {
		chunkSize = 16
	}

	sec := make([]byte, 80+chunkSize)
	binary.BigEndian.PutUint32(sec[0:4], 1)
	for c, l := range lens {
		binary.BigEndian.PutUint16(sec[4+2*c:6+2*c], l)
	}
	sec[44] = uint8(recSize)
	for c, ct := range cols {
		sec[45+c] = ct
	}
	binary.BigEndian.PutUint32(sec[64:68], uint32(len(rows)))
	binary.BigEndian.PutUint32(sec[68:72], uint32(chunkSize))

	copy(sec[80:], recBytes)
	copy(sec[80+len(recBytes):], strPool.Bytes())
	return sec, nil
}

func mustSection(cols []uint8, lens []uint16, rows [][]any) ([]byte, error) {
	return buildDBSection(cols, lens, rows)
}

func toUint32(v any) (uint32, error) {
	switch x := v.(type) {
	case uint32:
		return x, nil
	case int:
		return uint32(x), nil
	case int64:
		return uint32(x), nil
	case uint16:
		return uint32(x), nil
	case uint8:
		return uint32(x), nil
	default:
		return 0, fmt.Errorf("expected integer, got %T", v)
	}
}

func truncateUTF8Bytes(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	cut := 0
	for i := range s {
		if i > maxBytes {
			break
		}
		cut = i
	}
	return s[:cut]
}

// ComputeDBID derives a deterministic 10-digit DBID (>= 2000000000) from payload bytes
// so clients automatically re-download only when database contents change.
func ComputeDBID(data []byte) uint32 {
	sum := sha256.Sum256(data)
	v := binary.BigEndian.Uint32(sum[:4])
	return 2000000000 + (v % 99999999)
}

// BuildJoysoundBigEndianDB packs sections into a CRC32-signed, optionally XOR-encrypted container.
func BuildJoysoundBigEndianDB(dbID uint32, timestamp14 string, sections []DBSection, xorKeyPath string, trailerBytes int) ([]byte, error) {
	if len(sections) == 0 {
		return nil, fmt.Errorf("at least one DB section is required")
	}
	n := len(sections)
	dataStart := (12*n + 27) &^ 0xF

	var body bytes.Buffer
	body.Grow(dataStart + 4096)
	_ = binary.Write(&body, binary.BigEndian, dbMagicV3)
	_ = binary.Write(&body, binary.BigEndian, dbID)
	_ = binary.Write(&body, binary.BigEndian, uint32(n))

	for _, sec := range sections {
		secType := sec.Type
		if secType == 0 {
			secType = 1
		}
		_ = binary.Write(&body, binary.BigEndian, uint32(len(sec.Payload)))
		_ = binary.Write(&body, binary.BigEndian, sec.effectiveCRC())
		_ = binary.Write(&body, binary.BigEndian, secType)
	}

	if pad := dataStart - body.Len(); pad > 0 {
		body.Write(make([]byte, pad))
	}
	for _, sec := range sections {
		body.Write(sec.Payload)
	}

	bodyBytes := body.Bytes()
	crc := crc32.ChecksumIEEE(bodyBytes)

	out := make([]byte, len(bodyBytes)+32+trailerBytes)
	copy(out, bodyBytes)
	binary.LittleEndian.PutUint32(out[len(bodyBytes):len(bodyBytes)+4], crc)
	ts := timestamp14
	if len(ts) > 14 {
		ts = ts[:14]
	}
	copy(out[len(bodyBytes)+4:len(bodyBytes)+18], ts)

	if xorKeyPath != "" {
		key, err := os.ReadFile(xorKeyPath)
		if err != nil {
			return nil, fmt.Errorf("read xor key %s: %w", xorKeyPath, err)
		}
		if len(key) < 1024 {
			return nil, fmt.Errorf("xor key %s too short: %d", xorKeyPath, len(key))
		}
		limit := len(out)
		if limit > 1024 {
			limit = 1024
		}
		for i := 0; i < limit; i++ {
			out[i] ^= key[i]
		}
	}

	return out, nil
}

type songEntry struct {
	song           CatalogSong
	singerID       uint32
	genreID        uint32
	year           uint32
	yearBucket     uint32
	titleUpper     string
	titleCompact   string
	artistUpper    string
	vocalChar      string
	titleSortIdx   uint32
	popRankIdx     uint32
	artistSongIdx  uint32
}

type singerEntry struct {
	id           uint32
	name         string
	upper        string
	genreID      uint32
	popRankIdx   uint32
	alphaSortIdx uint32
}

// BuildSongDB builds the full 69-section wiiudb/songdb.bin image and returns its bytes and DBID.
func BuildSongDB(songs []CatalogSong, xorKeyPath string) ([]byte, uint32, error) {
	if len(songs) == 0 {
		songs = DefaultCatalogSongs()
	}

	entries, singers := prepareCatalog(songs)
	sections, err := buildAllSongDBSections(entries, singers)
	if err != nil {
		return nil, 0, err
	}

	// Build once with placeholder DBID to compute deterministic content DBID, then stamp DBID.
	prelim, err := BuildJoysoundBigEndianDB(2026121420, dbTimestamp14, sections, "", 0)
	if err != nil {
		return nil, 0, err
	}
	dbID := ComputeDBID(prelim)
	finalBytes, err := BuildJoysoundBigEndianDB(dbID, dbTimestamp14, sections, xorKeyPath, 0)
	if err != nil {
		return nil, 0, err
	}
	return finalBytes, dbID, nil
}

// BuildFirstLineDB builds the 2-section song_begin_db/firstlinedb.bin image with optional 102400-byte trailer.
func BuildFirstLineDB(songs []CatalogSong, xorKeyPath string, trailerBytes int) ([]byte, error) {
	if len(songs) == 0 {
		songs = DefaultCatalogSongs()
	}

	beginRows := make([][]any, 0, len(songs))
	for _, s := range songs {
		fl := strings.TrimSpace(s.FirstLine)
		if fl == "" {
			fl = s.Title
		}
		if fl == "" {
			fl = "La la la..."
		}
		beginRows = append(beginRows, []any{s.SongID, fl})
	}

	sec0, err := mustSection([]uint8{3, 1}, []uint16{4, 384}, beginRows)
	if err != nil {
		return nil, fmt.Errorf("song_begin.bin: %w", err)
	}
	sec1, err := mustSection([]uint8{3}, []uint16{4}, [][]any{{uint32(1)}})
	if err != nil {
		return nil, fmt.Errorf("status section: %w", err)
	}

	sections := []DBSection{
		{Name: "song_begin.bin", Payload: sec0},
		{CRC: 0x62cc28fe, Payload: sec1},
	}

	prelim, err := BuildJoysoundBigEndianDB(2026121420, dbTimestamp14, sections, "", trailerBytes)
	if err != nil {
		return nil, err
	}
	dbID := ComputeDBID(prelim)
	return BuildJoysoundBigEndianDB(dbID, dbTimestamp14, sections, xorKeyPath, trailerBytes)
}

// WriteSongDBFile writes songdb.bin atomically to dstPath and returns its size and DBID.
func WriteSongDBFile(dstPath string, songs []CatalogSong, xorKeyPath string) (int64, uint32, error) {
	data, dbID, err := BuildSongDB(songs, xorKeyPath)
	if err != nil {
		return 0, 0, err
	}
	if err := writeAtomicFile(dstPath, data); err != nil {
		return 0, 0, err
	}
	return int64(len(data)), dbID, nil
}

// WriteFirstLineDBFile writes firstlinedb.bin atomically to dstPath and returns its byte size.
func WriteFirstLineDBFile(dstPath string, songs []CatalogSong, xorKeyPath string, trailerBytes int) (int64, error) {
	data, err := BuildFirstLineDB(songs, xorKeyPath, trailerBytes)
	if err != nil {
		return 0, err
	}
	if err := writeAtomicFile(dstPath, data); err != nil {
		return 0, err
	}
	return int64(len(data)), nil
}

func writeAtomicFile(dstPath string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return fmt.Errorf("mkdir %s: %w", filepath.Dir(dstPath), err)
	}
	tmp := dstPath + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, dstPath); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("rename %s: %w", dstPath, err)
	}
	return nil
}

func prepareCatalog(songs []CatalogSong) ([]songEntry, []singerEntry) {
	sorted := make([]CatalogSong, len(songs))
	copy(sorted, songs)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].SongID < sorted[j].SongID
	})

	artistNamesMap := make(map[string]struct{})
	for i := range sorted {
		if strings.TrimSpace(sorted[i].Title) == "" {
			sorted[i].Title = fmt.Sprintf("Song %d", sorted[i].SongID)
		}
		if strings.TrimSpace(sorted[i].Artist) == "" {
			sorted[i].Artist = "Unknown Artist"
		}
		artistNamesMap[sorted[i].Artist] = struct{}{}
	}

	artistList := make([]string, 0, len(artistNamesMap))
	for name := range artistNamesMap {
		artistList = append(artistList, name)
	}
	sort.Strings(artistList)

	singerByName := make(map[string]singerEntry, len(artistList))
	singers := make([]singerEntry, len(artistList))
	for i, name := range artistList {
		se := singerEntry{
			id:           uint32(500000101 + i*100),
			name:         name,
			upper:        normalizeUpper(name),
			genreID:      1013,
			popRankIdx:   uint32(i),
			alphaSortIdx: uint32(i),
		}
		singerByName[name] = se
		singers[i] = se
	}

	entries := make([]songEntry, len(sorted))
	for i, s := range sorted {
		se := singerByName[s.Artist]
		genreID := mapGenreID(s.Genre)
		if se.genreID == 1013 && genreID != 1013 {
			se.genreID = genreID
			singerByName[s.Artist] = se
		}
		year := s.Year
		if year == 0 {
			year = 2012
		}
		entries[i] = songEntry{
			song:         s,
			singerID:     se.id,
			genreID:      genreID,
			year:         year,
			yearBucket:   mapYearBucket(year),
			titleUpper:   normalizeUpper(s.Title),
			titleCompact: normalizeCompact(s.Title),
			artistUpper:  se.upper,
			vocalChar:    "N",
			popRankIdx:   uint32(i),
		}
	}

	// Sync updated genreID back into ordered singers slice.
	for i := range singers {
		singers[i] = singerByName[singers[i].name]
	}

	// Compute 0-based alphabetical sort indices matching contents_body[13] and contents_all[1..2].
	byTitle := make([]int, len(entries))
	byArtist := make([]int, len(entries))
	for i := range entries {
		byTitle[i] = i
		byArtist[i] = i
	}
	sort.Slice(byTitle, func(a, b int) bool {
		ia, ib := byTitle[a], byTitle[b]
		if entries[ia].titleUpper != entries[ib].titleUpper {
			return entries[ia].titleUpper < entries[ib].titleUpper
		}
		return entries[ia].song.SongID < entries[ib].song.SongID
	})
	for rank, idx := range byTitle {
		entries[idx].titleSortIdx = uint32(rank)
	}

	sort.Slice(byArtist, func(a, b int) bool {
		ia, ib := byArtist[a], byArtist[b]
		if entries[ia].artistUpper != entries[ib].artistUpper {
			return entries[ia].artistUpper < entries[ib].artistUpper
		}
		if entries[ia].titleUpper != entries[ib].titleUpper {
			return entries[ia].titleUpper < entries[ib].titleUpper
		}
		return entries[ia].song.SongID < entries[ib].song.SongID
	})
	for rank, idx := range byArtist {
		entries[idx].artistSongIdx = uint32(rank)
	}

	return entries, singers
}

func buildAllSongDBSections(entries []songEntry, singers []singerEntry) ([]DBSection, error) {
	sections := make([]DBSection, 0, 69)
	add := func(name string, crcOverride uint32, cols []uint8, lens []uint16, rows [][]any) error {
		payload, err := mustSection(cols, lens, rows)
		if err != nil {
			return fmt.Errorf("section %s (0x%08x): %w", name, crcOverride, err)
		}
		sections = append(sections, DBSection{Name: name, CRC: crcOverride, Type: 1, Payload: payload})
		return nil
	}

	// [00] contents_body.bin
	cbRows := make([][]any, 0, len(entries))
	for _, e := range entries {
		cbRows = append(cbRows, []any{
			e.song.SongID, e.song.Title, e.singerID, uint32(2), e.year,
			uint32(1), uint32(1), uint32(1), e.song.SongID, "",
			e.vocalChar, "0", uint32(0), e.titleSortIdx, e.popRankIdx,
		})
	}
	if err := add("contents_body.bin", 0,
		[]uint8{3, 1, 3, 3, 3, 3, 3, 3, 3, 1, 1, 1, 3, 3, 3},
		[]uint16{4, 384, 4, 4, 4, 4, 4, 4, 4, 384, 2, 4, 4, 4, 4}, cbRows); err != nil {
		return nil, err
	}

	// [01] contents_rank.bin
	// sub_2289724 queries rows 0..4 and sub_23C15B8 / sub_23FC390 query rows 0..99
	// without checking row_count, so keep at least 100 rows here.
	crRows := make([][]any, 0, len(entries))
	for _, e := range entries {
		crRows = append(crRows, []any{e.song.SongID, e.titleUpper, e.genreID})
	}
	crMainRows := make([][]any, 0, max(100, len(crRows)))
	for len(crMainRows) < 100 {
		crMainRows = append(crMainRows, crRows...)
	}
	if len(crMainRows) > 100 && len(crRows) < 100 {
		crMainRows = crMainRows[:100]
	} else if len(crRows) >= 100 {
		crMainRows = crRows
	}
	if err := add("contents_rank.bin", 0, []uint8{3, 1, 3}, []uint16{4, 256, 4}, crMainRows); err != nil {
		return nil, err
	}

	// [02] singer_body.bin
	sbRows := make([][]any, 0, len(singers))
	srUpperRows := make([][]any, 0, len(singers))
	srDispRows := make([][]any, 0, len(singers))
	s50Rows := make([][]any, 0, len(singers))
	sGenreRows := make([][]any, 0, len(singers))
	for _, s := range singers {
		sbRows = append(sbRows, []any{s.id, s.name, uint32(8), s.popRankIdx, s.alphaSortIdx})
		srUpperRows = append(srUpperRows, []any{s.id, s.upper})
		srDispRows = append(srDispRows, []any{s.id, s.name})
		s50Rows = append(s50Rows, []any{s.id, s.upper, uint32(8)})
		sGenreRows = append(sGenreRows, []any{s.id, s.genreID})
	}
	if err := add("singer_body.bin", 0, []uint8{3, 1, 3, 3, 3}, []uint16{4, 384, 4, 4, 4}, sbRows); err != nil {
		return nil, err
	}
	// [03] 0x3e51d372 (default singer_rank)
	if err := add("", 0x3e51d372, []uint8{3, 1}, []uint16{4, 256}, srUpperRows); err != nil {
		return nil, err
	}

	// [04] tieup_rank.bin
	tieupRankRows := [][]any{{defaultTieupID, uint32(0), "Wii Karaoke U NEX"}}
	if err := add("tieup_rank.bin", 0, []uint8{3, 3, 1}, []uint16{4, 4, 384}, tieupRankRows); err != nil {
		return nil, err
	}

	// [05] genre_list.bin (exact 21 EU French genres from wiiudb.dat)
	if err := add("genre_list.bin", 0, []uint8{3, 1, 1, 3, 3}, []uint16{4, 384, 2, 4, 4}, defaultEUGenres()); err != nil {
		return nil, err
	}

	// [06] genre_info.bin
	giRows := make([][]any, 0, len(entries))
	for _, e := range entries {
		giRows = append(giRows, []any{e.song.SongID, e.genreID, uint32(0)})
	}
	if err := add("genre_info.bin", 0, []uint8{3, 3, 3}, []uint16{4, 4, 4}, giRows); err != nil {
		return nil, err
	}

	// [07] ban_reasons.bin
	banRows := [][]any{
		{uint32(1), "Cette chanson est actuellement indisponible."},
		{uint32(2), "La période de disponibilité de cette chanson a expiré."},
	}
	if err := add("ban_reasons.bin", 0, []uint8{3, 1}, []uint16{4, 384}, banRows); err != nil {
		return nil, err
	}

	// [08] service_info.bin
	siRows := make([][]any, 0, len(entries))
	s50eRows := make([][]any, 0, len(entries))
	sCompactRows := make([][]any, 0, len(entries))
	caRows := make([][]any, 0, len(entries))
	yrRows := make([][]any, 0, len(entries))
	for i, e := range entries {
		siRows = append(siRows, []any{e.song.SongID, uint32(1379062800), uint32(0), uint32(0), uint32(3), uint32(0)})
		s50eRows = append(s50eRows, []any{e.song.SongID, e.titleUpper, uint32(2)})
		sCompactRows = append(sCompactRows, []any{e.song.SongID, e.titleCompact})
		caRows = append(caRows, []any{e.song.SongID, e.titleSortIdx, e.artistSongIdx, uint32(2)})
		yrRows = append(yrRows, []any{e.yearBucket, uint32(i + 1), e.song.SongID})
	}
	if err := add("service_info.bin", 0, []uint8{3, 4, 3, 3, 3, 3}, []uint16{4, 4, 4, 4, 4, 4}, siRows); err != nil {
		return nil, err
	}
	// [09] song_50_e.bin
	if err := add("song_50_e.bin", 0, []uint8{3, 1, 3}, []uint16{4, 256, 4}, s50eRows); err != nil {
		return nil, err
	}
	// [10] 0x15d7815f
	if err := add("", 0x15d7815f, []uint8{3, 1}, []uint16{4, 256}, sCompactRows); err != nil {
		return nil, err
	}
	// [11] singer_50_e.bin
	if err := add("singer_50_e.bin", 0, []uint8{3, 1, 3}, []uint16{4, 256, 4}, s50Rows); err != nil {
		return nil, err
	}
	// [12] 0x20b8b391
	if err := add("", 0x20b8b391, []uint8{3, 1}, []uint16{4, 256}, srDispRows); err != nil {
		return nil, err
	}
	// [13] song_added_list.bin
	if err := add("song_added_list.bin", 0, []uint8{4}, []uint16{4}, [][]any{{uint32(1700000000)}}); err != nil {
		return nil, err
	}
	// [14] 0x3d0c4f7d
	if err := add("", 0x3d0c4f7d, []uint8{3, 3}, []uint16{4, 4}, sGenreRows); err != nil {
		return nil, err
	}

	// [15] Recommend.bin (10 song IDs + trailing 0)
	recRow := make([]any, 11)
	for i := 0; i < 10; i++ {
		recRow[i] = entries[i%len(entries)].song.SongID
	}
	recRow[10] = uint32(0)
	if err := add("Recommend.bin", 0, []uint8{3, 3, 3, 3, 3, 3, 3, 3, 3, 3, 3}, []uint16{4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4}, [][]any{recRow}); err != nil {
		return nil, err
	}

	// [16..22] 37-row and 1406-row 50-on index count tables
	titleInit1, titlePrefix2 := countPrefixes(entries, func(e songEntry) string { return e.titleUpper })
	singerSongInit1, singerSongPrefix2 := countPrefixes(entries, func(e songEntry) string { return e.artistUpper })
	singerInit1 := countSingerInitials(singers)

	if err := add("", 0x88683fc2, []uint8{1, 3}, []uint16{32, 4}, makeCountRows(alpha50Keys, titleInit1)); err != nil {
		return nil, err
	}
	if err := add("singer_50_count.bin", 0, []uint8{1, 3}, []uint16{32, 4}, makeCountRows(alpha50Keys, singerInit1)); err != nil {
		return nil, err
	}
	if err := add("tieup_50_count.bin", 0, []uint8{1, 3}, []uint16{32, 4}, makeCountRows(alpha50Keys, nil)); err != nil {
		return nil, err
	}
	if err := add("tieup_50_number.bin", 0, []uint8{3, 3}, []uint16{4, 4}, [][]any{{defaultTieupID, uint32(0)}}); err != nil {
		return nil, err
	}
	if err := add("contents_50_singer_count.bin", 0, []uint8{1, 3}, []uint16{32, 4}, makeCountRows(alpha50Keys, singerSongInit1)); err != nil {
		return nil, err
	}
	if err := add("contents_50_singer_count_full.bin", 0, []uint8{1, 3}, []uint16{32, 4}, makeCountRows(alpha1406Keys, singerSongPrefix2)); err != nil {
		return nil, err
	}
	if err := add("contents_50_count_full.bin", 0, []uint8{1, 3}, []uint16{32, 4}, makeCountRows(alpha1406Keys, titlePrefix2)); err != nil {
		return nil, err
	}

	// [23] year_list.bin
	if err := add("year_list.bin", 0, []uint8{3, 1}, []uint16{4, 128}, defaultYearList()); err != nil {
		return nil, err
	}
	// [24] year_ranklist.bin
	if err := add("year_ranklist.bin", 0, []uint8{3, 3, 3}, []uint16{4, 4, 4}, yrRows); err != nil {
		return nil, err
	}
	// [25] singer_change_history.bin
	if err := add("singer_change_history.bin", 0, []uint8{3, 3}, []uint16{4, 4}, [][]any{{singers[0].id, singers[0].id}}); err != nil {
		return nil, err
	}
	// [26] contents_all.bin
	if err := add("contents_all.bin", 0, []uint8{3, 3, 3, 3}, []uint16{4, 4, 4, 4}, caRows); err != nil {
		return nil, err
	}
	// [27] ranking_period.bin
	if err := add("ranking_period.bin", 0, []uint8{4, 4}, []uint16{4, 4}, [][]any{{uint32(1700000000), uint32(1893456000)}}); err != nil {
		return nil, err
	}
	// [28] tieup_50_e.bin
	if err := add("tieup_50_e.bin", 0, []uint8{3, 3, 1, 1}, []uint16{4, 4, 384, 256},
		[][]any{{defaultTieupID, uint32(1100), "Wii Karaoke U NEX", "WIIKARAOKEUNEX"}}); err != nil {
		return nil, err
	}
	// [29] removal_list.bin
	if err := add("removal_list.bin", 0, []uint8{3, 3}, []uint16{4, 4}, [][]any{{uint32(0), uint32(0)}}); err != nil {
		return nil, err
	}

	// [30] presentation.bin (exact 4 rows matching ranking_*_mar.bin)
	presRows := [][]any{
		{uint32(0), "Classement Pop\nTop 10 du mois", "Wii Karaoke U NEX", uint32(1), "ranking_pop_mar.tsv", uint32(0)},
		{uint32(1), "Classement Rock\nTop 10 du mois", "Wii Karaoke U NEX", uint32(1), "ranking_rock_mar.tsv", uint32(3)},
		{uint32(2), "Classement R&B/Soul\nTop 10 du mois", "Wii Karaoke U NEX", uint32(1), "ranking_rbs_mar.tsv", uint32(2)},
		{uint32(3), "Classement Électro\nTop 10 du mois", "Wii Karaoke U NEX", uint32(1), "ranking_electronic_mar.tsv", uint32(1)},
	}
	if err := add("presentation.bin", 0, []uint8{3, 1, 1, 3, 1, 3}, []uint16{4, 128, 128, 4, 128, 4}, presRows); err != nil {
		return nil, err
	}

	// [31..38] contents_rank_<lang>.bin
	for _, lang := range rankLanguages {
		if err := add("contents_rank_"+lang+".bin", 0, []uint8{3, 1, 3}, []uint16{4, 256, 4}, crRows); err != nil {
			return nil, err
		}
	}
	// [39..46] singer_rank_<lang>.bin
	for _, lang := range rankLanguages {
		if err := add("singer_rank_"+lang+".bin", 0, []uint8{3, 1}, []uint16{4, 256}, srUpperRows); err != nil {
			return nil, err
		}
	}
	// [47..54] tieup_rank_<lang>.bin
	for _, lang := range rankLanguages {
		if err := add("tieup_rank_"+lang+".bin", 0, []uint8{3, 3, 1}, []uint16{4, 4, 384}, tieupRankRows); err != nil {
			return nil, err
		}
	}
	// [55..62] year_ranklist_<lang>.bin
	for _, lang := range rankLanguages {
		if err := add("year_ranklist_"+lang+".bin", 0, []uint8{3, 3, 3}, []uint16{4, 4, 4}, yrRows); err != nil {
			return nil, err
		}
	}

	// [63] info_onlinerating.bin
	onlineRow := []any{uint32(0)}
	for i := 0; i < 5; i++ {
		onlineRow = append(onlineRow, entries[i%len(entries)].song.SongID)
	}
	if err := add("info_onlinerating.bin", 0, []uint8{3, 3, 3, 3, 3, 3}, []uint16{4, 4, 4, 4, 4, 4}, [][]any{onlineRow}); err != nil {
		return nil, err
	}

	// [64..67] ranking_*_mar.bin (10 rows referenced by presentation.bin)
	top10Rows := make([][]any, 10)
	for i := 0; i < 10; i++ {
		e := entries[i%len(entries)]
		top10Rows[i] = []any{e.song.Title, e.song.Artist}
	}
	for _, mar := range []string{"ranking_pop_mar.bin", "ranking_rock_mar.bin", "ranking_rbs_mar.bin", "ranking_electronic_mar.bin"} {
		if err := add(mar, 0, []uint8{1, 1}, []uint16{384, 256}, top10Rows); err != nil {
			return nil, err
		}
	}

	// [68] 0x62cc28fe (final status section)
	if err := add("", 0x62cc28fe, []uint8{3}, []uint16{4}, [][]any{{uint32(1)}}); err != nil {
		return nil, err
	}

	return sections, nil
}

func defaultEUGenres() [][]any {
	type genreDef struct {
		id   uint32
		name string
	}
	defs := []genreDef{
		{1017, "Auteur-compositeur"},
		{1018, "Bandes originales"},
		{1002, "Blues"},
		{1024, "Chansons japonaises"},
		{1021, "Chanteurs et chanteuses à voix"},
		{1005, "Comédie"},
		{1006, "Country"},
		{1007, "Dance"},
		{1008, "Électronique"},
		{1009, "Folk"},
		{1010, "Hip-Hop/Rap"},
		{1011, "Jazz"},
		{1012, "Latino"},
		{1001, "Musique alternative"},
		{1003, "Musique pour enfants"},
		{1020, "Musiques du monde"},
		{1013, "Pop"},
		{1014, "R&B/Soul"},
		{1015, "Reggae/Ska"},
		{1016, "Rock"},
		{1019, "Traditionnel"},
	}
	rows := make([][]any, 0, len(defs))
	for i, d := range defs {
		rows = append(rows, []any{d.id, d.name, "B", uint32(i + 1), uint32(0)})
	}
	return rows
}

func defaultYearList() [][]any {
	years := []struct {
		id    uint32
		label string
	}{
		{2012, "2012-2013"},
		{2010, "2010-2011"},
		{2008, "2008-2009"},
		{2006, "2006-2007"},
		{2004, "2004-2005"},
		{2002, "2002-2003"},
		{2000, "2000-2001"},
		{1995, "1995-1999"},
		{1990, "1990-1994"},
		{1985, "1985-1989"},
		{1980, "1980-1984"},
		{1975, "1975-1979"},
		{1970, "1970-1974"},
		{1965, "1965-1969"},
		{1960, "1960-1964"},
		{1900, "1959 ou avant"},
	}
	rows := make([][]any, 0, len(years))
	for _, y := range years {
		rows = append(rows, []any{y.id, y.label})
	}
	return rows
}

func mapYearBucket(year uint32) uint32 {
	buckets := []uint32{2012, 2010, 2008, 2006, 2004, 2002, 2000, 1995, 1990, 1985, 1980, 1975, 1970, 1965, 1960}
	for _, b := range buckets {
		if year >= b {
			return b
		}
	}
	return 1900
}

func mapGenreID(genre string) uint32 {
	g := strings.ToLower(strings.TrimSpace(genre))
	switch {
	case strings.Contains(g, "rock"):
		return 1016
	case strings.Contains(g, "r&b"), strings.Contains(g, "soul"):
		return 1014
	case strings.Contains(g, "dance"):
		return 1007
	case strings.Contains(g, "electr"), strings.Contains(g, "electro"):
		return 1008
	case strings.Contains(g, "hip"), strings.Contains(g, "rap"):
		return 1010
	case strings.Contains(g, "jazz"):
		return 1011
	case strings.Contains(g, "j-pop"), strings.Contains(g, "japan"):
		return 1024
	case strings.Contains(g, "latin"):
		return 1012
	case strings.Contains(g, "folk"):
		return 1009
	case strings.Contains(g, "blues"):
		return 1002
	case strings.Contains(g, "country"):
		return 1006
	case strings.Contains(g, "reggae"), strings.Contains(g, "ska"):
		return 1015
	default:
		return 1013 // Pop
	}
}

func countPrefixes(entries []songEntry, keyFn func(songEntry) string) (map[string]uint32, map[string]uint32) {
	c1 := make(map[string]uint32)
	c2 := make(map[string]uint32)
	for _, e := range entries {
		comp := normalizeCompact(keyFn(e))
		runes := []rune(comp)
		if len(runes) == 0 {
			c1["A"]++
			c2["A"]++
			continue
		}
		k1 := mapAlpha50Rune(runes[0])
		c1[k1]++
		if len(runes) == 1 {
			c2[k1]++
		} else {
			k2 := mapAlpha50Rune(runes[1])
			c2[k1+k2]++
		}
	}
	return c1, c2
}

func countSingerInitials(singers []singerEntry) map[string]uint32 {
	c1 := make(map[string]uint32)
	for _, s := range singers {
		c1[firstLetterUpper(s.name)]++
	}
	return c1
}

func makeCountRows(keys []string, counts map[string]uint32) [][]any {
	rows := make([][]any, 0, len(keys))
	for _, k := range keys {
		var n uint32
		if counts != nil {
			n = counts[k]
		}
		rows = append(rows, []any{k, n})
	}
	return rows
}

func normalizeUpper(s string) string {
	var b strings.Builder
	lastSpace := true
	for _, r := range s {
		r = transliterateFold(r)
		switch {
		case r == 'Ñ', r >= '0' && r <= '9', r >= 'A' && r <= 'Z':
			b.WriteRune(r)
			lastSpace = false
		case unicode.IsSpace(r) && !lastSpace:
			b.WriteByte(' ')
			lastSpace = true
		}
	}
	res := strings.TrimSpace(b.String())
	if res == "" {
		return "SONG"
	}
	return res
}

func normalizeCompact(s string) string {
	var b strings.Builder
	for _, r := range s {
		r = transliterateFold(r)
		if r == 'Ñ' || (r >= '0' && r <= '9') || (r >= 'A' && r <= 'Z') {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "SONG"
	}
	return b.String()
}

func firstLetterUpper(s string) string {
	for _, r := range s {
		r = transliterateFold(r)
		if r == 'Ñ' || (r >= '0' && r <= '9') || (r >= 'A' && r <= 'Z') {
			return string(r)
		}
	}
	return "A"
}

func mapAlpha50Rune(r rune) string {
	if r == 'Ñ' || (r >= '0' && r <= '9') || (r >= 'A' && r <= 'Z') {
		return string(r)
	}
	return "A"
}

func transliterateFold(r rune) rune {
	r = unicode.ToUpper(r)
	if r == 'Ñ' {
		return 'Ñ'
	}
	switch r {
	case 'À', 'Á', 'Â', 'Ã', 'Ä', 'Å':
		return 'A'
	case 'Ç':
		return 'C'
	case 'È', 'É', 'Ê', 'Ë':
		return 'E'
	case 'Ì', 'Í', 'Î', 'Ï':
		return 'I'
	case 'Ò', 'Ó', 'Ô', 'Õ', 'Ö':
		return 'O'
	case 'Ù', 'Ú', 'Û', 'Ü':
		return 'U'
	case 'Ý', 'Ÿ':
		return 'Y'
	}
	return r
}
