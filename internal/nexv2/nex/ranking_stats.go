// Copyright (c) 2026 Atmo
// SPDX-License-Identifier: AGPL-3.0-or-later

package nex

import (
	"math/bits"

	nex "github.com/PretendoNetwork/nex-go/v2"
	"github.com/PretendoNetwork/nex-go/v2/types"
	ranking "github.com/PretendoNetwork/nex-protocols-go/v2/ranking"
	ranking_types "github.com/PretendoNetwork/nex-protocols-go/v2/ranking/types"
)

// getStats answers Ranking::GetStats with one value per requested flag bit
// (count, sum, min, max, average). The game stalls on the song intro screen
// when this call fails.
// ponytail: all stats are 0; compute them from wku_rankings if the game shows them.
func getStats(err error, packet nex.PacketInterface, callID uint32, category types.UInt32, orderParam ranking_types.RankingOrderParam, flags types.UInt32) (*nex.RMCMessage, *nex.Error) {
	if err != nil {
		return nil, nex.NewError(nex.ResultCodes.Ranking.InvalidArgument, err.Error())
	}
	stats := ranking_types.NewRankingStats()
	stats.StatsList = types.NewList[types.Double]()
	for range bits.OnesCount32(uint32(flags) & 0x1F) {
		stats.StatsList = append(stats.StatsList, types.NewDouble(0))
	}

	endpoint := packet.Sender().Endpoint()
	out := nex.NewByteStreamOut(endpoint.LibraryVersions(), endpoint.ByteStreamSettings())
	stats.WriteTo(out)

	res := nex.NewRMCSuccess(endpoint, out.Bytes())
	res.ProtocolID = ranking.ProtocolID
	res.MethodID = ranking.MethodGetStats
	res.CallID = callID
	return res, nil
}
