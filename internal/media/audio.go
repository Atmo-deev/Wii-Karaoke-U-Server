// Copyright (c) 2026 Atmo
// SPDX-License-Identifier: AGPL-3.0-or-later

package media

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// ConvertMP3ToADTSBin transcodes any ffmpeg-readable audio into AAC-LC ADTS the
// way the app's decoder needs it (FESTA guide 4.2): 44.1 kHz stereo, PNS off,
// no "Lavc" tag, every frame < 640 bytes. ffmpeg's native encoder makes a few
// oversized burst frames at any bitrate, so the Windows Media Foundation
// encoder (aac_mf, CBR: max 602 bytes at 128k) is tried first.
// The MPEG-2 ID bit is set later by MPEG2ADTS when the UJK0 is built.
func ConvertMP3ToADTSBin(srcPath, dstPath string) error {
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return fmt.Errorf("create output dir: %w", err)
	}

	var lastErr error
	for _, enc := range [][]string{
		{"-c:a", "aac_mf", "-b:a", "128k"},
		{"-c:a", "aac_mf", "-b:a", "96k"},
		{"-c:a", "aac", "-aac_coder", "fast", "-aac_pns", "0", "-b:a", "96k"},
		{"-c:a", "aac", "-aac_coder", "fast", "-aac_pns", "0", "-b:a", "64k"},
	} {
		args := append([]string{"-y", "-i", srcPath, "-vn"}, enc...)
		args = append(args, "-ar", "44100", "-ac", "2", "-flags:a", "+bitexact", "-f", "adts", dstPath)
		if out, err := exec.Command("ffmpeg", args...).CombinedOutput(); err != nil {
			lastErr = fmt.Errorf("ffmpeg %v failed: %w\n%s", enc, err, string(out))
			continue // aac_mf only exists on Windows builds
		}
		adts, err := os.ReadFile(dstPath)
		if err != nil {
			return err
		}
		if _, maxFrame := MPEG2ADTS(adts); maxFrame < maxADTSFrame {
			return nil
		}
	}
	if lastErr != nil {
		return lastErr
	}
	return fmt.Errorf("could not keep every AAC frame under %d bytes", maxADTSFrame)
}

// ProbeDurationSec returns the rounded audio duration in seconds using ffprobe, or 0 if unavailable.
func ProbeDurationSec(srcPath string) int {
	cmd := exec.Command(
		"ffprobe",
		"-v", "error",
		"-show_entries", "format=duration",
		"-of", "default=noprint_wrappers=1:nokey=1",
		srcPath,
	)
	out, err := cmd.Output()
	if err != nil {
		return 0
	}
	sec, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if err != nil {
		return 0
	}
	return int(sec + 0.5)
}
