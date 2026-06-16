// Command server is the RTS control API: reporter authentication, the MediaMTX
// publish webhook and the admin IAM, backed by PostgreSQL.
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"rts-api/internal/config"
	"rts-api/internal/httpapi"
	"rts-api/internal/store"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("configuration: %v", err)
	}

	ctx := context.Background()
	st, err := store.New(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("base de données: %v", err)
	}
	defer st.Close()

	if err := st.Migrate(ctx); err != nil {
		log.Fatalf("migration: %v", err)
	}
	if err := st.EnsureSeed(ctx, cfg.AdminEmail, cfg.AdminPassword, cfg.SeedDemo); err != nil {
		log.Fatalf("initialisation: %v", err)
	}

	srv := httpapi.New(cfg, st)

	// Seed MediaMTX's internal auth from the IAM and keep it in sync. Once seeded,
	// MediaMTX authenticates reporter publishes itself, so the antenna survives an
	// API outage (fail-open). Stops when syncCtx is cancelled (on shutdown).
	syncCtx, cancelSync := context.WithCancel(ctx)
	defer cancelSync()
	srv.StartAuthSync(syncCtx)

	// Disk auto-cleanup: delete recordings older than the retention window
	// (no-op unless RECORDINGS_RETENTION_DAYS > 0).
	srv.StartRetention(syncCtx)

	httpServer := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           srv.Routes(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		log.Printf("RTS API en écoute sur :%s", cfg.Port)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("serveur HTTP: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	log.Println("arrêt en cours...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpServer.Shutdown(shutdownCtx)
}
