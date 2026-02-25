package worker

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/rev/relayer/internal/queue"
)

// Dispatcher manages background job dispatch from Redis queues to processors.
type Dispatcher struct {
	queue       *queue.Queue
	processor   *TxProcessor
	queueNames  []string
	concurrency int
	logger      *slog.Logger
}

func NewDispatcher(
	q *queue.Queue,
	processor *TxProcessor,
	queueNames []string,
	concurrency int,
	logger *slog.Logger,
) *Dispatcher {
	return &Dispatcher{
		queue:       q,
		processor:   processor,
		queueNames:  queueNames,
		concurrency: concurrency,
		logger:      logger,
	}
}

// Start begins dispatching jobs from all queues. Blocks until ctx is cancelled.
func (d *Dispatcher) Start(ctx context.Context) {
	for _, qName := range d.queueNames {
		for i := 0; i < d.concurrency; i++ {
			go d.runWorker(ctx, qName, i)
		}
		d.logger.Info("dispatcher started", "queue", qName, "concurrency", d.concurrency)
	}

	<-ctx.Done()
	d.logger.Info("dispatcher shutting down")
}

func (d *Dispatcher) runWorker(ctx context.Context, queueName string, workerID int) {
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		payload, err := d.queue.Dequeue(ctx, queueName, 5*time.Second)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			d.logger.Error("dequeue error", "queue", queueName, "error", err)
			time.Sleep(time.Second)
			continue
		}

		if payload == nil {
			continue // timeout, no message
		}

		var msg struct {
			TransactionID string `json:"transaction_id"`
		}
		if err := json.Unmarshal(payload, &msg); err != nil {
			d.logger.Error("unmarshal queue message", "error", err)
			continue
		}

		txID, err := uuid.Parse(msg.TransactionID)
		if err != nil {
			d.logger.Error("invalid transaction id in queue", "value", msg.TransactionID)
			continue
		}

		d.logger.Info("processing transaction",
			"tx_id", txID,
			"queue", queueName,
			"worker", workerID,
		)

		if err := d.processor.Process(ctx, txID); err != nil {
			d.logger.Error("process transaction failed",
				"tx_id", txID,
				"error", err,
			)
		}
	}
}
