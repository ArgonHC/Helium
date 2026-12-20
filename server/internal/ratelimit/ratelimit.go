// Package ratelimit implements distributed rate limiting with the generic
// cell rate algorithm (GCRA) on Redis.
package ratelimit

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// Limit allows Burst requests at once and then Rate requests per Period.
type Limit struct {
	Rate   int
	Period time.Duration
	Burst  int
}

// Predefined limits, see docs/architecture.md section 8.5.
var (
	LoginIP        = Limit{Rate: 10, Period: time.Minute, Burst: 20}
	MFAVerify      = Limit{Rate: 5, Period: 5 * time.Minute, Burst: 5}
	Registration   = Limit{Rate: 5, Period: time.Hour, Burst: 5}
	PasswordChange = Limit{Rate: 5, Period: time.Hour, Burst: 5}
	UpdateCheck    = Limit{Rate: 1, Period: time.Minute, Burst: 1}
	APIUser        = Limit{Rate: 300, Period: time.Minute, Burst: 100}
	APIAnonymousIP = Limit{Rate: 120, Period: time.Minute, Burst: 60}
	// FederationIP limits requests of other servers for shared channels
	// (signed; a busy channel causes several requests per message).
	FederationIP = Limit{Rate: 1200, Period: time.Minute, Burst: 300}
	Refresh        = Limit{Rate: 30, Period: time.Minute, Burst: 30}
	PasskeyBegin   = Limit{Rate: 20, Period: time.Minute, Burst: 20}
	MessageSend    = Limit{Rate: 20, Period: 10 * time.Second, Burst: 10}
	Reaction       = Limit{Rate: 30, Period: 10 * time.Second, Burst: 20}
	Upload         = Limit{Rate: 30, Period: time.Minute, Burst: 10}
	WSConnect      = Limit{Rate: 30, Period: time.Minute, Burst: 10}
	WSMessage      = Limit{Rate: 600, Period: time.Minute, Burst: 120}
	CallInvite     = Limit{Rate: 10, Period: time.Minute, Burst: 5}
	LinkPreview    = Limit{Rate: 60, Period: time.Minute, Burst: 20}
	Webhook        = Limit{Rate: 30, Period: time.Minute, Burst: 10}
	// RecordingStart limits how often a member starts recordings (each
	// start plays a tone to the whole channel).
	RecordingStart = Limit{Rate: 6, Period: time.Minute, Burst: 3}
)

// GCRA: the bucket stores the theoretical arrival time (TAT) in ms.
var gcra = redis.NewScript(`
local key = KEYS[1]
local now = tonumber(ARGV[1])
local interval = tonumber(ARGV[2])
local burst_offset = tonumber(ARGV[3])
local tat = tonumber(redis.call('GET', key) or now)
if tat < now then tat = now end
local new_tat = tat + interval
local allow_at = new_tat - burst_offset
if now < allow_at then
  return {0, allow_at - now}
end
redis.call('SET', key, new_tat, 'PX', math.ceil(new_tat - now) + 1000)
return {1, 0}
`)

// Limiter evaluates limits against Redis.
type Limiter struct {
	rdb *redis.Client
	now func() time.Time
}

// New creates a Limiter.
func New(rdb *redis.Client) *Limiter {
	return &Limiter{rdb: rdb, now: time.Now}
}

// Allow consumes one token for key. It returns whether the request is
// allowed and, if not, how long to wait.
func (l *Limiter) Allow(ctx context.Context, key string, lim Limit) (bool, time.Duration, error) {
	if lim.Rate <= 0 || lim.Burst <= 0 {
		return true, 0, nil
	}
	interval := lim.Period.Milliseconds() / int64(lim.Rate)
	if interval < 1 {
		interval = 1
	}
	burstOffset := interval * int64(lim.Burst)
	res, err := gcra.Run(ctx, l.rdb, []string{"rl:" + key}, l.now().UnixMilli(), interval, burstOffset).Int64Slice()
	if err != nil {
		return false, 0, fmt.Errorf("ratelimit: %w", err)
	}
	if res[0] == 1 {
		return true, 0, nil
	}
	return false, time.Duration(res[1]) * time.Millisecond, nil
}

// Reset clears a bucket (for example after a successful login).
func (l *Limiter) Reset(ctx context.Context, key string) error {
	return l.rdb.Del(ctx, "rl:"+key).Err()
}
