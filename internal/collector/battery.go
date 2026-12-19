package collector

import (
	"context"
	"sync"
	"time"

	"github.com/knnedy/procstream/internal/metric"
)

// Battery is the machine's battery, all packs together. A machine without one has none.
type Battery struct {
	Percent float64 // 0..100
	State   ChargeState
	Watts   metric.Value // power flowing out (or in, when charging)
	Left    metric.Value // seconds to empty, or to full when charging
}

// ChargeState is what the battery is doing.
type ChargeState uint8

const (
	ChargeUnknown ChargeState = iota
	Charging
	Discharging
	Full
	NotCharging // plugged in, held below full
)

func (s ChargeState) String() string {
	return [...]string{"", "charging", "discharging", "full", "not charging"}[min(int(s), 4)]
}

// batteryEvery bounds how often the battery is read: it changes slowly.
const batteryEvery = 10 * time.Second

type batteryCache struct {
	mu  sync.Mutex
	at  time.Time
	bat *Battery
}

func (c *batteryCache) get(ctx context.Context) *Battery {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.at.IsZero() || time.Since(c.at) >= batteryEvery {
		c.bat, c.at = readBattery(ctx), time.Now()
	}
	return c.bat
}
