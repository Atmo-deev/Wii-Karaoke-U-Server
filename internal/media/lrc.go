// Copyright (c) 2026 Atmo
// SPDX-License-Identifier: AGPL-3.0-or-later

package media

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// LyricLine represents a single synchronized lyric line.
type LyricLine struct {
	StartMS    uint32
	DurationMS uint32
	Text       string
}

// LRCFile holds parsed metadata and timed lyric lines from a .lrc file.
type LRCFile struct {
	Title    string
	Artist   string
	Album    string
	Language string
	BPM      uint16
	OffsetMS int
	Lines    []LyricLine
}

var (
	lrcTagRe  = regexp.MustCompile(`^\[([a-zA-Z]+):(.*)\]$`)
	lrcTimeRe = regexp.MustCompile(`\[(\d{1,3}):(\d{2})(?:[.:](\d{1,3}))?\]`)
)

// ParseLRC reads and parses a standard .lrc file.
func ParseLRC(path string) (*LRCFile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read lrc: %w", err)
	}
	// Strip UTF-8 BOM if present
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	// Normalize CRLF and standalone CR (classic Mac) line endings to LF
	data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	data = bytes.ReplaceAll(data, []byte("\r"), []byte("\n"))

	lrc := &LRCFile{Language: "en"}
	scanner := bufio.NewScanner(bytes.NewReader(data))

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}

		// Metadata tags like [ti:Title], [ar:Artist], [offset:500]
		if !lrcTimeRe.MatchString(line) {
			if m := lrcTagRe.FindStringSubmatch(line); m != nil {
				key := strings.ToLower(strings.TrimSpace(m[1]))
				val := strings.TrimSpace(m[2])
				switch key {
				case "ti":
					lrc.Title = val
				case "ar":
					lrc.Artist = val
				case "al":
					lrc.Album = val
				case "la":
					lrc.Language = val
				case "bpm":
					if v, err := strconv.ParseFloat(val, 64); err == nil && v > 0 && v <= 65535 {
						lrc.BPM = uint16(v + 0.5)
					}
				case "offset":
					if off, err := strconv.Atoi(val); err == nil {
						lrc.OffsetMS = off
					}
				}
			}
			continue
		}

		// Timed lyric line (supports multiple timestamps per line)
		matches := lrcTimeRe.FindAllStringSubmatchIndex(line, -1)
		if len(matches) == 0 {
			continue
		}
		lastEnd := matches[len(matches)-1][1]
		text := strings.TrimSpace(line[lastEnd:])

		for _, idx := range matches {
			sub := lrcTimeRe.FindStringSubmatch(line[idx[0]:idx[1]])
			minVal, _ := strconv.Atoi(sub[1])
			secVal, _ := strconv.Atoi(sub[2])
			msVal := 0
			if sub[3] != "" {
				frac := sub[3]
				v, _ := strconv.Atoi(frac)
				switch len(frac) {
				case 1:
					msVal = v * 100
				case 2:
					msVal = v * 10
				default:
					msVal = v
				}
			}

			totalMS := minVal*60*1000 + secVal*1000 + msVal + lrc.OffsetMS
			if totalMS < 0 {
				totalMS = 0
			}
			lrc.Lines = append(lrc.Lines, LyricLine{
				StartMS: uint32(totalMS),
				Text:    text,
			})
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("scan lrc: %w", err)
	}

	sort.Slice(lrc.Lines, func(i, j int) bool {
		return lrc.Lines[i].StartMS < lrc.Lines[j].StartMS
	})

	for i := range lrc.Lines {
		if i+1 < len(lrc.Lines) {
			lrc.Lines[i].DurationMS = lrc.Lines[i+1].StartMS - lrc.Lines[i].StartMS
		} else {
			lrc.Lines[i].DurationMS = 4000
		}
	}

	return lrc, nil
}

// EncodeLyricsBin writes parsed LRC lines into a big-endian binary .bin file.
// Format:
//   Magic (4 bytes): "WKLY"
//   Version (uint16 BE): 1
//   LineCount (uint16 BE)
//   Entries[LineCount]:
//     StartMS    (uint32 BE)
//     DurationMS (uint32 BE)
//     TextLen    (uint16 BE)
//     Text       (UTF-8 bytes)
func EncodeLyricsBin(lrc *LRCFile, dstPath string) error {
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return fmt.Errorf("create output dir: %w", err)
	}

	var buf bytes.Buffer
	buf.WriteString("WKLY")
	_ = binary.Write(&buf, binary.BigEndian, uint16(1))
	_ = binary.Write(&buf, binary.BigEndian, uint16(len(lrc.Lines)))

	for _, ln := range lrc.Lines {
		textBytes := []byte(ln.Text)
		if len(textBytes) > 0xFFFF {
			textBytes = textBytes[:0xFFFF]
		}
		_ = binary.Write(&buf, binary.BigEndian, ln.StartMS)
		_ = binary.Write(&buf, binary.BigEndian, ln.DurationMS)
		_ = binary.Write(&buf, binary.BigEndian, uint16(len(textBytes)))
		buf.Write(textBytes)
	}

	if err := os.WriteFile(dstPath, buf.Bytes(), 0o644); err != nil {
		return fmt.Errorf("write lyrics bin: %w", err)
	}
	return nil
}
