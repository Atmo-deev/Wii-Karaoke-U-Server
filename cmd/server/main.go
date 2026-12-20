// Copyright (c) 2026 Atmo
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"context"
	"log"
	"net"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"wii-karaoke-u-nex/internal/cdn"
	"wii-karaoke-u-nex/internal/config"
	"wii-karaoke-u-nex/internal/db"
	"wii-karaoke-u-nex/internal/nexv2"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("connect postgres: %v", err)
	}
	defer pool.Close()

	repo := db.NewRepository(pool)

	nexv2.Start()

	cdnSrv := cdn.NewServer(cfg, repo)
	cdnSrv.Start()

	startUDPLogger(ctx)

	log.Println("[Main] Wii Karaoke U NEX server is running. Press Ctrl+C to stop.")
	<-ctx.Done()

	log.Println("[Main] Shutting down...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := cdnSrv.Shutdown(shutdownCtx); err != nil {
		log.Printf("[CDN] Shutdown error: %v", err)
	}
}

func startUDPLogger(ctx context.Context) {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 4405})
	if err != nil {
		log.Printf("[WIIU-LOG] UDP :4405 listen failed: %v", err)
		return
	}
	log.Println("[WIIU-LOG] Listening for Aroma/Inkay UDP logs on 0.0.0.0:4405")
	go func() {
		<-ctx.Done()
		_ = conn.Close()
	}()
	go func() {
		buf := make([]byte, 4096)
		for {
			n, addr, err := conn.ReadFromUDP(buf)
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				log.Printf("[WIIU-LOG] ReadFromUDP error: %v", err)
				time.Sleep(50 * time.Millisecond)
				continue
			}
			msg := strings.TrimRight(string(buf[:n]), "\r\n\x00")
			if msg != "" {
				log.Printf("[WIIU-LOG %s] %s", addr.IP.String(), msg)
			}
		}
	}()
}
