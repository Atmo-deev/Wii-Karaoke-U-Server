// Copyright (c) 2026 Atmo
// SPDX-License-Identifier: AGPL-3.0-or-later

package media

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"testing"
)

func TestBuildSongDBSchemaAndCounts(t *testing.T) {
	songs := []CatalogSong{
		{
			SongID:    100002,
			Title:     "Fruit de la passion",
			Artist:    "Francky Vincent",
			Language:  "fr",
			Genre:     "Pop",
			Year:      1991,
			FirstLine: "Moi j'ai envie de toi",
		},
		{
			SongID:    100003,
			Title:     "Counting Stars",
			Artist:    "OneRepublic",
			Language:  "en",
			Genre:     "Rock",
			Year:      2013,
			FirstLine: "Lately I been losing sleep",
		},
	}

	raw, dbID, err := BuildSongDB(songs, "")
	if err != nil {
		t.Fatalf("BuildSongDB failed: %v", err)
	}
	if dbID < 2000000000 {
		t.Fatalf("unexpected dbID %d", dbID)
	}
	if _, dbIDDefault, err := BuildSongDB(DefaultCatalogSongs(), ""); err != nil {
		t.Fatalf("BuildSongDB(default) failed: %v", err)
	} else if dbIDDefault == dbID {
		t.Fatalf("dbID collision between 1-song and 2-song catalogs: %d", dbID)
	} else if dbIDDefault == 2044424219 {
		t.Fatalf("dbID must not match legacy CRC residue 2044424219")
	}
	if len(raw) < 848+32 {
		t.Fatalf("songdb too small: %d", len(raw))
	}
	if got := binary.BigEndian.Uint32(raw[0:4]); got != 0x03000000 {
		t.Fatalf("magic = 0x%08x, want 0x03000000", got)
	}
	if got := binary.BigEndian.Uint32(raw[4:8]); got != dbID {
		t.Fatalf("header dbid = %d, want %d", got, dbID)
	}
	if got := binary.BigEndian.Uint32(raw[8:12]); got != 69 {
		t.Fatalf("section count = %d, want 69", got)
	}

	body := raw[:len(raw)-32]
	trailer := raw[len(raw)-32:]
	if got, want := binary.LittleEndian.Uint32(trailer[0:4]), crc32.ChecksumIEEE(body); got != want {
		t.Fatalf("trailer crc = 0x%08x, want 0x%08x", got, want)
	}
	if got := string(trailer[4:18]); len(got) != 14 {
		t.Fatalf("timestamp %q invalid length", got)
	}

	expectedCRCs := []uint32{
		0xb3783e9e, 0x2447936c, 0xa96e7e80, 0x3e51d372, 0xc51bd981,
		0xdb7afe84, 0x1216fbd5, 0x8afd3e00, 0x583d5f55, 0x12316887,
		0x15d7815f, 0xe8bd90ec, 0x20b8b391, 0x91e1386a, 0x3d0c4f7d,
		0x4b0224ea, 0x88683fc2, 0xa9cede03, 0x10736e87, 0x0895a8dd,
		0x6c48405a, 0x5f39cffa, 0x8f4c63e9, 0x41ec675c, 0x14fd435c,
		0xd7e08be9, 0xc4e8ec95, 0x2b82d740, 0x13f79a1f, 0xe6780fbb,
		0x68b1cd51,
		// contents_rank_{en..ru}
		0x27100a6d, 0x04940240, 0x9b9ce8d9, 0x7a824535, 0xbf60595e, 0x3717a9ce, 0x5e5b1666, 0x2ef39edd,
		// singer_rank_{en..ru}
		0x35057e59, 0x16817674, 0x89899ced, 0x68973101, 0xad752d6a, 0x2502ddfa, 0x4c4e6252, 0x3ce6eae9,
		// tieup_rank_{en..ru}
		0xee61f32f, 0xcde5fb02, 0x52ed119b, 0xb3f3bc77, 0x7611a01c, 0xfe66508c, 0x972aef24, 0xe782679f,
		// year_ranklist_{en..ru}
		0xa9f77040, 0x8a73786d, 0x157b92f4, 0xf4653f18, 0x31872373, 0xb9f0d3e3, 0xd0bc6c4b, 0xa014e4f0,
		0x91379a15, 0xdceebed3, 0xde4e0980, 0x48f1b067, 0x4e218132, 0x62cc28fe,
	}

	pos := 848
	for i := 0; i < 69; i++ {
		sz := int(binary.BigEndian.Uint32(raw[12+12*i : 16+12*i]))
		crc := binary.BigEndian.Uint32(raw[16+12*i : 20+12*i])
		secType := binary.BigEndian.Uint32(raw[20+12*i : 24+12*i])
		if crc != expectedCRCs[i] {
			t.Fatalf("section %d crc = 0x%08x, want 0x%08x", i, crc, expectedCRCs[i])
		}
		if secType != 1 {
			t.Fatalf("section %d type = %d, want 1", i, secType)
		}
		if sz < 96 || (sz-80)%16 != 0 {
			t.Fatalf("section %d invalid size %d", i, sz)
		}
		sec := raw[pos : pos+sz]
		pos += sz
		rowCount := binary.BigEndian.Uint32(sec[64:68])
		if rowCount == 0 {
			t.Fatalf("section %d has 0 rows", i)
		}
		if i == 1 && rowCount < 100 {
			t.Fatalf("contents_rank.bin rows = %d, want >= 100", rowCount)
		}
		if i == 21 || i == 22 {
			if rowCount != 1406 {
				t.Fatalf("section %d rows = %d, want 1406", i, rowCount)
			}
		}
		if i == 30 && rowCount != 4 {
			t.Fatalf("presentation.bin rows = %d, want 4", rowCount)
		}
	}
	if pos != len(body) {
		t.Fatalf("sections end %d != body len %d", pos, len(body))
	}
}

func TestBuildFirstLineDB(t *testing.T) {
	songs := DefaultCatalogSongs()
	raw, err := BuildFirstLineDB(songs, "", 102400)
	if err != nil {
		t.Fatalf("BuildFirstLineDB failed: %v", err)
	}
	if got := binary.BigEndian.Uint32(raw[8:12]); got != 2 {
		t.Fatalf("section count = %d, want 2", got)
	}
	sz0 := int(binary.BigEndian.Uint32(raw[12:16]))
	crc0 := binary.BigEndian.Uint32(raw[16:20])
	sz1 := int(binary.BigEndian.Uint32(raw[24:28]))
	crc1 := binary.BigEndian.Uint32(raw[28:32])
	if crc0 != 0x2658b880 || crc1 != 0x62cc28fe {
		t.Fatalf("unexpected CRCs: 0x%08x, 0x%08x", crc0, crc1)
	}
	bodyLen := 48 + sz0 + sz1
	if len(raw) != bodyLen+32+102400 {
		t.Fatalf("len = %d, want %d", len(raw), bodyLen+32+102400)
	}
	wantCRC := crc32.ChecksumIEEE(raw[:bodyLen])
	gotCRC := binary.LittleEndian.Uint32(raw[bodyLen : bodyLen+4])
	if gotCRC != wantCRC {
		t.Fatalf("crc = 0x%08x, want 0x%08x", gotCRC, wantCRC)
	}
	if !bytes.Contains(raw[48:48+sz0], []byte("Moi j'ai envie de toi")) {
		t.Fatalf("first line text not found in song_begin.bin")
	}
}
