# JOY-U2 lyrics — RE notes (Wii Karaoke U EUR v48 app.rpx)

All header/record values are big-endian (reader 0x2018e00, flag != 0).

## Container (0x20962a0)
`"JOY-U2"` → version 5, then 10 × u32 offsets (relative to the JOY-U2 start):
`info, linesTV, eventsTV, linesGP, eventsGP, linesLarge, eventsLarge, tail, ?, ?`
- info → 0x2096b44, lines → 0x2097ebc, events → 0x20974a8 (parsed twice: +0x154/+0x1c0, two channels),
  tail → 0x2096e24 (v5 branch 0x2096fc0), length = total − off[7].

## info (0x2096b44)
- u16 flags (doc: 33), u16 s[8] string offsets (relative to info start); string i length = s[i+1]−s[i],
  string 5 runs to the end of the section. Doc: title, artist, title kana, artist kana, then empty.
- then: u16, u32 (friend: duration ms), u32, s8 (stored negated unless 0x7f), u8, u16, u16, u16 n, n × u8.
- so with n = 0 the strings start at offset 36. Strings: full-width Shift-JIS.
- flags: originals use 33. **u16 at section offset 32 (+0x50) = BPM**: Mii animation rate = x * BPM / 120
  (0x2100938); BPM 0 leaves the Miis in T-pose.

## lines (0x2097ebc)
- 15 × u16 palette (RGB555 as seen on Cemu, game ORs 0x8000).
- col[4] = palette indexes: fill before wipe, fill after, outline before, outline after.
- x: the renderer subtracts a screen centre (0x20C5604: 1280/2 in one mode, else 720/2); TV layout uses 360.
- records until section end, each:
  `u16 len (whole record), s16 wipe, s16 x, s16 y, u8 col[4], s16 rightX, s16 f,
   u16 n, n × {u8 ?, u16 glyph}, u16 nruby, nruby × {u16 k, s16 x, k × u16 glyph}`
- renderer (0x20bfb94) skips records whose wipe field is −1 or 0xff; 0 / 1 select the channel.

## events (0x20974a8, play 0x20fb934, dispatch table 0x1001B4D0 [16-byte entries])
- `VLQ delta-ms` (MIDI style, 7 bits, high bit = more), `u8 L` (= 1 + payload len), `u8 type`, payload.
- 18 / 17 (no payload): emitted at start / end by the generator (18 resets the lyric display, 0x20C2224).
- 04 title off, 06 n show next n phrases, 05 n clear oldest n.
- 0C v: start next phrase's wipe at v px/s (0x20bfd4c); 0D v: set wipe speed v px/s (0x20bfd9c).
- 00 v / 01 v: same as 0C / 0D with v × 10 px/s (0x20bfc94 / 0x20bfcf0).

## glyphs (seq) (0x20C1F00, 0x2095F00, 0x2095F78, blit 0x20C6708)
- u32 offsets[3], u32 sizes[3] (one section per layout), then the sections.
- section: 20-byte header {u32 ?, u32 a, u32 b, ?, ?}; the first a+b bytes (incl. header) are the table;
  glyph i offset = u32 at section + 0x14 + 4i (absolute in the section).
- glyph: 24-byte header + pixels. +8 u16 code (0xF8xx skipped), +0xa s8 advance, +0xd u8 height,
  +0xf u8 bytes/row (width = 2x), +0x10 s8 x offset, +0x12 s8 y offset, +0x16 u16 LE pixel byte count.
- pixels: 4 bits, high nibble first; 0 fill, E outline, F transparent.

## tail (0x2096FC0)
u16, u16 n, 3 × u32, n × {u32 off, u32 off, 8 × u8}: archive of blobs. No reader found in the game; 16 zero bytes work.
