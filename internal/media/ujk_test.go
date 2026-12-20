// Copyright (c) 2026 Atmo
// SPDX-License-Identifier: AGPL-3.0-or-later

package media

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"testing"
)

func makeSyntheticADTS(numFrames, payloadBytesPerFrame int) []byte {
	return makeSyntheticADTSRate(numFrames, payloadBytesPerFrame, 3)
}

func makeSyntheticADTSRate(numFrames, payloadBytesPerFrame, srIdx int) []byte {
	frameLen := 7 + payloadBytesPerFrame
	buf := make([]byte, numFrames*frameLen)
	for i := 0; i < numFrames; i++ {
		h := buf[i*frameLen : i*frameLen+7]
		// MPEG-4 ADTS, layer=0, protection_absent=1, profile=AAC-LC(1), srIdx=3(48000Hz), ch=2
		h[0] = 0xFF
		h[1] = 0xF1
		h[2] = byte((1 << 6) | (srIdx << 2) | (2 >> 2))
		h[3] = byte(((2 & 3) << 6) | ((frameLen >> 11) & 3))
		h[4] = byte((frameLen >> 3) & 0xFF)
		h[5] = byte(((frameLen & 7) << 5) | 0x1F)
		h[6] = 0xFC
		for j := 7; j < frameLen; j++ {
			buf[i*frameLen+j] = byte((i + j) & 0xFF)
		}
	}
	return buf
}

func TestParseADTS(t *testing.T) {
	adts := makeSyntheticADTS(100, 128)
	info, err := ParseADTS(adts)
	if err != nil {
		t.Fatalf("ParseADTS failed: %v", err)
	}
	if info.FrameCount != 100 || info.SampleRate != 48000 {
		t.Fatalf("unexpected info: %+v", info)
	}
	// 100 * 1024 / 48000 * 1000 = 2133 ms
	if info.DurationMS != 2133 {
		t.Fatalf("expected 2133ms, got %d", info.DurationMS)
	}

	if _, err := ParseADTS([]byte("NOT_ADTS")); err == nil {
		t.Fatal("expected error for invalid ADTS")
	}
}

func TestBuildUJK0FromADTS(t *testing.T) {
	// 100 frames * (7 + 256) = 26,300 bytes -> spans many 0x800 TPSA blocks; srIdx 4 = 44100 Hz
	adts := makeSyntheticADTSRate(100, 256, 4)
	ujk, err := BuildUJK0FromADTS(adts, nil)
	if err != nil {
		t.Fatalf("BuildUJK0FromADTS failed: %v", err)
	}

	if string(ujk[0:4]) != "UJK0" {
		t.Fatalf("magic = %q, want UJK0", ujk[0:4])
	}
	crcStart := binary.BigEndian.Uint32(ujk[0x04:0x08])
	crcEnd := binary.BigEndian.Uint32(ujk[0x08:0x0C])
	wantCRC := binary.BigEndian.Uint32(ujk[0x0C:0x10])
	if crcStart != 0x20 || crcEnd != 0x60 {
		t.Fatalf("bad crc bounds [%#x, %#x)", crcStart, crcEnd)
	}

	// Simulate app.elf sub_2095854 + sub_2095800 XOR decryption + CRC check
	dec := make([]byte, 64)
	for i := range dec {
		dec[i] = ujk[0x20+i] ^ wjt1Key[i]
	}
	gotCRC := crc32.Update(ujkCRCSeed, crc32.IEEETable, dec)
	if gotCRC != wantCRC {
		t.Fatalf("CRC mismatch: got %#x, want %#x", gotCRC, wantCRC)
	}

	off0 := binary.BigEndian.Uint32(dec[0x00:0x04])
	size0 := binary.BigEndian.Uint32(dec[0x04:0x08])
	off1 := binary.BigEndian.Uint32(dec[0x08:0x0C])
	size1 := binary.BigEndian.Uint32(dec[0x0C:0x10])
	off2 := binary.BigEndian.Uint32(dec[0x10:0x14])
	size2 := binary.BigEndian.Uint32(dec[0x14:0x18])
	off3 := binary.BigEndian.Uint32(dec[0x18:0x1C])
	size3 := binary.BigEndian.Uint32(dec[0x1C:0x20])

	if off1 != 0x60 || off2 != off1+size1 || off3 != off2+size2 || off0 != off3+size3 {
		t.Fatalf("unexpected chunk layout: off1=%d(%d) off2=%d(%d) off3=%d(%d) off0=%d(%d)",
			off1, size1, off2, size2, off3, size3, off0, size0)
	}
	if int(off0+size0) != len(ujk) {
		t.Fatalf("off0+size0=%d != len(ujk)=%d", off0+size0, len(ujk))
	}

	// Chunk 1 must be PNG
	c1 := ujk[off1 : off1+size1]
	if !bytes.HasPrefix(c1, []byte("\x89PNG\r\n\x1a\n")) {
		t.Fatalf("chunk 1 is not valid PNG header: %x", c1[:8])
	}

	// Chunk 2 must be uncompressed LZSS wrapping JOY-U2
	c2 := ujk[off2 : off2+size2]
	if string(c2[0:4]) != "LZSS" || binary.BigEndian.Uint32(c2[4:8]) != 0 ||
		binary.BigEndian.Uint32(c2[8:12]) != binary.BigEndian.Uint32(c2[12:16]) {
		t.Fatalf("invalid LZSS wrapper on chunk 2: %x", c2[:16])
	}
	joy := c2[16:]
	if string(joy[0:6]) != "JOY-U2" {
		t.Fatalf("chunk 2 payload magic = %q, want JOY-U2", joy[0:6])
	}

	// Chunk 3 must be uncompressed LZSS wrapping 24-byte table + 20-byte header
	c3 := ujk[off3 : off3+size3]
	if string(c3[0:4]) != "LZSS" || len(c3) != 16+44 {
		t.Fatalf("unexpected chunk 3 LZSS header/size: %q len=%d", c3[:4], len(c3))
	}
	for i := 0; i < 3; i++ {
		gOff := binary.BigEndian.Uint32(c3[16+4*i : 20+4*i])
		gSz := binary.BigEndian.Uint32(c3[16+12+4*i : 16+16+4*i])
		if gOff != 24 || gSz != 20 {
			t.Fatalf("mode %d glyph table mismatch: off=%d sz=%d", i, gOff, gSz)
		}
	}

	// Chunk 0 must be valid TPSA and reconstruct the exact ADTS byte stream
	c0 := ujk[off0 : off0+size0]
	if string(c0[0:4]) != "TPSA" {
		t.Fatalf("chunk 0 magic = %q, want TPSA", c0[0:4])
	}
	if n := binary.BigEndian.Uint32(c0[8:12]); n != tpsaStreams {
		t.Fatalf("nstreams = %d, want %d", n, tpsaStreams)
	}
	want, _ := MPEG2ADTS(adts)
	if want[1] != 0xF9 {
		t.Fatalf("ID bit not set: %x", want[:2])
	}
	desc := func(i, w int) uint32 { return binary.BigEndian.Uint32(c0[16+32*i+4*w:]) }
	if desc(0, 1) != uint32(len(adts)+0x20) || desc(0, 2) != 0 || desc(0, 3) != 100 ||
		desc(0, 4) != 44100 || desc(0, 5) != 2 || desc(0, 6) != 44100 || desc(2, 2) != 2 {
		t.Fatalf("bad stream descriptor: % x", c0[16:16+32*tpsaStreams])
	}

	rebuilt := make([][]byte, tpsaStreams)
	for i := range rebuilt {
		rebuilt[i] = make([]byte, desc(i, 1)-0x20)
	}
	dataStart := 16 + 32*tpsaStreams
	if got := binary.BigEndian.Uint32(c0[4:8]); int(got) != len(c0)-dataStart {
		t.Fatalf("data_size = %d, want %d", got, len(c0)-dataStart)
	}
	pos, block := dataStart, uint32(0)
	for pos < len(c0) {
		n := int(binary.LittleEndian.Uint32(c0[pos:]))
		if n > 0x800 || binary.LittleEndian.Uint32(c0[pos+4:]) != block {
			t.Fatalf("bad block %d header: % x", block, c0[pos:pos+16])
		}
		off := int(binary.LittleEndian.Uint32(c0[pos+8:]))
		id := binary.LittleEndian.Uint32(c0[pos+12:])
		copy(rebuilt[id][off:off+n], c0[pos+16:pos+16+n])
		pos += 16 + n
		block++
	}
	if !bytes.Equal(rebuilt[0], want) {
		t.Fatal("stream 0 rebuilt from TPSA blocks differs from the MPEG-2 ADTS input")
	}
	if info, err := ParseADTS(rebuilt[1]); err != nil || info.FrameCount != 100 {
		t.Fatalf("silent stream: %+v %v", info, err)
	}
}
