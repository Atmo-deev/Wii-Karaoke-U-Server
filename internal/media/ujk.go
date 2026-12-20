// Copyright (c) 2026 Atmo
// SPDX-License-Identifier: AGPL-3.0-or-later

package media

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
)

const (
	ujkHeaderSize        = 0x60
	ujkCRCSeed    uint32 = 0x58494E47 // "XING"
	tpsaBlockSize        = 0x800      // FESTA guide 4.2: block payload <= 0x800
	tpsaStreams          = 3          // backing, percussion, guide melody
	maxADTSFrame         = 640        // no original has a larger frame (FESTA guide 4.2)
)

// silentADTSFrame is one steady-state AAC-LC 44.1 kHz stereo silent frame
// (ffmpeg anullsrc, MPEG-4 ID); MPEG2ADTS sets the ID bit. Used to fill the
// percussion and guide-melody streams a single-mix song does not have.
var silentADTSFrame = []byte{0xff, 0xf1, 0x50, 0x80, 0x01, 0xbf, 0xfc, 0x21, 0x10, 0x00, 0x00, 0x00, 0x1c}

// wjt1Key is the 64-byte XOR table at 0x1000D7E0 in app.elf used by sub_2095800
// to obfuscate bytes [0x20..0x5F] of UJK0/UJK1 headers.
var wjt1Key = [64]byte{
	0xb2, 0x39, 0x33, 0x98, 0xa6, 0x16, 0x4f, 0x0e,
	0x90, 0x30, 0xfd, 0x17, 0x0b, 0x4e, 0xe0, 0xf2,
	0xe3, 0x81, 0x57, 0x1d, 0xc1, 0x7f, 0x4b, 0x2c,
	0xa1, 0x4f, 0x1d, 0xac, 0x7f, 0x00, 0x9a, 0xb6,
	0xd7, 0xdf, 0xfe, 0x83, 0x97, 0xea, 0x45, 0xba,
	0xa5, 0x4e, 0x82, 0x28, 0x6b, 0x85, 0x3f, 0xdb,
	0x95, 0xd8, 0xbb, 0x6e, 0x4f, 0x4d, 0x4f, 0xe6,
	0xae, 0x12, 0xe8, 0xff, 0x89, 0x07, 0x95, 0x60,
}

var adtsSampleRates = [16]int{
	96000, 88200, 64000, 48000, 44100, 32000, 24000, 22050,
	16000, 12000, 11025, 8000, 7350, 0, 0, 0,
}

// ADTSInfo describes a validated raw AAC ADTS stream.
type ADTSInfo struct {
	FrameCount int
	SampleRate int
	DurationMS uint32
}

// ParseADTS validates a raw ADTS byte stream using the same constraints as app.elf
// (sub_2102198) and returns frame count, sample rate, and duration in milliseconds.
func ParseADTS(adts []byte) (ADTSInfo, error) {
	if len(adts) < 7 {
		return ADTSInfo{}, fmt.Errorf("ADTS stream too short (%d bytes)", len(adts))
	}
	pos := 0
	frames := 0
	sampleRate := 0
	for pos < len(adts) {
		if pos+7 > len(adts) {
			return ADTSInfo{}, fmt.Errorf("truncated ADTS header at offset %d", pos)
		}
		h := adts[pos : pos+7]
		if h[0] != 0xFF || (h[1]&0xF0) != 0xF0 {
			return ADTSInfo{}, fmt.Errorf("invalid ADTS syncword at offset %d: %02x%02x", pos, h[0], h[1])
		}
		if (h[1] & 0x06) != 0 {
			return ADTSInfo{}, fmt.Errorf("unsupported ADTS layer at offset %d", pos)
		}
		if (h[1] & 0x01) == 0 {
			return ADTSInfo{}, fmt.Errorf("ADTS with CRC protection (protection_absent=0) unsupported at offset %d", pos)
		}
		srIdx := int((h[2] >> 2) & 0x0F)
		if srIdx >= 12 || adtsSampleRates[srIdx] == 0 {
			return ADTSInfo{}, fmt.Errorf("invalid ADTS sample rate index %d at offset %d", srIdx, pos)
		}
		if sampleRate == 0 {
			sampleRate = adtsSampleRates[srIdx]
		}
		frameLen := (int(h[3]&0x03) << 11) | (int(h[4]) << 3) | (int(h[5]>>5) & 0x07)
		if frameLen < 7 || pos+frameLen > len(adts) {
			return ADTSInfo{}, fmt.Errorf("invalid ADTS frame length %d at offset %d (total %d)", frameLen, pos, len(adts))
		}
		pos += frameLen
		frames++
	}
	if frames == 0 || sampleRate == 0 {
		return ADTSInfo{}, fmt.Errorf("empty ADTS stream")
	}
	durMS := uint32(uint64(frames) * 1024 * 1000 / uint64(sampleRate))
	if durMS == 0 {
		durMS = 1000
	}
	return ADTSInfo{
		FrameCount: frames,
		SampleRate: sampleRate,
		DurationMS: durMS,
	}, nil
}

// MPEG2ADTS returns a copy of adts with the ID bit set in every frame header
// (FF F1 -> FF F9) and the largest frame size. The app's decoder (Panasonic
// HEAACDEC) rejects MPEG-4 ADTS frames.
func MPEG2ADTS(adts []byte) ([]byte, int) {
	out := append([]byte(nil), adts...)
	maxLen := 0
	for pos := 0; pos+7 <= len(out); {
		out[pos+1] |= 0x08
		n := (int(out[pos+3]&0x03) << 11) | (int(out[pos+4]) << 3) | int(out[pos+5]>>5)
		if n < 7 {
			break
		}
		if n > maxLen {
			maxLen = n
		}
		pos += n
	}
	return out, maxLen
}

// UJK0Options configures UJK0 generation.
type UJK0Options struct {
	PNG      []byte
	Lyrics   []LyricLine
	BPM      uint16
	FontPath string
}

// BuildUJK0FromADTS packages raw AAC ADTS bytes into an encrypted UJK0 container
// compatible with Wii Karaoke U (EUR v48 / app.elf).
func BuildUJK0FromADTS(adts []byte, pngBytes []byte, lyrics ...LyricLine) ([]byte, error) {
	return BuildUJK0FromADTSWithOptions(adts, UJK0Options{
		PNG:    pngBytes,
		Lyrics: lyrics,
		BPM:    DefaultBPM,
	})
}

// BuildUJK0FromADTSWithOptions packages raw AAC ADTS bytes into an encrypted UJK0 container.
//
// Layout matches sub_2272054 and sub_227B388:
//   - 0x00..0x5F: UJK0 header (CRC32 over plaintext 0x20..0x5F, then XOR with WJT1)
//   - Chunk 1: valid PNG background image (decoded by Chan7)
//   - Chunk 2: LZSS-wrapped JOY-U2 karaoke timing/telop header
//   - Chunk 3: LZSS-wrapped glyph table archive (Chan4)
//   - Chunk 0 (MUST be last): uncompressed TPSA packetized ADTS stream
func BuildUJK0FromADTSWithOptions(adts []byte, opts UJK0Options) ([]byte, error) {
	info, err := ParseADTS(adts)
	if err != nil {
		return nil, err
	}
	bpm := opts.BPM
	if bpm == 0 {
		bpm = DefaultBPM
	}
	pngBytes := opts.PNG
	if len(pngBytes) == 0 {
		pngBytes, err = buildDefaultBackgroundPNG()
		if err != nil {
			return nil, fmt.Errorf("build default PNG: %w", err)
		}
	}

	chunk1 := pngBytes
	joy, seq := buildMinimalJoyU2(info.DurationMS, bpm), buildMinimalGlyphArchive()
	if len(opts.Lyrics) > 0 {
		if joy, seq, err = BuildLyricsWithBPM(opts.Lyrics, info.DurationMS, opts.FontPath, bpm); err != nil {
			return nil, fmt.Errorf("build lyrics: %w", err)
		}
	}
	chunk2 := wrapLZSSUncompressed(joy)
	chunk3 := wrapLZSSUncompressed(seq)
	if info.SampleRate != 44100 {
		return nil, fmt.Errorf("ADTS must be 44100 Hz, got %d", info.SampleRate)
	}
	song, maxFrame := MPEG2ADTS(adts)
	if maxFrame >= maxADTSFrame {
		return nil, fmt.Errorf("largest ADTS frame is %d bytes, must be < %d (lower the bitrate)", maxFrame, maxADTSFrame)
	}
	silentFrame, _ := MPEG2ADTS(silentADTSFrame)
	silence := bytes.Repeat(silentFrame, info.FrameCount)
	chunk0 := buildTPSAChunk([][]byte{song, silence, silence}, uint32(info.FrameCount))

	off1 := uint32(ujkHeaderSize)
	off2 := off1 + uint32(len(chunk1))
	off3 := off2 + uint32(len(chunk2))
	off0 := off3 + uint32(len(chunk3))

	totalSize := int(off0) + len(chunk0)
	out := make([]byte, totalSize)

	copy(out[0x00:0x04], "UJK0")
	binary.BigEndian.PutUint32(out[0x04:0x08], 0x20)
	binary.BigEndian.PutUint32(out[0x08:0x0C], 0x60)

	// Chunk entries: [0]=TPSA audio (last), [1]=PNG, [2]=JOY-U2, [3]=Glyphs, [4..7]=zeros
	binary.BigEndian.PutUint32(out[0x20:0x24], off0)
	binary.BigEndian.PutUint32(out[0x24:0x28], uint32(len(chunk0)))
	binary.BigEndian.PutUint32(out[0x28:0x2C], off1)
	binary.BigEndian.PutUint32(out[0x2C:0x30], uint32(len(chunk1)))
	binary.BigEndian.PutUint32(out[0x30:0x34], off2)
	binary.BigEndian.PutUint32(out[0x34:0x38], uint32(len(chunk2)))
	binary.BigEndian.PutUint32(out[0x38:0x3C], off3)
	binary.BigEndian.PutUint32(out[0x3C:0x40], uint32(len(chunk3)))

	crc := crc32.Update(ujkCRCSeed, crc32.IEEETable, out[0x20:0x60])
	binary.BigEndian.PutUint32(out[0x0C:0x10], crc)

	for i := range wjt1Key {
		out[0x20+i] ^= wjt1Key[i]
	}

	copy(out[off1:], chunk1)
	copy(out[off2:], chunk2)
	copy(out[off3:], chunk3)
	copy(out[off0:], chunk0)
	return out, nil
}

// WrapADTSFileAsUJK0 reads a raw ADTS file and writes a packaged UJK0 file.
func WrapADTSFileAsUJK0(adtsPath, ujkPath string, lyrics ...LyricLine) error {
	return WrapADTSFileAsUJK0WithOptions(adtsPath, ujkPath, UJK0Options{
		Lyrics: lyrics,
		BPM:    DefaultBPM,
	})
}

// WrapADTSFileAsUJK0WithOptions reads a raw ADTS file and writes a packaged UJK0 file with custom options.
func WrapADTSFileAsUJK0WithOptions(adtsPath, ujkPath string, opts UJK0Options) error {
	adts, err := os.ReadFile(adtsPath)
	if err != nil {
		return err
	}
	ujk, err := BuildUJK0FromADTSWithOptions(adts, opts)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(ujkPath), 0o755); err != nil {
		return err
	}
	return os.WriteFile(ujkPath, ujk, 0o644)
}

// ConvertMP3ToUJK0Bin transcodes an audio source via ConvertMP3ToADTSBin and wraps
// the resulting AAC ADTS frames in a UJK0 container for Wii Karaoke U.
func ConvertMP3ToUJK0Bin(srcPath, dstPath string, lyrics ...LyricLine) error {
	return ConvertMP3ToUJK0BinWithOptions(srcPath, dstPath, UJK0Options{
		Lyrics: lyrics,
		BPM:    DefaultBPM,
	})
}

// ConvertMP3ToUJK0BinWithOptions transcodes an audio source and wraps it in a UJK0 container with custom options.
func ConvertMP3ToUJK0BinWithOptions(srcPath, dstPath string, opts UJK0Options) error {
	tmp, err := os.CreateTemp("", "wku-adts-*.bin")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	_ = tmp.Close()
	defer os.Remove(tmpPath)

	if err := ConvertMP3ToADTSBin(srcPath, tmpPath); err != nil {
		return err
	}
	return WrapADTSFileAsUJK0WithOptions(tmpPath, dstPath, opts)
}

func wrapLZSSUncompressed(payload []byte) []byte {
	out := make([]byte, 16+len(payload))
	copy(out[0:4], "LZSS")
	binary.BigEndian.PutUint32(out[4:8], 0)
	binary.BigEndian.PutUint32(out[8:12], uint32(len(payload)))
	binary.BigEndian.PutUint32(out[12:16], uint32(len(payload)))
	copy(out[16:], payload)
	return out
}

func buildDefaultBackgroundPNG() ([]byte, error) {
	const w, h = 64, 64
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		c := color.RGBA{
			R: uint8(16 + y/4),
			G: uint8(24 + y/3),
			B: uint8(48 + y/2),
			A: 255,
		}
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func buildMinimalJoyU2(durationMS uint32, bpm uint16) []byte {
	if bpm == 0 {
		bpm = DefaultBPM
	}
	const (
		hdrLen  = 46 // "JOY-U2" (6) + 10 * uint32 (40)
		sec0Len = 36 // 0x24 bytes read by sub_2096B44 when subOff=36, extra=0
		secPLen = 30 // 15 * uint16 palette read by sub_2097EBC
		sec7Len = 16 // 16-byte footer read by sub_2096E24 (v5)
	)
	off0 := uint32(hdrLen)
	off1 := off0 + sec0Len
	off2 := off1 + secPLen
	off3 := off2
	off4 := off3 + secPLen
	off5 := off4
	off6 := off5 + secPLen
	off7 := off6
	total := int(off7 + sec7Len)

	out := make([]byte, total)
	copy(out[0:6], "JOY-U2")
	offsets := [10]uint32{off0, off1, off2, off3, off4, off5, off6, off7, uint32(total), 0}
	for i, v := range offsets {
		binary.BigEndian.PutUint32(out[6+4*i:10+4*i], v)
	}

	// Section 0: flags=33, 8 sub-offsets = 36, durationMS, BPM
	s0 := out[off0:off1]
	binary.BigEndian.PutUint16(s0[0:2], 33)
	for i := 0; i < 8; i++ {
		binary.BigEndian.PutUint16(s0[2+2*i:4+2*i], sec0Len)
	}
	binary.BigEndian.PutUint32(s0[20:24], durationMS)
	binary.BigEndian.PutUint16(s0[32:34], bpm)

	// Sections 1, 3, 5: 15 RGB555 palette colors (0 line records)
	for _, off := range []uint32{off1, off3, off5} {
		sec := out[off : off+secPLen]
		binary.BigEndian.PutUint16(sec[0:2], 0x7FFF) // white
		binary.BigEndian.PutUint16(sec[2:4], 0x03FF) // cyan
		binary.BigEndian.PutUint16(sec[4:6], 0x7FE0) // yellow
	}
	return out
}

func buildMinimalGlyphArchive() []byte {
	// JOY-U2 (v5) expects 3 offsets (0..2) + 3 sizes (0..2) before 20-byte glyph sub-header.
	out := make([]byte, 24+20)
	for i := 0; i < 3; i++ {
		binary.BigEndian.PutUint32(out[4*i:4*i+4], 24)
		binary.BigEndian.PutUint32(out[12+4*i:16+4*i], 20)
	}
	return out
}

// buildTPSAChunk writes the TPSA audio part (FESTA guide 4.2):
//
//	'TPSA', u32be data_size, u32be nstreams, u32be 0
//	per stream 8 x u32be: 0, len+0x20, index, aac_frames, 44100, 2, 44100, 0
//	data: blocks { u32le size <= 0x800, u32le block #, u32le stream offset, u32le stream id }
//	      + payload, interleaved round-robin across streams
//
// The header layout is confirmed in app.rpx (0x209836C reads 8 words per
// stream for the 'TPSA' magic, big-endian reader). data_size = byte size of
// the block area (the guide does not define it further).
func buildTPSAChunk(streams [][]byte, frameCount uint32) []byte {
	var data bytes.Buffer
	offsets := make([]int, len(streams))
	block := uint32(0)
	for remaining := true; remaining; {
		remaining = false
		for id, st := range streams {
			if offsets[id] >= len(st) {
				continue
			}
			end := min(offsets[id]+tpsaBlockSize, len(st))
			var h [16]byte
			binary.LittleEndian.PutUint32(h[0:4], uint32(end-offsets[id]))
			binary.LittleEndian.PutUint32(h[4:8], block)
			binary.LittleEndian.PutUint32(h[8:12], uint32(offsets[id]))
			binary.LittleEndian.PutUint32(h[12:16], uint32(id))
			data.Write(h[:])
			data.Write(st[offsets[id]:end])
			offsets[id] = end
			block++
			remaining = true
		}
	}

	out := make([]byte, 16+32*len(streams), 16+32*len(streams)+data.Len())
	copy(out[0:4], "TPSA")
	binary.BigEndian.PutUint32(out[4:8], uint32(data.Len()))
	binary.BigEndian.PutUint32(out[8:12], uint32(len(streams)))
	for i, st := range streams {
		d := out[16+32*i : 48+32*i]
		for j, v := range []uint32{0, uint32(len(st) + 0x20), uint32(i), frameCount, 44100, 2, 44100, 0} {
			binary.BigEndian.PutUint32(d[4*j:], v)
		}
	}
	return append(out, data.Bytes()...)
}
