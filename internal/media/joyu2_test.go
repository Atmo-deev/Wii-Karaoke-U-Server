// Copyright (c) 2026 Atmo
// SPDX-License-Identifier: AGPL-3.0-or-later

package media

import (
	"encoding/binary"
	"os"
	"testing"
)

func TestBuildLyrics(t *testing.T) {
	if _, err := os.Stat(DefaultLyricFont); err != nil {
		t.Skip("no Yu Gothic font")
	}
	lines := []LyricLine{
		{StartMS: 10000, DurationMS: 4000, Text: "hello karaoke"},
		{StartMS: 14000, DurationMS: 3000, Text: "second line"},
		{StartMS: 17000, DurationMS: 4000, Text: "third"},
	}
	joy, seq, err := BuildLyrics(lines, 60000, "")
	if err != nil {
		t.Fatal(err)
	}
	if string(joy[:6]) != "JOY-U2" {
		t.Fatal("magic")
	}
	be := binary.BigEndian
	off := func(i int) int { return int(be.Uint32(joy[6+4*i:])) }
	if off(8) != len(joy) {
		t.Fatalf("end offset %d != %d", off(8), len(joy))
	}

	for l := range 3 {
		// lines: palette then records
		sec := joy[off(1+2*l):off(2+2*l)]
		p, n := 30, 0
		for p < len(sec) {
			rl := int(be.Uint16(sec[p:]))
			ng := int(be.Uint16(sec[p+16:]))
			if 18+3*ng+2 != rl {
				t.Fatalf("layout %d record %d: len %d, %d glyphs", l, n, rl, ng)
			}
			p += rl
			n++
		}
		if p != len(sec) || n != 3 {
			t.Fatalf("layout %d: %d records, end %d/%d", l, n, p, len(sec))
		}

		// events: VLQ, L, type, payload
		ev := joy[off(2+2*l):off(3+2*l)]
		count := map[byte]int{}
		for p := 0; p < len(ev); {
			for ev[p]&0x80 != 0 {
				p++
			}
			p++
			L := int(ev[p])
			count[ev[p+1]]++
			p += 1 + L
		}
		if count[0x06] != 3 || count[0x05] != 3 || count[0x04] != 1 || count[0x18] != 1 || count[0x17] != 1 || count[0x0C]+count[0x00] != 3 {
			t.Fatalf("layout %d events %v", l, count)
		}

		// glyphs: section header, offset table, 24-byte header + pixels
		so, ss := int(be.Uint32(seq[4*l:])), int(be.Uint32(seq[12+4*l:]))
		s := seq[so : so+ss]
		ng := int(be.Uint32(s))
		if int(be.Uint32(s[4:])) != 0x14+4*ng {
			t.Fatal("table size")
		}
		for g := range ng {
			o := int(be.Uint32(s[0x14+4*g:]))
			h := s[o : o+0x18]
			size := int(binary.LittleEndian.Uint16(h[0x16:]))
			if size != int(h[0xd])*int(h[0xf]) || o+0x18+size > len(s) {
				t.Fatalf("layout %d glyph %d bad size", l, g)
			}
		}
	}
}

func TestVLQ(t *testing.T) {
	for v, want := range map[uint32][]byte{0: {0}, 127: {0x7F}, 128: {0x81, 0}, 16384: {0x81, 0x80, 0}} {
		if got := vlq(v); string(got) != string(want) {
			t.Errorf("vlq(%d) = %x", v, got)
		}
	}
}
