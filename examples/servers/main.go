// Run with KAFKA_BROKER set to enable the example consumer.
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"

	"github.com/xushuhui/ares"
	"github.com/xushuhui/ares-contrib/server/cron"
	"github.com/xushuhui/ares-contrib/server/kafka"
)

func main() {
	if err := run(); err != nil {
		slog.Error("application failed", "err", err)
		os.Exit(1)
	}
}

func run() error {
	router := ares.New()
	router.GET("/ping", func(c *ares.Context) error { return c.JSON(http.StatusOK, map[string]string{"status": "ok"}) })
	jobs := cron.New()
	if err := jobs.Add("@every 5s", func(ctx context.Context) error {
		slog.InfoContext(ctx, "scheduled heartbeat")
		return nil
	}); err != nil {
		return err
	}
	servers := []ares.Server{ares.NewHTTPServer("127.0.0.1:8080", router, nil), jobs}
	if broker := os.Getenv("KAFKA_BROKER"); broker != "" {
		consumer := kafka.New(kafka.WithBrokers(broker), kafka.WithGroupID("ares-example"))
		if err := consumer.Subscribe("ares.example", func(ctx context.Context, m *kafka.Message) error {
			slog.InfoContext(ctx, "received", "partition", m.Partition, "offset", m.Offset)
			return nil
		}); err != nil {
			return err
		}
		servers = append(servers, consumer)
	}
	return ares.NewApp(servers...).Run()
}
