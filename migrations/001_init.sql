-- Copyright (c) 2026 Atmo
-- SPDX-License-Identifier: AGPL-3.0-or-later

-- Initial schema for Wii Karaoke U by JOYSOUND private server

CREATE TABLE IF NOT EXISTS users (
    pid         BIGINT PRIMARY KEY,
    pnid        TEXT NOT NULL DEFAULT '',
    username    TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS virtual_tickets (
    id           SERIAL PRIMARY KEY,
    pid          BIGINT NOT NULL REFERENCES users(pid) ON DELETE CASCADE,
    item_code    TEXT NOT NULL,
    is_unlimited BOOLEAN NOT NULL DEFAULT TRUE,
    expires_at   TIMESTAMPTZ NOT NULL DEFAULT '2099-12-31T23:59:59Z',
    granted_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (pid, item_code)
);

CREATE TABLE IF NOT EXISTS songs (
    song_id      BIGINT PRIMARY KEY,
    title        TEXT NOT NULL,
    artist       TEXT NOT NULL,
    language     TEXT NOT NULL DEFAULT 'en',
    genre        TEXT NOT NULL DEFAULT '',
    duration_sec INT NOT NULL DEFAULT 0,
    audio_path   TEXT NOT NULL,
    lyrics_path  TEXT NOT NULL,
    metadata     JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_songs_title ON songs (title);
CREATE INDEX IF NOT EXISTS idx_songs_artist ON songs (artist);
CREATE INDEX IF NOT EXISTS idx_songs_language ON songs (language);

CREATE TABLE IF NOT EXISTS scores (
    id          SERIAL PRIMARY KEY,
    pid         BIGINT NOT NULL REFERENCES users(pid) ON DELETE CASCADE,
    song_id     BIGINT NOT NULL REFERENCES songs(song_id) ON DELETE CASCADE,
    score       INT NOT NULL,
    recorded_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_scores_song_top ON scores (song_id, score DESC);

-- Seed sample song entry for local testing
INSERT INTO songs (song_id, title, artist, language, genre, duration_sec, audio_path, lyrics_path, metadata)
VALUES (
    100001,
    'Sample Karaoke Track',
    'JOYSOUND Test Artist',
    'ja',
    'J-Pop',
    210,
    'audio/100001.bin',
    'lyrics/100001.bin',
    '{"bpm": 128, "sample": true}'::jsonb
)
ON CONFLICT (song_id) DO NOTHING;
