// Copyright (c) 2026 Atmo
// SPDX-License-Identifier: AGPL-3.0-or-later

package cdn

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"log"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"wii-karaoke-u-nex/internal/config"
	"wii-karaoke-u-nex/internal/db"
)

// Server serves the dynamic song catalog API, WAHP control endpoint, and static audio/lyrics files.
type Server struct {
	httpServer  *http.Server
	httpsServer *http.Server
}

// NewServer initializes both HTTP and HTTPS local CDN servers.
func NewServer(cfg *config.Config, repo *db.Repository) *Server {
	h := &handlers{cfg: cfg, repo: repo}

	mux := http.NewServeMux()
	mux.HandleFunc("/health", h.health)
	mux.HandleFunc("/control_Orchestra300_EU.php", h.orchestraControl)
	mux.HandleFunc("/v1/api/oauth20/access_token/generate", h.oauthAccessToken)
	mux.HandleFunc("/v1/api/people/@me/profile", h.peopleProfile)
	mux.HandleFunc("/v1/api/provider/service_token/@me", h.serviceToken)
	mux.HandleFunc("/v1/api/provider/nex_token/@me", h.nexToken)
	mux.HandleFunc("/provider/nex_token/@me", h.nexToken)
	mux.HandleFunc("/v1/api/", h.proxyToPretendo)
	mux.HandleFunc("/v1/endpoint", h.olvEndpoint)
	mux.HandleFunc("/v1/", h.olvFallback)
	mux.HandleFunc("/api/catalog", h.catalog)
	mux.HandleFunc("/api/songs/", h.getSong)
	assetsHandler := http.StripPrefix("/assets/", http.FileServer(http.Dir(cfg.AssetsDir)))
	mux.HandleFunc("/assets/", func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rw := &assetMetricsWriter{ResponseWriter: w, status: http.StatusOK}
		assetsHandler.ServeHTTP(rw, r)
		log.Printf("[ASSETS] %s %s %s range=%q -> status=%d bytes=%d dur=%s err=%v",
			r.RemoteAddr, r.Method, r.URL.Path, r.Header.Get("Range"),
			rw.status, rw.bytesWritten, time.Since(start).Round(time.Millisecond), r.Context().Err())
	})

	loggedMux := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.Printf("[HTTPS/HTTP] %s %s %s?%s", r.RemoteAddr, r.Method, r.URL.Path, r.URL.RawQuery)
		mux.ServeHTTP(w, r)
	})

	srv := &Server{
		httpServer: &http.Server{
			Addr:              cfg.CDNAddr,
			Handler:           loggedMux,
			ReadHeaderTimeout: 10 * time.Second,
		},
	}

	if cfg.CDNHTTPSAddr != "" {
		tlsCfg, err := loadOrCreateTLSConfig("certs/wku-local.crt", "certs/wku-local.key", cfg.NEXSecurePublicHost)
		if err != nil {
			log.Printf("[CDN] Failed to initialize TLS cert (HTTPS disabled): %v", err)
		} else {
			// Cemu's nlibcurl forces AES256-SHA (RSA kex) when NSSL_VERIFY_PEER is set; Go no longer offers RSA kex by default.
			// The game offers TLS 1.3 through Cemu, but the 1.3 handshake fails (bad record MAC); the real console only spoke TLS 1.2.
			tlsCfg.MaxVersion = tls.VersionTLS12
			tlsCfg.CipherSuites = append(cipherIDs(tls.CipherSuites()), tls.TLS_RSA_WITH_AES_256_CBC_SHA, tls.TLS_RSA_WITH_AES_128_CBC_SHA)
			tlsCfg.GetConfigForClient = func(hi *tls.ClientHelloInfo) (*tls.Config, error) {
				log.Printf("[TLS] ClientHello from %s sni=%q versions=%x suites=%x", hi.Conn.RemoteAddr(), hi.ServerName, hi.SupportedVersions, hi.CipherSuites)
				return nil, nil
			}
			srv.httpsServer = &http.Server{
				Addr:              cfg.CDNHTTPSAddr,
				Handler:           loggedMux,
				TLSConfig:         tlsCfg,
				ReadHeaderTimeout: 10 * time.Second,
			}
		}
	}

	return srv
}

// Start runs the HTTP and HTTPS CDN servers in background goroutines.
func (s *Server) Start() {
	log.Printf("[CDN] Starting HTTP server on %s", s.httpServer.Addr)
	go func() {
		if err := s.httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("[CDN] HTTP ListenAndServe error: %v", err)
		}
	}()

	if s.httpsServer != nil {
		log.Printf("[CDN] Starting HTTPS server on %s (WAHP / TLS)", s.httpsServer.Addr)
		go func() {
			if err := s.httpsServer.ListenAndServeTLS("", ""); err != nil && !errors.Is(err, http.ErrServerClosed) {
				log.Printf("[CDN] HTTPS ListenAndServeTLS error: %v", err)
			}
		}()
	}
}

// Shutdown gracefully stops both HTTP and HTTPS CDN servers.
func (s *Server) Shutdown(ctx context.Context) error {
	err := s.httpServer.Shutdown(ctx)
	if s.httpsServer != nil {
		if err2 := s.httpsServer.Shutdown(ctx); err == nil {
			err = err2
		}
	}
	return err
}

func loadOrCreateTLSConfig(certPath, keyPath, publicHost string) (*tls.Config, error) {
	if _, err := os.Stat(certPath); err == nil {
		if _, err := os.Stat(keyPath); err == nil {
			cert, err := tls.LoadX509KeyPair(certPath, keyPath)
			if err == nil {
				return &tls.Config{
					Certificates: []tls.Certificate{cert},
					MinVersion:   tls.VersionTLS10,
				}, nil
			}
		}
	}

	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, err
	}

	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, err
	}

	tmpl := x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			CommonName: "ssl.wahp.wah.wup.app.nintendo.net",
		},
		NotBefore:             time.Now().Add(-24 * time.Hour),
		NotAfter:              time.Now().Add(3650 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
		DNSNames: []string{
			"ssl.wahp.wah.wup.app.nintendo.net",
			"account.pretendo.cc",
			"account.nintendo.net",
			"localhost",
		},
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
	}
	if ip := net.ParseIP(publicHost); ip != nil {
		tmpl.IPAddresses = append(tmpl.IPAddresses, ip)
	}

	derBytes, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &priv.PublicKey, priv)
	if err != nil {
		return nil, err
	}

	if err := os.MkdirAll(filepath.Dir(certPath), 0o755); err != nil {
		return nil, err
	}

	certOut, err := os.Create(certPath)
	if err != nil {
		return nil, err
	}
	_ = pem.Encode(certOut, &pem.Block{Type: "CERTIFICATE", Bytes: derBytes})
	_ = certOut.Close()

	keyOut, err := os.Create(keyPath)
	if err != nil {
		return nil, err
	}
	_ = pem.Encode(keyOut, &pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(priv)})
	_ = keyOut.Close()

	cert, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil {
		return nil, err
	}

	return &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS10,
	}, nil
}

func cipherIDs(cs []*tls.CipherSuite) []uint16 {
	ids := make([]uint16, len(cs))
	for i, c := range cs {
		ids[i] = c.ID
	}
	return ids
}

type assetMetricsWriter struct {
	http.ResponseWriter
	status       int
	bytesWritten int64
}

func (w *assetMetricsWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *assetMetricsWriter) Write(p []byte) (int, error) {
	n, err := w.ResponseWriter.Write(p)
	w.bytesWritten += int64(n)
	return n, err
}

func (w *assetMetricsWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}
