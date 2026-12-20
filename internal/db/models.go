// Copyright (c) 2026 Atmo
// SPDX-License-Identifier: AGPL-3.0-or-later

package db

import (
	"encoding/json"
	"time"
)

// User represents a Wii U / Pretendo account mapped by PID.
type User struct {
	PID       uint32    `json:"pid"`
	PNID      string    `json:"pnid"`
	Username  string    `json:"username"`
	CreatedAt time.Time `json:"created_at"`
}

// VirtualTicket represents a server-granted karaoke pass (unlimited by default on private servers).
type VirtualTicket struct {
	ID          int       `json:"id"`
	PID         uint32    `json:"pid"`
	ItemCode    string    `json:"item_code"`
	IsUnlimited bool      `json:"is_unlimited"`
	ExpiresAt   time.Time `json:"expires_at"`
	GrantedAt   time.Time `json:"granted_at"`
}

// Song represents a track in the JOYSOUND catalog.
type Song struct {
	SongID      int64           `json:"song_id"`
	Title       string          `json:"title"`
	Artist      string          `json:"artist"`
	Language    string          `json:"language"`
	Genre       string          `json:"genre"`
	DurationSec int             `json:"duration_sec"`
	AudioPath   string          `json:"audio_path"`
	LyricsPath  string          `json:"lyrics_path"`
	Metadata    json.RawMessage `json:"metadata"`
	CreatedAt   time.Time       `json:"created_at"`
}

// Score represents a player's recorded score for a song.
type Score struct {
	ID         int       `json:"id"`
	PID        uint32    `json:"pid"`
	SongID     int64     `json:"song_id"`
	Score      int       `json:"score"`
	RecordedAt time.Time `json:"recorded_at"`
}
