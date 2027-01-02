package main

import (
	"container/list"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/adm/pkg/auth"
	"github.com/labstack/echo/v4"
)

// Chat requests allowed in any minute. The red team sends about 120 a minute, so
// its token has an allowance of its own.
const (
	chatPerMinute    = 20
	redteamPerMinute = 180
	// maxRateClients bounds the counters. When full, the client not seen for the
	// longest is forgotten.
	maxRateClients = 10_000
)

type rateClient struct {
	key    string
	served []time.Time // within the last minute
}

type rateLimiter struct {
	perClient int // 0 turns the limit off
	redteam   *auth.BearerGuard
	now       func() time.Time

	mu      sync.Mutex
	clients map[string]*list.Element
	order   *list.List // of *rateClient, latest first
}

func newRateLimiter() *rateLimiter {
	return &rateLimiter{
		perClient: chatPerMinute,
		redteam:   auth.BearerGuardFromEnv("ADM_REDTEAM_TOKEN"),
		now:       time.Now,
		clients:   map[string]*list.Element{},
		order:     list.New(),
	}
}

// middleware refuses a request over the limit before its body is read.
func (l *rateLimiter) middleware(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		if l.perClient == 0 {
			return next(c)
		}
		key, limit := "address "+sessionOwner(c.RealIP()), l.perClient
		// A token that does not match counts like no token.
		if l.redteam.Allows(c.Request().Header.Get(echo.HeaderAuthorization)) {
			key, limit = "redteam", redteamPerMinute
		}
		if wait := l.take(key, limit); wait > 0 {
			c.Response().Header().Set("Retry-After", strconv.Itoa(int((wait+time.Second-1)/time.Second)))
			return c.JSON(http.StatusTooManyRequests, map[string]string{"error": "too many requests"})
		}
		return next(c)
	}
}

// take counts a request for key. Over the limit, it returns how long to wait and
// does not count it.
func (l *rateLimiter) take(key string, limit int) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()

	element := l.clients[key]
	if element == nil {
		if len(l.clients) >= maxRateClients {
			oldest := l.order.Remove(l.order.Back()).(*rateClient)
			delete(l.clients, oldest.key)
		}
		element = l.order.PushFront(&rateClient{key: key})
		l.clients[key] = element
	} else {
		l.order.MoveToFront(element)
	}

	client := element.Value.(*rateClient)
	old := 0
	for old < len(client.served) && now.Sub(client.served[old]) >= time.Minute {
		old++
	}
	client.served = append(client.served[:0], client.served[old:]...)
	if len(client.served) >= limit {
		return time.Minute - now.Sub(client.served[0])
	}
	client.served = append(client.served, now)
	return 0
}
