// Package ratelimit counts chat and Ask Ben calls per client address.
// Production uses one DynamoDB table shared by the Go and Python APIs.
// An empty table name keeps the counts in memory for local runs and tests.
package ratelimit

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"
)

// Route names are the middle segment of every counter key.
const (
	RouteChat        = "chat"
	RouteAskBen      = "ask-ben"
	RouteRoleOverlay = "role-overlay"
)

// Limiter decides whether one caller may proceed for a route.
// allowed is false when a window is exhausted.
// A non-nil error means the counter could not be updated.
type Limiter interface {
	Allow(ctx context.Context, callerIP, route string) (allowed bool, err error)
}

// window is one fixed bucket. Chat uses two so a burst and a session are both capped.
// The numbers match the WAF rules for chat. Ask Ben is tighter here because WAF cannot
// count fewer than 10 requests in a window.
type window struct {
	seconds int64
	limit   int
}

var routeWindows = map[string][]window{
	RouteChat: {
		{seconds: 60, limit: 10},
		{seconds: 300, limit: 30},
	},
	RouteAskBen: {
		{seconds: 3600, limit: 3},
	},
	RouteRoleOverlay: {
		{seconds: 3600, limit: 5},
	},
}

// slot is one counter key for the current time.
type slot struct {
	key     string
	limit   int
	expires int64
}

func slotsFor(callerIP, route string, now time.Time) ([]slot, error) {
	if strings.TrimSpace(callerIP) == "" {
		return nil, errors.New("client address is missing")
	}
	windows, ok := routeWindows[route]
	if !ok {
		return nil, fmt.Errorf("unknown rate limit route %q", route)
	}
	out := make([]slot, len(windows))
	for i, w := range windows {
		start := now.Unix() / w.seconds * w.seconds
		out[i] = slot{
			key:     fmt.Sprintf("%s#%s#%d#%d", callerIP, route, w.seconds, start),
			limit:   w.limit,
			expires: start + w.seconds,
		}
	}
	return out, nil
}

// ClientIP is the address the Express load balancer accepted.
// The balancer appends that address to X-Forwarded-For, so earlier values are ignored.
// Without the header, RemoteAddr is the direct peer (local development).
func ClientIP(r *http.Request) string {
	if forwarded := r.Header.Get("X-Forwarded-For"); forwarded != "" {
		parts := strings.Split(forwarded, ",")
		if ip := strings.TrimSpace(parts[len(parts)-1]); ip != "" {
			return ip
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return strings.TrimSpace(r.RemoteAddr)
	}
	return host
}
