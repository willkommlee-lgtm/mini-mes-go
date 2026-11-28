// Command worker reads scan events from Kafka and processes them.
package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/segmentio/kafka-go"

	"github.com/willkommlee-lgtm/mini-mes-go/internal/domain"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	broker := os.Getenv("KAFKA_BROKER")
	if broker == "" {
		broker = "localhost:9094"
	}

	// Stop cleanly on Ctrl+C or SIGTERM
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	reader := kafka.NewReader(kafka.ReaderConfig{
		Brokers: []string{broker},
		Topic:   "scan-events",
		GroupID: "usage-worker",
	})
	defer reader.Close()

	logger.Info("worker started", "broker", broker)

	for {
		// 1. Wait for the next message
		msg, err := reader.FetchMessage(ctx)
		if err != nil {
			if ctx.Err() != nil {
				break // shutting down
			}
			logger.Error("fetch failed", "err", err)
			continue
		}

		// 2. Turn the JSON back into a ScanEvent
		var e domain.ScanEvent
		if err := json.Unmarshal(msg.Value, &e); err != nil {
			logger.Error("bad message, skipping", "offset", msg.Offset, "err", err)
			_ = reader.CommitMessages(ctx, msg)
			continue
		}

		// 3. Process it (for now: just log)
		logger.Info("scan event received",
			"scan_id", e.ID, "lot_id", e.LotID, "barcode", e.Barcode, "result", e.Result)

		// 4. Tell Kafka this message is done
		if err := reader.CommitMessages(ctx, msg); err != nil {
			logger.Error("commit failed", "err", err)
		}
	}

	logger.Info("worker stopped")
}
