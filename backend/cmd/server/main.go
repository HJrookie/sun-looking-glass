package main

import (
	"context"
	"errors"
	"flag"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path"
	"strings"
	"syscall"
	"time"

	"sun-looking-glass/internal/config"
	"sun-looking-glass/internal/geoip"
	"sun-looking-glass/internal/handler"
	"sun-looking-glass/internal/middleware"
	"sun-looking-glass/internal/sysinfo"
	"sun-looking-glass/web"
)

func main() {
	cfgPath := flag.String("config", "config.yaml", "path to yaml config file")
	listenOverride := flag.String("listen", "", "override listen address (e.g. :8080)")
	flag.Parse()

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		log.Fatalf("load config failed: %v", err)
	}
	if *listenOverride != "" {
		cfg.Server.Listen = *listenOverride
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	collector := sysinfo.NewCollector()
	collector.Start(ctx)

	guard := middleware.NewGuard(cfg)
	stopPersist := make(chan struct{})
	guard.StartPersistence(stopPersist)

	stHandler, err := handler.NewSpeedTestHandler(guard)
	if err != nil {
		log.Fatalf("init speedtest handler failed: %v", err)
	}
	geoResolver := geoip.NewResolver(cfg.Security.EnableGeoIP)
	nodeProbe := geoip.NewNodeProbe(cfg.Security.EnableGeoIP, geoResolver)
	nodeProbe.Start(ctx)

	metaHandler := handler.NewMetaHandler(cfg, guard, collector, nodeProbe)
	mtrHandler := handler.NewMTRHandler(cfg, guard, geoResolver)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/info", metaHandler.HandleInfo)
	mux.HandleFunc("POST /api/session/start", metaHandler.HandleStartSession)
	mux.HandleFunc("GET /api/vitals", metaHandler.HandleVitalsSSE)
	mux.HandleFunc("POST /api/admin/token", metaHandler.HandleCreateToken)

	mux.HandleFunc("GET /api/ping", stHandler.HandlePing)
	mux.HandleFunc("GET /api/ws-ping", stHandler.HandleWSPing)
	mux.HandleFunc("GET /api/chunk", stHandler.HandleChunk)
	mux.HandleFunc("GET /api/download", stHandler.HandleDownload)
	mux.HandleFunc("POST /api/upload", stHandler.HandleUpload)
	mux.HandleFunc("GET /api/mtr", mtrHandler.HandleMTR)
	mux.HandleFunc("GET /api/trace", mtrHandler.HandleTrace)
	mux.HandleFunc("GET /api/trace/stream", mtrHandler.HandleTraceStream)
	mux.HandleFunc("GET /files/{name}", stHandler.HandleStaticFile)

	distFS, err := fs.Sub(web.DistFS, "dist")
	if err != nil {
		log.Fatalf("embed dist fs failed: %v", err)
	}
	fileServer := http.FileServer(http.FS(distFS))

	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/files/") {
			http.NotFound(w, r)
			return
		}
		cleanPath := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if cleanPath == "" || cleanPath == "." {
			cleanPath = "index.html"
		}
		if info, statErr := fs.Stat(distFS, cleanPath); statErr == nil && !info.IsDir() {
			if cleanPath == "index.html" {
				w.Header().Set("Cache-Control", "no-cache")
			} else if strings.HasPrefix(cleanPath, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			fileServer.ServeHTTP(w, r)
			return
		}
		r.URL.Path = "/"
		w.Header().Set("Cache-Control", "no-cache")
		fileServer.ServeHTTP(w, r)
	})

	srv := &http.Server{
		Addr:              cfg.Server.Listen,
		Handler:           guard.CORSMiddleware(mux),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	go func() {
		log.Printf("Sun Looking Glass backend listening on http://%s", cfg.Server.Listen)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("server error: %v", err)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh

	log.Println("shutting down gracefully...")
	cancel()
	close(stopPersist)
	guard.SaveState()

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutdownCancel()
	_ = srv.Shutdown(shutdownCtx)
}
