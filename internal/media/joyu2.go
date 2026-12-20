// Copyright (c) 2026 Atmo
// SPDX-License-Identifier: AGPL-3.0-or-later

package media

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"os"
	"sort"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"golang.org/x/text/encoding/japanese"
)

// Lyrics for Wii Karaoke U: the JOY-U2 part (lines + timed events) and the
// glyph part (pre-rendered 4-bit bitmaps). Layout reverse-engineered from
// app.rpx (EUR v48), see re/joyu2/NOTES.md.

// DefaultLyricFont is used when WKU_LYRIC_FONT is unset.
const DefaultLyricFont = `C:\Windows\Fonts\YuGothB.ttc`

// DefaultBPM is used when no BPM is specified (0 freezes Miis in T-pose).
const DefaultBPM uint16 = 120

type lyricLayout struct {
	em, outline, width int
	centerX            int // the renderer subtracts this from x (app.rpx 0x20C5604: 1280/2 or 720/2)
	rows               [2]int
}

// TV, GamePad, large: em sizes and row y values from the FESTA guide.
// ponytail: centre for the large layout is a guess (640); TV confirmed 360 on Cemu.
var lyricLayouts = [3]lyricLayout{
	{54, 4, 1280, 360, [2]int{299, 391}},
	{32, 3, 854, 360, [2]int{336, 404}},
	{81, 6, 1280, 640, [2]int{446, 584}},
}

// Palette (RGB555) and the 4 colour slots of a line record.
// Seen on Cemu: slot 0 = fill before wipe, slot 2 = outline before wipe.
// ponytail: slots 1/3 (fill/outline after wipe) inferred by symmetry; swap if sung text looks inverted.
var lyricPalette = []uint16{
	0x7FFF, // white fill (unsung)
	0x029F, // light blue fill (sung)
	0x000A, // navy outline (unsung)
	0x7FFF, // white outline (sung)
}
var lyricColours = [4]byte{0, 1, 2, 3}

type glyph struct {
	code    uint16
	advance int
	w, h    int
	bpr     int
	pixels  []byte
}

type layoutBuild struct {
	lines  []byte
	events []byte
	seq    []byte
}

// BuildLyrics returns the JOY-U2 and glyph parts for the given LRC lines using DefaultBPM.
func BuildLyrics(lines []LyricLine, durationMS uint32, fontPath string) (joy, seq []byte, err error) {
	return BuildLyricsWithBPM(lines, durationMS, fontPath, DefaultBPM)
}

// BuildLyricsWithBPM returns the JOY-U2 and glyph parts for the given LRC lines and BPM.
func BuildLyricsWithBPM(lines []LyricLine, durationMS uint32, fontPath string, bpm uint16) (joy, seq []byte, err error) {
	if bpm == 0 {
		bpm = DefaultBPM
	}
	if fontPath == "" {
		fontPath = os.Getenv("WKU_LYRIC_FONT")
	}
	if fontPath == "" {
		fontPath = DefaultLyricFont
	}
	raw, err := os.ReadFile(fontPath)
	if err != nil {
		return nil, nil, err
	}
	coll, err := opentype.ParseCollection(raw)
	if err != nil {
		return nil, nil, fmt.Errorf("parse font: %w", err)
	}
	f, err := coll.Font(0)
	if err != nil {
		return nil, nil, err
	}

	var sung []LyricLine
	for _, l := range lines {
		if l.Text != "" {
			sung = append(sung, l)
		}
	}

	var builds [3]layoutBuild
	for i, lay := range lyricLayouts {
		if builds[i], err = buildLayout(f, lay, sung, durationMS); err != nil {
			return nil, nil, err
		}
	}
	return assembleJoyU2(builds, durationMS, bpm), assembleSeq(builds), nil
}

func buildLayout(f *opentype.Font, lay lyricLayout, lines []LyricLine, durationMS uint32) (layoutBuild, error) {
	// Shrink the em so the widest line fits the screen.
	em := float64(lay.em)
	face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: em, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		return layoutBuild{}, err
	}
	maxW := 0
	for _, l := range lines {
		maxW = max(maxW, font.MeasureString(face, l.Text).Round())
	}
	if limit := lay.width - 4*lay.outline - 40; maxW > limit {
		em = em * float64(limit) / float64(maxW)
		face, _ = opentype.NewFace(f, &opentype.FaceOptions{Size: em, DPI: 72, Hinting: font.HintingFull})
	}

	var glyphs []glyph
	index := map[rune]int{}
	var recs bytes.Buffer
	for _, c := range lyricPalette {
		binary.Write(&recs, binary.BigEndian, c)
	}
	for range 15 - len(lyricPalette) {
		binary.Write(&recs, binary.BigEndian, uint16(0))
	}

	widths := make([]int, len(lines))
	for li, l := range lines {
		var ids []uint16
		width := 0
		for _, r := range l.Text {
			gi, ok := index[r]
			if !ok {
				g, err := renderGlyph(face, r, lay.outline)
				if err != nil {
					return layoutBuild{}, err
				}
				gi = len(glyphs)
				index[r] = gi
				glyphs = append(glyphs, g)
			}
			ids = append(ids, uint16(gi))
			width += glyphs[gi].advance
		}
		widths[li] = width
		x := lay.centerX - width/2
		var rec bytes.Buffer
		for _, v := range []int16{0, int16(x), int16(lay.rows[li%2])} { // wipe/singer 0, x, y
			binary.Write(&rec, binary.BigEndian, v)
		}
		rec.Write(lyricColours[:])
		binary.Write(&rec, binary.BigEndian, int16(x+width)) // right x
		binary.Write(&rec, binary.BigEndian, int16(0))       // f
		binary.Write(&rec, binary.BigEndian, uint16(len(ids)))
		for _, id := range ids {
			rec.WriteByte(0)
			binary.Write(&rec, binary.BigEndian, id)
		}
		binary.Write(&rec, binary.BigEndian, uint16(0)) // no ruby
		binary.Write(&recs, binary.BigEndian, uint16(rec.Len()+2))
		recs.Write(rec.Bytes())
	}

	return layoutBuild{lines: recs.Bytes(), events: buildEvents(lines, widths, durationMS), seq: buildSeqSection(glyphs)}, nil
}

type lyricEvent struct {
	t       uint32
	order   int // same-time ordering: clear, title, show, wipe
	typ     byte
	payload []byte
}

// buildEvents schedules title-off, show/clear (two rows, FIFO) and one wipe per line.
func buildEvents(lines []LyricLine, widths []int, durationMS uint32) []byte {
	// ponytail: 18/17 (no payload) guessed as performance start/end; 18 resets the lyric display (app.rpx 0x20C2224).
	ev := []lyricEvent{{0, -1, 0x18, nil}, {durationMS, 9, 0x17, nil}}
	if len(lines) == 0 {
		return nil
	}
	title := uint32(7000)
	if f := lines[0].StartMS; f < title+1500 {
		title = uint32(max(0, int(f)-1500))
	}
	ev = append(ev, lyricEvent{title, 1, 0x04, nil})

	ends := make([]uint32, len(lines))
	for i, l := range lines {
		// ponytail: LRC has line starts only; the wipe guesses the sung length from the gap and text length.
		wipe := min(int(l.DurationMS)-250, 330*len(l.Text)+800)
		wipe = max(wipe, 300)
		ends[i] = l.StartMS + uint32(wipe)

		show := max(title, l.StartMS-min(l.StartMS, 3000))
		if i >= 2 {
			show = max(show, ends[i-2])
		}
		show = min(show, l.StartMS)
		ev = append(ev, lyricEvent{show, 2, 0x06, []byte{1}})

		speed := (widths[i]*1000 + wipe - 1) / wipe // px/s
		if speed <= 255 {
			ev = append(ev, lyricEvent{l.StartMS, 3, 0x0C, []byte{byte(speed)}})
		} else {
			ev = append(ev, lyricEvent{l.StartMS, 3, 0x00, []byte{byte(min(255, (speed+9)/10))}})
		}
	}
	for i := range lines {
		clear := ends[i] + 400
		if i+2 < len(lines) {
			clear = min(clear, lines[i+2].StartMS)
		}
		ev = append(ev, lyricEvent{clear, 0, 0x05, []byte{1}})
	}
	sort.SliceStable(ev, func(a, b int) bool {
		if ev[a].t != ev[b].t {
			return ev[a].t < ev[b].t
		}
		return ev[a].order < ev[b].order
	})

	var out bytes.Buffer
	last := uint32(0)
	for _, e := range ev {
		out.Write(vlq(e.t - last))
		last = e.t
		out.WriteByte(byte(1 + len(e.payload)))
		out.WriteByte(e.typ)
		out.Write(e.payload)
	}
	return out.Bytes()
}

func vlq(v uint32) []byte {
	b := []byte{byte(v & 0x7F)}
	for v >>= 7; v > 0; v >>= 7 {
		b = append([]byte{byte(v&0x7F) | 0x80}, b...)
	}
	return b
}

// renderGlyph draws r as 4-bit pixels: 0 fill, E outline, F transparent.
func renderGlyph(face font.Face, r rune, outline int) (glyph, error) {
	adv, _ := face.GlyphAdvance(r)
	m := face.Metrics()
	a := adv.Round()
	if a > 127 {
		return glyph{}, fmt.Errorf("glyph %q advance %d too wide", r, a)
	}
	w := a + 2*outline
	h := m.Ascent.Ceil() + m.Descent.Ceil() + 2*outline
	bpr := (w + 1) / 2
	img := image.NewAlpha(image.Rect(0, 0, 2*bpr, h))
	d := font.Drawer{Dst: img, Src: image.Opaque, Face: face, Dot: fixed.P(outline, outline+m.Ascent.Ceil())}
	d.DrawString(string(r))

	fill := func(x, y int) bool { return image.Pt(x, y).In(img.Rect) && img.AlphaAt(x, y).A >= 128 }
	px := make([]byte, bpr*h)
	for y := range h {
		for x := range 2 * bpr {
			n := byte(0xF)
			if fill(x, y) {
				n = 0
			} else {
			near:
				for dy := -outline; dy <= outline; dy++ {
					for dx := -outline; dx <= outline; dx++ {
						if dx*dx+dy*dy <= outline*outline && fill(x+dx, y+dy) {
							n = 0xE
							break near
						}
					}
				}
			}
			if x%2 == 0 {
				px[y*bpr+x/2] = n << 4
			} else {
				px[y*bpr+x/2] |= n
			}
		}
	}
	return glyph{code: glyphCode(r), advance: a, w: w, h: h, bpr: bpr, pixels: px}, nil
}

// glyphCode follows the FESTA guide: ASCII 0xA800+c, kana 0xA000/0xA400 bases, else Shift-JIS.
func glyphCode(r rune) uint16 {
	switch {
	case r < 0x80:
		return 0xA800 + uint16(r)
	case r >= 0x3040 && r < 0x30A0:
		return 0xA000 + uint16(r-0x3020)
	case r >= 0x30A0 && r < 0x3100:
		return 0xA400 + uint16(r-0x3080)
	}
	sj, err := japanese.ShiftJIS.NewEncoder().String(string(r))
	if err == nil && len(sj) == 2 {
		return uint16(sj[0])<<8 | uint16(sj[1])
	}
	return 0xA83F // '?'
}

// buildSeqSection: 20-byte header {n, table size, 0, 0, 0}, u32 offsets, then
// per glyph a 24-byte header + pixels (app.rpx 0x2095F00 / 0x2095F78 / 0x20C6708).
func buildSeqSection(glyphs []glyph) []byte {
	table := 0x14 + 4*len(glyphs)
	var hdr, body bytes.Buffer
	for _, v := range []uint32{uint32(len(glyphs)), uint32(table), 0, 0, 0} {
		binary.Write(&hdr, binary.BigEndian, v)
	}
	for _, g := range glyphs {
		binary.Write(&hdr, binary.BigEndian, uint32(table+body.Len()))
		var gh [0x18]byte
		binary.BigEndian.PutUint16(gh[8:], g.code)
		gh[0xa] = byte(int8(g.advance))
		gh[0xc] = byte(g.w)
		gh[0xd] = byte(g.h)
		gh[0xf] = byte(g.bpr)
		gh[0x10] = byte(int8(-(g.w - g.advance) / 2)) // x offset: outline margin
		binary.LittleEndian.PutUint16(gh[0x16:], uint16(len(g.pixels)))
		body.Write(gh[:])
		body.Write(g.pixels)
	}
	return append(hdr.Bytes(), body.Bytes()...)
}

// assembleSeq: u32 offsets[3], u32 sizes[3], then the 3 sections.
func assembleSeq(b [3]layoutBuild) []byte {
	out := make([]byte, 24)
	off := 24
	for i := range b {
		binary.BigEndian.PutUint32(out[4*i:], uint32(off))
		binary.BigEndian.PutUint32(out[12+4*i:], uint32(len(b[i].seq)))
		off += len(b[i].seq)
	}
	for i := range b {
		out = append(out, b[i].seq...)
	}
	return out
}

// assembleJoyU2: "JOY-U2", 10 u32 offsets (info, lines/events x3, tail, end, 0).
func assembleJoyU2(b [3]layoutBuild, durationMS uint32, bpm uint16) []byte {
	if bpm == 0 {
		bpm = DefaultBPM
	}
	info := make([]byte, 36)
	binary.BigEndian.PutUint16(info, 33) // flags: every original has 33 (FESTA guide)
	for i := range 8 {
		binary.BigEndian.PutUint16(info[2+2*i:], 36) // empty strings
	}
	binary.BigEndian.PutUint32(info[20:], durationMS)
	// Tempo in BPM: Mii animation speed = rate * bpm / 120 (app.rpx 0x2100938);
	// 0 freezes the Miis in their bind pose (T-pose).
	binary.BigEndian.PutUint16(info[32:], bpm)
	parts := [][]byte{info, b[0].lines, b[0].events, b[1].lines, b[1].events, b[2].lines, b[2].events, make([]byte, 16)}

	out := make([]byte, 46)
	copy(out, "JOY-U2")
	off := 46
	for i, p := range parts {
		binary.BigEndian.PutUint32(out[6+4*i:], uint32(off))
		off += len(p)
	}
	binary.BigEndian.PutUint32(out[6+4*8:], uint32(off))
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}
