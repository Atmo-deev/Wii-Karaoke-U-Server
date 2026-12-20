// Copyright (c) 2026 Atmo
// SPDX-License-Identifier: AGPL-3.0-or-later

package globals

import (
	"fmt"
	"os"
	"strings"
)

// NEX configuration for "Wii Karaoke U by JOYSOUND" (Wii U, 2013).
//
// Read from the retail executable (app.rpx, EUR title 0005000010149600):
//   - access key: only UTF-16BE 8-hex literal in .rodata (0x1001fda8)
//   - NEX libraries: "[SDK+Nintendo:NEX_3_4_0WAHJ]", NEX_RK_3_4_0 (Ranking),
//     NEX_UT_3_4_0 (Utility / AcquireNexUniqueId). No ServiceItem: tickets are WAHP.
//   - game server ID 10100d01 (from AcquireNexServiceToken in the Cemu log).
const (
	AccessKey    = "dfc5a4ac"
	GameServerID = "10100d01"
)

// NEX 3.4.x titles need the legacy connection signature (see trine2 / sochi).
// Env overrides:
//
//	PN_WKU_NEX_VERSION=3.4.0
//	PN_WKU_LEGACY_SIGNATURE=0|1
//	PN_WKU_STRUCTURE_HEADER=0|1
var (
	NEXMajor, NEXMinor, NEXPatch uint32 = 3, 4, 0

	LegacyConnectionSignature = true
	UseStructureHeader        = false
)

// LoadConfig applies the env overrides; called from nexv2.Start after .env is loaded.
func LoadConfig() {
	if v := strings.TrimSpace(os.Getenv("PN_WKU_NEX_VERSION")); v != "" {
		var a, b, c uint32
		if n, _ := fmt.Sscanf(v, "%d.%d.%d", &a, &b, &c); n == 3 {
			NEXMajor, NEXMinor, NEXPatch = a, b, c
		}
	}
	if v := os.Getenv("PN_WKU_LEGACY_SIGNATURE"); v != "" {
		LegacyConnectionSignature = v == "1"
	}
	if v := os.Getenv("PN_WKU_STRUCTURE_HEADER"); v != "" {
		UseStructureHeader = v == "1"
	}
}
