package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"
	"time"

	"github.com/arisvia/cyrene-subrefine/internal/api"
	"github.com/arisvia/cyrene-subrefine/internal/auth"
	"github.com/arisvia/cyrene-subrefine/internal/config"
	"github.com/arisvia/cyrene-subrefine/internal/core/fetcher"
	"github.com/arisvia/cyrene-subrefine/internal/service"
	"github.com/arisvia/cyrene-subrefine/internal/storage"
)

// tuneRuntime trades a little CPU for a smaller resident set: with the GC
// defaults the heap is allowed to sit at twice the live set, which puts this
// service above its 15MB RSS budget on Windows. Explicit GOGC/GOMEMLIMIT in
// the environment win, so operators can still override without a rebuild.
func tuneRuntime() {
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(50)
	}
	if os.Getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(12 << 20)
	}
}

func main() {
	tuneRuntime()
	hostFlag := flag.String("host", "", "Server listen host (overrides config)")
	portFlag := flag.Int("port", 0, "Server listen port (overrides config)")
	dataDirFlag := flag.String("data", "", "Data directory (overrides config)")
	verFlag := flag.Bool("v", false, "Print version and exit")
	flag.Parse()

	if *verFlag {
		fmt.Printf("cyrene-subrefine %s\n", api.Version)
		os.Exit(0)
	}

	cfg := config.DefaultConfig()
	config.LoadFromEnv(cfg)

	if *hostFlag != "" {
		cfg.Host = *hostFlag
	}
	if *portFlag > 0 {
		cfg.Port = *portFlag
	}
	if *dataDirFlag != "" {
		cfg.DataDir = *dataDirFlag
	}

	if err := cfg.Validate(); err != nil {
		log.Fatalf("refusing to start: %v", err)
	}

	// The session signing secret must exist before any auth path can run;
	// it lives in the data dir so restarts keep operators logged in.
	if err := auth.InitSecretFile(cfg.DataDir); err != nil {
		log.Fatalf("failed to init auth secret: %v", err)
	}

	store, err := storage.New(cfg.DataDir)
	if err != nil {
		log.Fatalf("failed to init storage: %v", err)
	}

	ensureAdminPassword(store, cfg.AdminPassword)

	f := fetcher.New(15 * time.Second)
	subMgr := service.NewManager(store, f, 5*time.Minute)
	tmpl, err := service.NewTemplateStore(cfg.TemplatesDir)
	if err != nil {
		log.Fatalf("refusing to start: %v", err)
	}
	server := api.NewServer(cfg, subMgr, store, tmpl, store)

	httpServer := &http.Server{
		Addr:              cfg.Addr(),
		Handler:           server.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		// Slow-body clients must not pin goroutines (and queued argon2 slots)
		// forever; the largest legitimate body is a 2MiB subscription save.
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 60 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)

	go func() {
		log.Printf("[cyrene-subrefine %s] listening on %s (data: %s)", api.Version, cfg.Addr(), cfg.DataDir)
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("http server error: %v", err)
		}
	}()

	<-stop
	log.Println("shutting down gracefully...")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := httpServer.Shutdown(ctx); err != nil {
		log.Printf("server shutdown error: %v", err)
	}
	log.Println("server stopped")
}

// ensureAdminPassword guarantees a login credential exists before the server
// accepts requests. An explicit CYRENE_ADMIN_PASSWORD wins on EVERY boot (a
// deliberate operator override, revoking existing sessions); otherwise the
// stored hash is kept, and a fresh install gets a generated password printed
// once, conspicuously, for the operator to change in Settings.
func ensureAdminPassword(store *storage.Store, explicitPassword string) {
	if explicitPassword != "" {
		if err := store.SetAdminHash(auth.HashPassword(explicitPassword)); err != nil {
			log.Fatalf("failed to persist configured admin password: %v", err)
		}
		log.Println("[cyrene-subrefine] admin password initialized from CYRENE_ADMIN_PASSWORD (existing sessions revoked)")
		return
	}

	hash, err := store.GetAdminHash()
	if err != nil {
		log.Fatalf("failed to read admin credential: %v", err)
	}
	if hash != "" {
		return
	}

	initialPassword := auth.GenerateRandomPassword()
	if err := store.SetAdminHash(auth.HashPassword(initialPassword)); err != nil {
		log.Fatalf("failed to persist initial admin password: %v", err)
	}
	fmt.Printf(`
========================================================================
[cyrene-subrefine] Initial admin password generated:
  Password:  %s
Log in to the console with it and change it in Settings immediately.
It is stored hashed in the data directory; this is the only time it is
printed. Setting CYRENE_ADMIN_PASSWORD overrides it on every startup.
========================================================================
`, initialPassword)
}
