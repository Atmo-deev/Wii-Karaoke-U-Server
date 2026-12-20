// Copyright (c) 2026 Atmo
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package nexv2 runs the Wii Karaoke U NEX auth + secure servers on nex-go v2,
// validating the nex_token issued by the account server (or not at all with PN_WKU_LOCAL_MODE=1).
package nexv2

import (
	"encoding/hex"
	"os"
	"strings"

	"github.com/PretendoNetwork/plogger-go"

	"wii-karaoke-u-nex/internal/nexv2/database"
	"wii-karaoke-u-nex/internal/nexv2/globals"
	"wii-karaoke-u-nex/internal/nexv2/nex"
)

// Start reads the PN_WKU_* env (see .env.example), connects Postgres and
// launches both PRUDP servers in the background.
func Start() {
	globals.Logger = plogger.NewLogger()
	globals.LoadConfig()
	globals.Logger.Infof("[WKU] NEX %d.%d.%d legacySignature=%v structureHeader=%v", globals.NEXMajor, globals.NEXMinor, globals.NEXPatch, globals.LegacyConnectionSignature, globals.UseStructureHeader)

	if kerberos := strings.TrimSpace(os.Getenv("PN_WKU_KERBEROS_PASSWORD")); kerberos != "" {
		globals.KerberosPassword = kerberos
	}

	globals.LocalAuthMode = os.Getenv("PN_WKU_LOCAL_MODE") == "1"
	if globals.LocalAuthMode {
		globals.Logger.Warning("PN_WKU_LOCAL_MODE=1: login tokens are NOT validated")
	} else {
		var err error
		globals.NEXTokenAESKey, err = hex.DecodeString(os.Getenv("PN_WKU_NEX_TOKEN_AES_KEY"))
		if err != nil || len(globals.NEXTokenAESKey) != 32 {
			globals.Logger.Critical("PN_WKU_NEX_TOKEN_AES_KEY must be a 64-character hex AES-256 key")
			os.Exit(1)
		}
		globals.NEXPasswordSecret, err = hex.DecodeString(os.Getenv("PN_WKU_NEX_PASSWORD_SECRET"))
		if err != nil || len(globals.NEXPasswordSecret) < 32 {
			globals.Logger.Critical("PN_WKU_NEX_PASSWORD_SECRET must be at least 32 bytes as hex")
			os.Exit(1)
		}
	}

	globals.InitAccounts()
	database.ConnectPostgres()

	go nex.StartAuthenticationServer()
	go nex.StartSecureServer()
}
