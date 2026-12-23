// Command store serves the homelab App Store: browse the chart catalog, install and configure apps
// through Portainer with the signed-in user's Portainer account.
package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"syscall"
	"time"

	"github.com/v-antonichuk/homelab-apps/store/internal/catalog"
	"github.com/v-antonichuk/homelab-apps/store/internal/config"
	"github.com/v-antonichuk/homelab-apps/store/internal/portainer"
	"github.com/v-antonichuk/homelab-apps/store/internal/web"
)

var version = "dev" // set by -ldflags "-X main.version=..."

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if len(os.Args) > 1 && os.Args[1] == "version" {
		fmt.Println(version)
		return
	}
	if err := run(log); err != nil {
		log.Error("store stopped", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}
	pt, err := portainerHTTP(cfg)
	if err != nil {
		return err
	}
	cat, err := catalog.New(cfg.RepoURL, &http.Client{Timeout: 30 * time.Second}, 10*time.Minute)
	if err != nil {
		return err
	}
	client, err := portainer.New(cfg.PortainerURL, pt, cfg.PortainerEndpoint)
	if err != nil {
		return err
	}
	icons := &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || !slices.Contains(cfg.IconHosts, req.URL.Hostname()) || len(via) >= 3 {
			return errors.New("icon redirect refused")
		}
		return nil
	}}
	srv := &web.Server{Cfg: cfg, Catalog: cat, Portainer: client, IconHTTP: icons, Log: log, Version: version}
	h, err := srv.Handler()
	if err != nil {
		return err
	}
	hs := &http.Server{Addr: cfg.Listen, Handler: h, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second,
		WriteTimeout: 90 * time.Second, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 64 << 10}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	errc := make(chan error, 1)
	go func() { errc <- hs.ListenAndServe() }()
	log.Info("store started", "listen", cfg.Listen, "repo", cfg.RepoURL, "portainer", cfg.PortainerURL, "version", version)
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return hs.Shutdown(shutdown)
}

// portainerHTTP trusts only the configured CA (when set) and checks the certificate for the
// configured name, so the in-cluster Service address can be used with Portainer's own certificate.
func portainerHTTP(cfg *config.Config) (*http.Client, error) {
	t := &tls.Config{MinVersion: tls.VersionTLS13, ServerName: cfg.PortainerServer}
	pem := []byte(cfg.PortainerCAPEM)
	if len(pem) == 0 && cfg.PortainerCAFile != "" {
		var err error
		if pem, err = os.ReadFile(cfg.PortainerCAFile); err != nil {
			return nil, fmt.Errorf("STORE_PORTAINER_CA_FILE: %w", err)
		}
	}
	if len(pem) > 0 {
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, errors.New("the Portainer CA (STORE_PORTAINER_CA_PEM or _FILE) holds no certificate")
		}
		t.RootCAs = pool
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.TLSClientConfig = t
	return &http.Client{Timeout: 2 * time.Minute, Transport: tr,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, nil
}
