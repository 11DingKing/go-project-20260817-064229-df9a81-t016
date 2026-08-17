package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"supplyfund/internal/background"
	"supplyfund/internal/service"
	"supplyfund/internal/store"
	"supplyfund/internal/transport"
)

func main() {
	port := envInt("PORT", 52289)
	dataFile := os.Getenv("DATA_FILE")
	poolTotal := envInt64("FUND_POOL_TOTAL", 10_000_000_000) // 100M yuan in cents
	poolCap := envInt64("FUND_POOL_CAP", 500_000_000)        // 5M yuan in cents
	windowHours := envInt("WINDOW_DURATION_HOURS", 720)      // 30 days

	st := store.New(dataFile)
	svc := service.New(st, service.Config{
		FundPoolTotal:       poolTotal,
		FundPoolCap:         poolCap,
		WindowDurationHours: windowHours,
	})

	// Seed a default application window if none exists
	if _, err := svc.GetActiveWindow(context.Background()); err != nil {
		now := time.Now()
		_, _ = svc.CreateWindow(context.Background(), now, now.Add(time.Duration(windowHours)*time.Hour))
	}

	handler := transport.New(svc)
	server := &http.Server{
		Addr:         ":" + strconv.Itoa(port),
		Handler:      handler,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 15 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	// Start background retry worker
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	worker := background.NewRetryWorker(svc, 30*time.Second, log.Default())
	go worker.Run(ctx)

	// Graceful shutdown
	go func() {
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
		<-sigCh
		log.Println("shutting down...")
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer shutdownCancel()
		_ = server.Shutdown(shutdownCtx)
		cancel()
	}()

	log.Printf("supply chain fund platform listening on :%d", port)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("server error: %v", err)
	}
}

func envInt(key string, def int) int {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

func envInt64(key string, def int64) int64 {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return def
	}
	return n
}
