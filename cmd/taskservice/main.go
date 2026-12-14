package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"taskservice/internal/config"
	"taskservice/internal/httpapi"
	"taskservice/internal/notify"
	"taskservice/internal/service"
	"taskservice/internal/store"
)

func main() {
	cfg := config.Load()
	db, err := store.Open(cfg.DBPath)
	if err != nil {
		log.Fatalf("open db: %v", err)
	}
	defer db.Close()

	publisher := &notify.InMemoryPublisher{}
	svc := service.New(store.NewRepo(db), publisher)
	handler := httpapi.NewHandler(svc, publisher)
	server := &http.Server{Addr: cfg.Addr, Handler: httpapi.NewRouter(handler)}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		ticker := time.NewTicker(cfg.TickEvery)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				if err := svc.Tick(context.Background(), now); err != nil {
					log.Printf("tick error: %v", err)
				}
			}
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-stop
		cancel()
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shutdownCancel()
		_ = server.Shutdown(shutdownCtx)
	}()

	log.Printf("task-service listening on %s (db=%s)", cfg.Addr, cfg.DBPath)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("serve: %v", err)
	}
}
