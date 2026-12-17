package main

import (
	"context"
	"log"
	"net/http"
	"nocturne/internal/api"
	"nocturne/internal/config"
	"nocturne/internal/db"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	c, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}
	if c.Hardware != "cpu" || c.PreviewCUDA {
		if err := prepareCUDA(os.Getenv("CUDA_CACHE_PATH")); err != nil {
			log.Printf("CUDA cache unavailable, continuing without disk cache: %v", err)
			os.Setenv("CUDA_CACHE_DISABLE", "1")
		}
	}
	pool, err := db.Open(c)
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	srv := http.Server{Addr: c.Addr, Handler: api.New(ctx, pool, c), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16384}
	defer stop()
	go func() {
		log.Print("listening on ", c.Addr)
		if err := srv.ListenAndServe(); err != http.ErrServerClosed {
			log.Fatal(err)
		}
	}()
	<-ctx.Done()
	timeout, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(timeout); err != nil {
		log.Print(err)
	}
}

// Called after the container drops privileges, before any FFmpeg probes.
func prepareCUDA(dir string) error {
	if dir == "" || os.Getenv("CUDA_CACHE_DISABLE") == "1" {
		return nil
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".write-test-")
	if err != nil {
		return err
	}
	f.Close()
	return os.Remove(f.Name())
}
