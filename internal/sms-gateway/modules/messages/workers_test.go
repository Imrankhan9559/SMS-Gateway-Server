package messages

import (
	"context"
	"testing"
	"time"

	"go.uber.org/zap"
)

func TestHashingDisabled(t *testing.T) {
	worker := newHashingWorker(Config{}, nil, zap.NewNop())
	worker.Enqueue(42)
	if len(worker.queue) != 0 {
		t.Fatal("disabled worker retained message IDs")
	}
	worker.Run(context.Background())
}

func TestHashingOptIn(t *testing.T) {
	worker := newHashingWorker(Config{HashingInterval: time.Minute}, nil, zap.NewNop())
	worker.Enqueue(42)
	if _, ok := worker.queue[42]; !ok {
		t.Fatal("enabled worker dropped message ID")
	}
}
