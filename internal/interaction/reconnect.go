package interaction

import (
	"math/rand"
	"time"
)

type ReconnectStrategy interface {
	GetSleepInterval() time.Duration
	Reset()
}

type ExponentialRetry struct {
	attempts []int
	index    int
}

func NewExponentialRetry() *ExponentialRetry {
	return &ExponentialRetry{
		attempts: []int{1, 2, 4, 8, 16},
		index:    -1,
	}
}

func (rs *ExponentialRetry) GetSleepInterval() time.Duration {
	rs.index++
	interval := rs.index % len(rs.attempts)
	base := time.Second * time.Duration(rs.attempts[interval])
	// Add +/-20% jitter so a fleet of clients reconnecting after the same
	// outage does not hit the gateway in synchronized waves.
	jitter := 0.8 + rand.Float64()*0.4
	return time.Duration(float64(base) * jitter)
}

func (rs *ExponentialRetry) Reset() {
	rs.index = -1
}
