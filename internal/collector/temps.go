package collector

import (
	"context"
	"sync"
	"time"

	"github.com/knnedy/procstream/internal/metric"
)

// tempsEvery bounds how often sensors are read: temperature moves slowly, and on Windows
// each read is a WMI query.
const tempsEvery = 5 * time.Second

// tempCache keeps the last CPU temperature between reads.
type tempCache struct {
	mu  sync.Mutex
	at  time.Time
	val metric.Value
}

func (c *tempCache) get(ctx context.Context) metric.Value {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.at.IsZero() || time.Since(c.at) >= tempsEvery {
		c.val, c.at = cpuTemp(ctx), time.Now()
	}
	return c.val
}
