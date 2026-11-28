// Command worker reads scan events from Kafka and counts material usage per lot.
package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/segmentio/kafka-go"

	"github.com/willkommlee-lgtm/mini-mes-go/internal/domain"
	"github.com/willkommlee-lgtm/mini-mes-go/internal/store"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	broker := os.Getenv("KAFKA_BROKER")
	if broker == "" {
		broker = "localhost:9094"
	}
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		dbURL = "postgres://mes:mes@localhost:5432/mes"
	}

	// Stop cleanly on Ctrl+C or SIGTERM
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Connect to PostgreSQL
	db, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		logger.Error("invalid database config", "err", err)
		os.Exit(1)
	}
	defer db.Close()
	if err := db.Ping(ctx); err != nil {
		logger.Error("database not reachable", "err", err)
		os.Exit(1)
	}
	usage := store.NewPostgres(db)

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

		// 3. Count only materials that were allowed into the mixer
		if e.Result == domain.ScanAllow {
			applied, err := usage.RecordUsage(ctx, e)
			if err != nil {
				logger.Error("record usage failed", "scan_id", e.ID, "err", err)
				continue // not committed: Kafka will deliver it again after a restart
			}
			if applied {
				logger.Info("usage recorded", "scan_id", e.ID, "lot_id", e.LotID, "barcode", e.Barcode)
			} else {
				logger.Info("duplicate event ignored", "scan_id", e.ID)
			}
		}

		// 4. Tell Kafka this message is done
		if err := reader.CommitMessages(ctx, msg); err != nil {
			logger.Error("commit failed", "err", err)
		}
	}

	logger.Info("worker stopped")
}
