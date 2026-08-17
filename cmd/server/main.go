// Command dispatch starts the Arctic freight dispatch HTTP server.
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

	"github.com/arcticfreight/dispatch/internal/application/service"
	"github.com/arcticfreight/dispatch/internal/infrastructure/store"
	"github.com/arcticfreight/dispatch/internal/infrastructure/tasks"
	"github.com/arcticfreight/dispatch/internal/interfaces/api"
)

const addr = ":55313"

func main() {
	st := store.NewMemoryStore()
	notifier := service.NewLoggingNotifier()

	allocation := service.NewAllocationService(st)
	monitoring := service.NewMonitoringService(st)
	berthingSvc := service.NewBerthingService(st)
	escort := service.NewEscortService(st, notifier)
	reschedule := service.NewRescheduleService(st)

	monitor := tasks.NewMonitor(monitoring)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	monitor.Start(ctx)

	handler := api.NewHandler(allocation, monitoring, berthingSvc, escort, reschedule)
	srv := &http.Server{
		Addr:              addr,
		Handler:           handler.Routes(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("arctic freight dispatch listening on %s", addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("server error: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	log.Println("shutting down...")
	monitor.Stop()
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("shutdown error: %v", err)
	}
}
