// Copyright (c) 2026 Atmo
// SPDX-License-Identifier: AGPL-3.0-or-later

package db

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository provides data access for users, virtual tickets, songs, and scores.
type Repository struct {
	pool *pgxpool.Pool
}

// NewRepository creates a Repository backed by the given pgxpool.Pool.
func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

// EnsureUser upserts a user by PID and guarantees an unlimited karaoke pass exists.
func (r *Repository) EnsureUser(ctx context.Context, pid uint32, pnid, username string) (*User, error) {
	const q = `
		INSERT INTO users (pid, pnid, username)
		VALUES ($1, $2, $3)
		ON CONFLICT (pid) DO UPDATE
			SET pnid = COALESCE(NULLIF(EXCLUDED.pnid, ''), users.pnid),
			    username = COALESCE(NULLIF(EXCLUDED.username, ''), users.username)
		RETURNING pid, pnid, username, created_at`

	var u User
	var pid64 int64
	err := r.pool.QueryRow(ctx, q, int64(pid), pnid, username).Scan(
		&pid64, &u.PNID, &u.Username, &u.CreatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("upsert user: %w", err)
	}
	u.PID = uint32(pid64)

	if err := r.GrantUnlimitedPass(ctx, pid, "JOYSOUND_UNLIMITED_PASS"); err != nil {
		return nil, err
	}

	return &u, nil
}

// GrantUnlimitedPass ensures a user has an active unlimited ticket in the database.
func (r *Repository) GrantUnlimitedPass(ctx context.Context, pid uint32, itemCode string) error {
	const q = `
		INSERT INTO virtual_tickets (pid, item_code, is_unlimited, expires_at)
		VALUES ($1, $2, TRUE, $3)
		ON CONFLICT (pid, item_code) DO UPDATE
			SET is_unlimited = TRUE,
			    expires_at = EXCLUDED.expires_at`

	farFuture := time.Date(2099, 12, 31, 23, 59, 59, 0, time.UTC)
	if _, err := r.pool.Exec(ctx, q, int64(pid), itemCode, farFuture); err != nil {
		return fmt.Errorf("grant unlimited pass: %w", err)
	}
	return nil
}

// ListTickets returns all virtual tickets for a PID.
func (r *Repository) ListTickets(ctx context.Context, pid uint32) ([]VirtualTicket, error) {
	const q = `
		SELECT id, pid, item_code, is_unlimited, expires_at, granted_at
		FROM virtual_tickets
		WHERE pid = $1
		ORDER BY id ASC`

	rows, err := r.pool.Query(ctx, q, int64(pid))
	if err != nil {
		return nil, fmt.Errorf("list tickets: %w", err)
	}
	defer rows.Close()

	var tickets []VirtualTicket
	for rows.Next() {
		var t VirtualTicket
		var pid64 int64
		if err := rows.Scan(&t.ID, &pid64, &t.ItemCode, &t.IsUnlimited, &t.ExpiresAt, &t.GrantedAt); err != nil {
			return nil, fmt.Errorf("scan ticket: %w", err)
		}
		t.PID = uint32(pid64)
		tickets = append(tickets, t)
	}
	return tickets, rows.Err()
}

// ListSongs returns a paginated song catalog, optionally filtered by language or search query.
func (r *Repository) ListSongs(ctx context.Context, language, query string, limit, offset int) ([]Song, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}

	const q = `
		SELECT song_id, title, artist, language, genre, duration_sec, audio_path, lyrics_path, metadata, created_at
		FROM songs
		WHERE ($1 = '' OR language = $1)
		  AND ($2 = '' OR title ILIKE '%' || $2 || '%' OR artist ILIKE '%' || $2 || '%')
		ORDER BY song_id ASC
		LIMIT $3 OFFSET $4`

	rows, err := r.pool.Query(ctx, q, language, query, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("list songs: %w", err)
	}
	defer rows.Close()

	var songs []Song
	for rows.Next() {
		var s Song
		if err := rows.Scan(
			&s.SongID, &s.Title, &s.Artist, &s.Language, &s.Genre,
			&s.DurationSec, &s.AudioPath, &s.LyricsPath, &s.Metadata, &s.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan song: %w", err)
		}
		songs = append(songs, s)
	}
	return songs, rows.Err()
}

// UpsertSong inserts or updates a song entry in the catalog.
func (r *Repository) UpsertSong(ctx context.Context, s *Song) error {
	const q = `
		INSERT INTO songs (song_id, title, artist, language, genre, duration_sec, audio_path, lyrics_path, metadata)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (song_id) DO UPDATE
			SET title        = EXCLUDED.title,
			    artist       = EXCLUDED.artist,
			    language     = EXCLUDED.language,
			    genre        = EXCLUDED.genre,
			    duration_sec = EXCLUDED.duration_sec,
			    audio_path   = EXCLUDED.audio_path,
			    lyrics_path  = EXCLUDED.lyrics_path,
			    metadata     = EXCLUDED.metadata`

	meta := s.Metadata
	if len(meta) == 0 {
		meta = []byte("{}")
	}
	if _, err := r.pool.Exec(ctx, q,
		s.SongID, s.Title, s.Artist, s.Language, s.Genre,
		s.DurationSec, s.AudioPath, s.LyricsPath, meta,
	); err != nil {
		return fmt.Errorf("upsert song %d: %w", s.SongID, err)
	}
	return nil
}

// GetSong fetches a single song by its ID.
func (r *Repository) GetSong(ctx context.Context, songID int64) (*Song, error) {
	const q = `
		SELECT song_id, title, artist, language, genre, duration_sec, audio_path, lyrics_path, metadata, created_at
		FROM songs
		WHERE song_id = $1`

	var s Song
	err := r.pool.QueryRow(ctx, q, songID).Scan(
		&s.SongID, &s.Title, &s.Artist, &s.Language, &s.Genre,
		&s.DurationSec, &s.AudioPath, &s.LyricsPath, &s.Metadata, &s.CreatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("get song %d: %w", songID, err)
	}
	return &s, nil
}

// RecordScore inserts a new karaoke score for a user and song.
func (r *Repository) RecordScore(ctx context.Context, pid uint32, songID int64, score int) error {
	const q = `INSERT INTO scores (pid, song_id, score) VALUES ($1, $2, $3)`
	if _, err := r.pool.Exec(ctx, q, int64(pid), songID, score); err != nil {
		return fmt.Errorf("record score: %w", err)
	}
	return nil
}

// TopScores returns the top scores for a given song.
func (r *Repository) TopScores(ctx context.Context, songID int64, limit int) ([]Score, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	const q = `
		SELECT id, pid, song_id, score, recorded_at
		FROM scores
		WHERE song_id = $1
		ORDER BY score DESC, recorded_at ASC
		LIMIT $2`

	rows, err := r.pool.Query(ctx, q, songID, limit)
	if err != nil {
		return nil, fmt.Errorf("top scores: %w", err)
	}
	defer rows.Close()

	var scores []Score
	for rows.Next() {
		var sc Score
		var pid64 int64
		if err := rows.Scan(&sc.ID, &pid64, &sc.SongID, &sc.Score, &sc.RecordedAt); err != nil {
			return nil, fmt.Errorf("scan score: %w", err)
		}
		sc.PID = uint32(pid64)
		scores = append(scores, sc)
	}
	return scores, rows.Err()
}
