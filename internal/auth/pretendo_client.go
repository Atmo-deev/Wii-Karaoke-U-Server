// Copyright (c) 2026 Atmo
// SPDX-License-Identifier: AGPL-3.0-or-later

package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// NEXTokenResponse models the payload returned by Pretendo's /provider/nex_token/@me endpoint.
type NEXTokenResponse struct {
	Token    string `json:"token"`
	Password string `json:"password"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	PID      uint32 `json:"pid"`
}

// PretendoClient communicates with a Pretendo-compatible account server.
type PretendoClient struct {
	baseURL    string
	httpClient *http.Client
}

// NewPretendoClient creates a new PretendoClient for the given base URL.
func NewPretendoClient(baseURL string) *PretendoClient {
	return &PretendoClient{
		baseURL: strings.TrimRight(baseURL, "/"),
		httpClient: &http.Client{
			Timeout: 8 * time.Second,
		},
	}
}

// FetchNEXToken queries /provider/nex_token/@me using the user's OAuth/Bearer token.
func (c *PretendoClient) FetchNEXToken(ctx context.Context, bearerToken string) (*NEXTokenResponse, error) {
	endpoint := c.baseURL + "/provider/nex_token/@me"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+bearerToken)
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request %s: %w", endpoint, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("account server returned status %d", resp.StatusCode)
	}

	var out NEXTokenResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("decode nex_token response: %w", err)
	}
	return &out, nil
}
