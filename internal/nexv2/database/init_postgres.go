// Copyright (c) 2026 Atmo
// SPDX-License-Identifier: AGPL-3.0-or-later

package database

import (
	"os"

	"wii-karaoke-u-nex/internal/nexv2/globals"
)

// initPostgres creates the wku_* leaderboard tables. Every statement is
// idempotent, so it is safe to run on every start.
func initPostgres() {
	mustExec := func(label, query string) {
		if _, err := Postgres.Exec(query); err != nil {
			globals.Logger.Criticalf("%s: %s", label, err.Error())
			os.Exit(1)
		}
	}

	// --- Ranking (leaderboards) --------------------------------------------
	mustExec("wku_rankings", `CREATE TABLE IF NOT EXISTS wku_rankings (
		owner_pid   bigint,
		unique_id   bigint,
		category    bigint,
		score       bigint,
		order_by    smallint,
		update_mode smallint,
		groups      bytea,
		param       bigint,
		updated_at  bigint,
		PRIMARY KEY (unique_id, owner_pid, category)
	)`)

	mustExec("wku_ranking_categories", `CREATE TABLE IF NOT EXISTS wku_ranking_categories (
		category   bigint PRIMARY KEY,
		order_by   smallint NOT NULL CHECK (order_by IN (0, 1)),
		created_at bigint NOT NULL
	)`)

	mustExec("wku_common_datas", `CREATE TABLE IF NOT EXISTS wku_common_datas (
		unique_id   bigint,
		owner_pid   bigint,
		common_data bytea,
		updated_at  bigint,
		PRIMARY KEY (unique_id, owner_pid)
	)`)

	mustExec("wku ranking indexes", `
		CREATE INDEX IF NOT EXISTS wku_rankings_category_score_idx
			ON wku_rankings (category, score, updated_at);
		CREATE INDEX IF NOT EXISTS wku_rankings_owner_category_idx
			ON wku_rankings (owner_pid, category);
		CREATE INDEX IF NOT EXISTS wku_common_datas_owner_updated_idx
			ON wku_common_datas (owner_pid, updated_at DESC)
	`)

	globals.Logger.Success("Postgres schema ready (ranking only)")
}
