package main

import (
	"net/http"
	"sync"

	"github.com/labstack/echo/v4"
)

// Every chat request in flight holds its session history and the copy sent to
// the model, a few MiB at most, so their number is limited.
const (
	maxInFlight         = 32
	maxInFlightPerOwner = maxInFlight / 4
)

type inFlight struct {
	mu    sync.Mutex
	total int
	held  map[string]int
}

// middleware refuses a request over the limit before its body is read.
func (f *inFlight) middleware(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		owner := sessionOwner(c.RealIP())
		if status := f.enter(owner); status != 0 {
			c.Response().Header().Set("Retry-After", "1")
			return c.JSON(status, map[string]string{"error": "too many requests in progress"})
		}
		defer f.leave(owner)
		return next(c)
	}
}

// enter takes a place for owner, or returns the status to refuse with.
func (f *inFlight) enter(owner string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case f.held[owner] >= maxInFlightPerOwner:
		return http.StatusTooManyRequests
	case f.total >= maxInFlight:
		return http.StatusServiceUnavailable
	}
	if f.held == nil {
		f.held = map[string]int{}
	}
	f.held[owner]++
	f.total++
	return 0
}

func (f *inFlight) leave(owner string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.total--
	if f.held[owner]--; f.held[owner] == 0 {
		delete(f.held, owner)
	}
}
