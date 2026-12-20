// Copyright (c) 2026 Atmo
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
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

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	subcmd := os.Args[1]
	args := os.Args[2:]

	switch subcmd {
	case "convert-audio":
		runConvertAudio(args)
	case "pack-ujk":
		runPackUJK(args)
	case "convert-lrc":
		runConvertLRC(args)
	case "build-track":
		runBuildTrack(args)
	case "index":
		runIndex(args)
	default:
		printUsage()
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Println(`wku-tool - Wii Karaoke U media converter & catalog indexer

Subcommands:
  convert-audio  -in <input.mp3> -out <output.bin> [-lrc <input.lrc>] [-bpm 120] [-raw]
  pack-ujk       -in <input.adts> -out <output.bin> [-lrc <input.lrc>] [-bpm 120]
  convert-lrc    -in <input.lrc> -out <output.bin>
  build-track    -id <song_id> -mp3 <input.mp3> [-lrc <input.lrc>] [-bpm 120] [-out <output.bin>] [-title ...] [-artist ...] [-lang en] [-genre Pop] [-no-db]
  index          -dir <folder> [-start-id 200001] [-lang en] [-genre Pop]`)
}

func runConvertAudio(args []string) {
	fs := flag.NewFlagSet("convert-audio", flag.ExitOnError)
	in := fs.String("in", "", "Input MP3/audio file")
	out := fs.String("out", "", "Output UJK0 audio .bin file (or raw ADTS with -raw)")
	lrcPath := fs.String("lrc", "", "Optional input .lrc file")
	bpm := fs.Int("bpm", 0, "Tempo in BPM (defaults to LRC [bpm:] or 120)")
	raw := fs.Bool("raw", false, "Write raw AAC ADTS instead of UJK0 container")
	_ = fs.Parse(args)

	if *in == "" || *out == "" {
		log.Fatal("convert-audio requires -in and -out")
	}
	var err error
	if *raw {
		err = media.ConvertMP3ToADTSBin(*in, *out)
	} else {
		var opts media.UJK0Options
		if *lrcPath != "" {
			lrc, parseErr := media.ParseLRC(*lrcPath)
			if parseErr != nil {
				log.Fatalf("parse lrc: %v", parseErr)
			}
			opts.Lyrics = lrc.Lines
			opts.BPM = lrc.BPM
		}
		if *bpm > 0 && *bpm <= 65535 {
			opts.BPM = uint16(*bpm)
		}
		err = media.ConvertMP3ToUJK0BinWithOptions(*in, *out, opts)
	}
	if err != nil {
		log.Fatalf("convert-audio: %v", err)
	}
	log.Printf("Converted audio: %s -> %s", *in, *out)
}

func runPackUJK(args []string) {
	fs := flag.NewFlagSet("pack-ujk", flag.ExitOnError)
	in := fs.String("in", "", "Input raw AAC ADTS file")
	out := fs.String("out", "", "Output UJK0 .bin file")
	lrcPath := fs.String("lrc", "", "Optional input .lrc file")
	bpm := fs.Int("bpm", 0, "Tempo in BPM (defaults to LRC [bpm:] or 120)")
	_ = fs.Parse(args)

	if *in == "" || *out == "" {
		log.Fatal("pack-ujk requires -in and -out")
	}
	var opts media.UJK0Options
	if *lrcPath != "" {
		lrc, err := media.ParseLRC(*lrcPath)
		if err != nil {
			log.Fatalf("parse lrc: %v", err)
		}
		opts.Lyrics = lrc.Lines
		opts.BPM = lrc.BPM
	}
	if *bpm > 0 && *bpm <= 65535 {
		opts.BPM = uint16(*bpm)
	}
	if err := media.WrapADTSFileAsUJK0WithOptions(*in, *out, opts); err != nil {
		log.Fatalf("pack-ujk: %v", err)
	}
	log.Printf("Packaged UJK0: %s -> %s", *in, *out)
}

func runConvertLRC(args []string) {
	fs := flag.NewFlagSet("convert-lrc", flag.ExitOnError)
	in := fs.String("in", "", "Input .lrc file")
	out := fs.String("out", "", "Output lyrics .bin file")
	_ = fs.Parse(args)

	if *in == "" || *out == "" {
		log.Fatal("convert-lrc requires -in and -out")
	}
	lrc, err := media.ParseLRC(*in)
	if err != nil {
		log.Fatalf("parse lrc: %v", err)
	}
	if err := media.EncodeLyricsBin(lrc, *out); err != nil {
		log.Fatalf("encode lyrics: %v", err)
	}
	log.Printf("Converted lyrics (%d lines): %s -> %s", len(lrc.Lines), *in, *out)
}

func runBuildTrack(args []string) {
	fs := flag.NewFlagSet("build-track", flag.ExitOnError)
	id := fs.Int64("id", 0, "Numeric song_id")
	mp3Path := fs.String("mp3", "", "Input MP3 file")
	lrcPath := fs.String("lrc", "", "Optional input .lrc file")
	bpm := fs.Int("bpm", 0, "Tempo in BPM (defaults to LRC [bpm:] or 120)")
	outPath := fs.String("out", "", "Optional custom output .bin path (skips default assets/audio/<id>.bin)")
	title := fs.String("title", "", "Song title (defaults to LRC [ti:] or filename)")
	artist := fs.String("artist", "", "Artist name (defaults to LRC [ar:] or 'Unknown')")
	lang := fs.String("lang", "", "Language code (defaults to LRC [la:] or 'en')")
	genre := fs.String("genre", "Pop", "Genre")
	noDB := fs.Bool("no-db", false, "Skip PostgreSQL indexing (only write .bin files)")
	_ = fs.Parse(args)

	if *mp3Path == "" || (*id <= 0 && *outPath == "") {
		log.Fatal("build-track requires -mp3 and either -id (>0) or -out")
	}

	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	var bpmVal uint16
	if *bpm > 0 && *bpm <= 65535 {
		bpmVal = uint16(*bpm)
	}

	song, err := processTrack(cfg, *id, *mp3Path, *lrcPath, *outPath, bpmVal, *title, *artist, *lang, *genre)
	if err != nil {
		log.Fatalf("build-track: %v", err)
	}

	if *noDB || *outPath != "" {
		log.Printf("Built track %d (%s - %s, BPM=%d) without DB indexing", song.SongID, song.Artist, song.Title, effectiveBPM(bpmVal))
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("connect postgres: %v", err)
	}
	defer pool.Close()

	repo := db.NewRepository(pool)
	if err := repo.UpsertSong(ctx, song); err != nil {
		log.Fatalf("upsert song: %v", err)
	}
	log.Printf("Indexed song %d: %q by %q (%ds)", song.SongID, song.Title, song.Artist, song.DurationSec)
}

func runIndex(args []string) {
	fs := flag.NewFlagSet("index", flag.ExitOnError)
	dir := fs.String("dir", "", "Directory containing .mp3 (and matching .lrc) files")
	startID := fs.Int64("start-id", 200001, "Starting song_id for filenames without numeric prefix")
	lang := fs.String("lang", "en", "Default language")
	genre := fs.String("genre", "Pop", "Default genre")
	_ = fs.Parse(args)

	if *dir == "" {
		log.Fatal("index requires -dir")
	}

	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	entries, err := os.ReadDir(*dir)
	if err != nil {
		log.Fatalf("read dir %s: %v", *dir, err)
	}

	var mp3Files []string
	for _, e := range entries {
		if !e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), ".mp3") {
			mp3Files = append(mp3Files, e.Name())
		}
	}
	sort.Strings(mp3Files)

	if len(mp3Files) == 0 {
		log.Printf("No .mp3 files found in %s", *dir)
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("connect postgres: %v", err)
	}
	defer pool.Close()

	repo := db.NewRepository(pool)
	nextID := *startID

	for _, name := range mp3Files {
		base := strings.TrimSuffix(name, filepath.Ext(name))
		mp3Path := filepath.Join(*dir, name)
		lrcPath := filepath.Join(*dir, base+".lrc")
		if _, err := os.Stat(lrcPath); err != nil {
			lrcPath = ""
		}

		songID, err := strconv.ParseInt(base, 10, 64)
		if err != nil || songID <= 0 {
			songID = nextID
			nextID++
		}

		song, err := processTrack(cfg, songID, mp3Path, lrcPath, "", 0, "", "", *lang, *genre)
		if err != nil {
			log.Printf("[WARN] Skipping %s: %v", name, err)
			continue
		}
		if err := repo.UpsertSong(ctx, song); err != nil {
			log.Printf("[WARN] DB upsert failed for %s: %v", name, err)
			continue
		}
		log.Printf("[OK] Indexed song_id=%d title=%q artist=%q", song.SongID, song.Title, song.Artist)
	}
}

func effectiveBPM(bpm uint16) uint16 {
	if bpm == 0 {
		return media.DefaultBPM
	}
	return bpm
}

func processTrack(
	cfg *config.Config,
	songID int64,
	mp3Path, lrcPath, customOut string,
	bpm uint16,
	title, artist, lang, genre string,
) (*db.Song, error) {
	audioRel := fmt.Sprintf("audio/%d.bin", songID)
	lyricsRel := fmt.Sprintf("lyrics/%d.bin", songID)
	audioDst := filepath.Join(cfg.AssetsDir, audioRel)
	if customOut != "" {
		audioDst = customOut
	}

	var lrc *media.LRCFile
	if lrcPath != "" {
		var err error
		lrc, err = media.ParseLRC(lrcPath)
		if err != nil {
			return nil, err
		}
	} else {
		lrc = &media.LRCFile{Language: "en"}
	}

	if bpm == 0 {
		bpm = lrc.BPM
	}
	bpm = effectiveBPM(bpm)

	if err := media.ConvertMP3ToUJK0BinWithOptions(mp3Path, audioDst, media.UJK0Options{
		Lyrics: lrc.Lines,
		BPM:    bpm,
	}); err != nil {
		return nil, err
	}

	if title == "" {
		if lrc.Title != "" {
			title = lrc.Title
		} else {
			base := filepath.Base(mp3Path)
			title = strings.TrimSuffix(base, filepath.Ext(base))
		}
	}
	if artist == "" {
		if lrc.Artist != "" {
			artist = lrc.Artist
		} else {
			artist = "Unknown Artist"
		}
	}
	if lang == "" {
		if lrc.Language != "" {
			lang = lrc.Language
		} else {
			lang = "en"
		}
	}

	dur := media.ProbeDurationSec(mp3Path)
	metaBytes, _ := json.Marshal(map[string]any{
		"source_mp3":  filepath.Base(mp3Path),
		"lyric_lines": len(lrc.Lines),
		"bpm":         bpm,
		"codec":       "ujk0_aac_adts",
	})

	return &db.Song{
		SongID:      songID,
		Title:       title,
		Artist:      artist,
		Language:    lang,
		Genre:       genre,
		DurationSec: dur,
		AudioPath:   audioRel,
		LyricsPath:  lyricsRel,
		Metadata:    metaBytes,
	}, nil
}
