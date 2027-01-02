package main

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/labstack/echo/v4"
	"go.uber.org/zap"
)

// A proxy's address changes when its container is recreated, so names are looked
// up again after this long.
const proxyLookupTTL = 10 * time.Second

// trustedProxy holds the proxies whose X-Forwarded-For is believed, given as
// host names or IP addresses.
type trustedProxy struct {
	names  []string
	logger *zap.Logger

	mu      sync.Mutex
	addrs   []netip.Addr
	expires time.Time
}

// clientIP returns the extractor for echo. With no proxy named, or from any other
// peer, the client is the peer itself.
func clientIP(list string, logger *zap.Logger) echo.IPExtractor {
	proxy := &trustedProxy{logger: logger}
	for _, name := range strings.Split(list, ",") {
		if name = strings.TrimSpace(name); name != "" {
			proxy.names = append(proxy.names, name)
		}
	}
	direct := echo.ExtractIPDirect()
	return func(r *http.Request) string {
		peer := direct(r)
		forwarded := r.Header.Values(echo.HeaderXForwardedFor)
		if len(forwarded) == 0 || !proxy.is(r.Context(), peer) {
			return peer
		}
		// Only the last entry was written by the proxy.
		last := forwarded[len(forwarded)-1]
		last = strings.TrimSpace(last[strings.LastIndex(last, ",")+1:])
		if net.ParseIP(last) == nil {
			return peer
		}
		return last
	}
}

func (p *trustedProxy) is(ctx context.Context, peer string) bool {
	addr, err := netip.ParseAddr(peer)
	if err != nil || len(p.names) == 0 {
		return false
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	if now := time.Now(); now.After(p.expires) {
		p.addrs = p.lookup(ctx)
		p.expires = now.Add(proxyLookupTTL)
	}
	return slices.Contains(p.addrs, addr.Unmap())
}

func (p *trustedProxy) lookup(ctx context.Context) []netip.Addr {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	defer cancel()
	var addrs []netip.Addr
	for _, name := range p.names {
		found, err := net.DefaultResolver.LookupHost(ctx, name)
		if err != nil {
			p.logger.Warn("cannot resolve trusted proxy", zap.String("name", name), zap.Error(err))
			continue
		}
		for _, ip := range found {
			if addr, err := netip.ParseAddr(ip); err == nil {
				addrs = append(addrs, addr.Unmap())
			}
		}
	}
	return addrs
}
