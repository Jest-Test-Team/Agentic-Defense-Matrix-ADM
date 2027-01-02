package battle

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// RedisStream is the key used for realtime battle-event fan-out.
const RedisStream = "adm:battle"

// Emitter ships battle events to the analysis engine (durable) and, best-effort,
// to a Redis stream. Both sinks are optional: a nil/unavailable sink is skipped
// so a missing dependency never blocks the emitting team.
type Emitter struct {
	analysisURL string
	http        *http.Client
	rdb         *redis.Client
	token       string
	// lastRejected is the last non-2xx ingest status, so each is logged once.
	lastRejected atomic.Int32
}

// NewEmitter builds an Emitter from environment configuration:
//
//	ADM_ANALYSIS_URL - base URL of the analysis engine (POST {url}/ingest)
//	ADM_REDIS_URL    - redis URL for the realtime stream (optional)
//	ADM_INGEST_TOKEN - token the analysis engine requires on /ingest
func NewEmitter() *Emitter {
	e := &Emitter{
		analysisURL: os.Getenv("ADM_ANALYSIS_URL"),
		http: &http.Client{
			Timeout: 5 * time.Second,
			// The token must not follow a redirect elsewhere.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		token: strings.TrimSpace(os.Getenv("ADM_INGEST_TOKEN")),
	}
	if ru := os.Getenv("ADM_REDIS_URL"); ru != "" {
		if opt, err := redis.ParseURL(ru); err == nil {
			e.rdb = redis.NewClient(opt)
		}
	}
	return e
}

// Emit stamps missing ID/timestamp and delivers the event to both sinks. Errors
// are intentionally swallowed (the exercise must keep running even if the
// dashboard is down); callers that need delivery guarantees should check sinks
// separately.
func (e *Emitter) Emit(ctx context.Context, ev *Event) {
	if ev.ID == "" {
		ev.ID = uuid.NewString()
	}
	if ev.TS.IsZero() {
		ev.TS = time.Now().UTC()
	}
	data, err := json.Marshal(ev)
	if err != nil {
		return
	}

	if e.analysisURL != "" {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost,
			e.analysisURL+"/ingest", bytes.NewReader(data))
		if err == nil {
			req.Header.Set("Content-Type", "application/json")
			if e.token != "" {
				req.Header.Set("Authorization", "Bearer "+e.token)
			}
			if resp, err := e.http.Do(req); err == nil {
				resp.Body.Close()
				e.report(resp.StatusCode)
			}
		}
	}

	if e.rdb != nil {
		e.rdb.XAdd(ctx, &redis.XAddArgs{
			Stream: RedisStream,
			Values: map[string]interface{}{"event": string(data)},
			MaxLen: 10000,
			Approx: true,
		})
	}
}

// report logs a rejected event. The token is never part of the message.
func (e *Emitter) report(status int) {
	if status < 300 {
		e.lastRejected.Store(0)
		return
	}
	if e.lastRejected.Swap(int32(status)) != int32(status) {
		log.Printf("battle: analysis engine rejected an event: HTTP %d (check ADM_INGEST_TOKEN)", status)
	}
}

// Close releases the redis connection if present.
func (e *Emitter) Close() {
	if e.rdb != nil {
		_ = e.rdb.Close()
	}
}
