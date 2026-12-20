// Copyright (c) 2026 Atmo
// SPDX-License-Identifier: AGPL-3.0-or-later

package database

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/PretendoNetwork/nex-go/v2/types"
)

// CreateReportDBRecord stores the raw SecureConnection::SendReport payload a
// console sends (usually a crash/connection report) under ./reports.
func CreateReportDBRecord(pid types.PID, reportID types.UInt32, reportData types.QBuffer) error {
	if err := os.MkdirAll("reports", 0o755); err != nil {
		return err
	}

	name := fmt.Sprintf("report_pid%d_id%d_%s.bin", pid, reportID, time.Now().Format("2006-01-02_15-04-05"))
	path := filepath.Join("reports", name)

	if err := os.WriteFile(path, []byte(reportData), 0o644); err != nil {
		return err
	}

	fmt.Printf("[WKU] console report saved: %s\n", path)
	return nil
}
