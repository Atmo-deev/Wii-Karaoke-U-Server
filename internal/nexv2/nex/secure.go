// Copyright (c) 2026 Atmo
// SPDX-License-Identifier: AGPL-3.0-or-later

package nex

import (
	"fmt"
	"os"
	"strconv"
	"sync/atomic"
	"time"

	nex "github.com/PretendoNetwork/nex-go/v2"
	common_ranking "github.com/PretendoNetwork/nex-protocols-common-go/v2/ranking"
	common_secure "github.com/PretendoNetwork/nex-protocols-common-go/v2/secure-connection"
	common_utility "github.com/PretendoNetwork/nex-protocols-common-go/v2/utility"
	ranking "github.com/PretendoNetwork/nex-protocols-go/v2/ranking"
	utility "github.com/PretendoNetwork/nex-protocols-go/v2/utility"
	secure "github.com/PretendoNetwork/nex-protocols-go/v2/secure-connection"
	"wii-karaoke-u-nex/internal/nexv2/database"
	"wii-karaoke-u-nex/internal/nexv2/globals"
)

// ponytail: in-memory counter seeded from the clock; move to a Postgres sequence if IDs must survive clock rollback.
var nextUniqueID = func() *atomic.Uint64 { var n atomic.Uint64; n.Store(uint64(time.Now().UnixNano())); return &n }()

var SecureServer *nex.PRUDPServer
var SecureEndpoint *nex.PRUDPEndPoint

func StartSecureServer() {
	SecureServer = nex.NewPRUDPServer()

	// See authentication.go.
	SecureServer.PRUDPV1Settings.LegacyConnectionSignature = globals.LegacyConnectionSignature

	SecureEndpoint = nex.NewPRUDPEndPoint(1)
	SecureEndpoint.IsSecureEndPoint = true
	SecureEndpoint.ServerAccount = globals.SecureServerAccount
	SecureEndpoint.AccountDetailsByPID = globals.AccountDetailsByPID
	SecureEndpoint.AccountDetailsByUsername = globals.AccountDetailsByUsername
	SecureServer.BindPRUDPEndPoint(SecureEndpoint)

	SecureServer.LibraryVersions.SetDefault(nex.NewLibraryVersion(int(globals.NEXMajor), int(globals.NEXMinor), int(globals.NEXPatch)))
	SecureServer.AccessKey = globals.AccessKey
	// See authentication.go.
	SecureServer.ByteStreamSettings.UseStructureHeader = globals.UseStructureHeader

	SecureEndpoint.OnData(func(packet nex.PacketInterface) {
		request := packet.RMCMessage()
		if request == nil {
			return
		}
		pid := uint64(packet.Sender().PID())
		fmt.Printf("[WKU Secure] PID=%d protocol=0x%02X method=0x%02X\n", pid, request.ProtocolID, request.MethodID)
	})

	SecureEndpoint.OnConnectionEnded(func(connection *nex.PRUDPConnection) {
		fmt.Printf("[WKU Secure] PID=%d disconnected\n", uint64(connection.PID()))
	})

	registerSecureServerProtocols()

	port, _ := strconv.Atoi(os.Getenv("PN_WKU_SECURE_PORT"))
	globals.Logger.Successf("[WKU] Secure server listening on UDP %d", port)
	SecureServer.Listen(port)
}

// registerSecureServerProtocols: the NEX clients the game links (recovered
// from Game.rpx, see RECON.md) are SecureConnection and Ranking, plus
// AccountManagement/Health/Monitoring/Notification housekeeping. Unlike Angry
// Birds, Wii Karaoke U links NEX_UT and calls AcquireNexUniqueId before it
// sends ranking common data (cTaskNetworkGetNEXUniqueId).
func registerSecureServerProtocols() {
	secureProtocol := secure.NewProtocol()
	SecureEndpoint.RegisterServiceProtocol(secureProtocol)
	secureCommon := common_secure.NewCommonProtocol(secureProtocol)
	secureCommon.EnableInsecureRegister()
	secureCommon.CreateReportDBRecord = database.CreateReportDBRecord

	utilityProtocol := utility.NewProtocol()
	SecureEndpoint.RegisterServiceProtocol(utilityProtocol)
	common_utility.NewCommonProtocol(utilityProtocol).GenerateNEXUniqueID = func() uint64 { return nextUniqueID.Add(1) }

	rankingProtocol := ranking.NewProtocol()
	SecureEndpoint.RegisterServiceProtocol(rankingProtocol)
	rankingCommon := common_ranking.NewCommonProtocol(rankingProtocol)
	rankingProtocol.SetHandlerGetStats(getStats)
	rankingCommon.GetRankingsAndCountByCategoryAndRankingOrderParam = database.WKUGetRankingsAndCountByCategoryAndRankingOrderParam
	rankingCommon.GetRankingsByMode = database.WKUGetRankings
	rankingCommon.GetCommonData = database.WKUGetCommonData
	rankingCommon.UploadCommonData = database.WKUUploadCommonData
	rankingCommon.InsertRankingByPIDAndRankingScoreData = database.WKUInsertRankingByPIDAndRankingScoreData
}
