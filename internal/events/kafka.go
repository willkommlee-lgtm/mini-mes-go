// Package events publishes MES events to Kafka.
package events

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"github.com/segmentio/kafka-go"

	"github.com/willkommlee-lgtm/mini-mes-go/internal/domain"
)

// Publisher sends scan events to a Kafka topic.
type Publisher struct {
	w *kafka.Writer
}

// NewPublisher creates a publisher for the given broker address and topic.
func NewPublisher(broker, topic string) *Publisher {
	return &Publisher{
		w: &kafka.Writer{
			Addr:         kafka.TCP(broker),
			Topic:        topic,
			Balancer:     &kafka.Hash{},
			RequiredAcks: kafka.RequireAll,
			BatchTimeout: 10 * time.Millisecond,
		},
	}
}

// PublishScan sends one scan event. The lot id is the message key,
// so all events of the same lot stay in order.
func (p *Publisher) PublishScan(ctx context.Context, e domain.ScanEvent) error {
	value, err := json.Marshal(e)
	if err != nil {
		return err
	}
	return p.w.WriteMessages(ctx, kafka.Message{
		Key:   []byte(strconv.FormatInt(e.LotID, 10)),
		Value: value,
	})
}

// Close flushes pending messages and closes the connection.
func (p *Publisher) Close() error {
	return p.w.Close()
}
