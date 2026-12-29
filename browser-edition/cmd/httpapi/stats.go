package main

import (
	"net/url"
	"strings"
	"sync"
	"time"
)

// productStats stores privacy-preserving, in-memory aggregate product counters.
// It NEVER records IPs, session IDs, nicknames, user-agents, full URLs, or any
// identifier that could link activity to an individual player.
type productStats struct {
	mu               sync.Mutex
	startedAt        time.Time
	matchesStarted   int64
	matchesCompleted int64
	startedByMode    map[string]int64
	completedByMode  map[string]int64
	startedByVariant map[string]int64
	startedBySize    map[string]int64
	origins          map[string]int64
}

func newProductStats() *productStats {
	return &productStats{
		startedAt:        time.Now().UTC(),
		startedByMode:    map[string]int64{},
		completedByMode:  map[string]int64{},
		startedByVariant: map[string]int64{},
		startedBySize:    map[string]int64{},
		origins:          map[string]int64{},
	}
}

func normalizeStatsVariant(variant string) string {
	if strings.EqualFold(strings.TrimSpace(variant), "mineiro") {
		return "mineiro"
	}
	return "paulista"
}

func normalizeStatsSize(numPlayers int) string {
	if numPlayers == 4 {
		return "4p"
	}
	return "2p"
}

// classifyOriginBucket reduces a raw Referer header into one of five coarse,
// non-identifying buckets ("direct", "search", "social", "github", "other").
// Query strings, paths, and arbitrary external hostnames are never stored.
func classifyOriginBucket(referer, requestHost string) string {
	ref := strings.TrimSpace(referer)
	if ref == "" {
		return "direct"
	}
	u, err := url.Parse(ref)
	if err != nil || strings.TrimSpace(u.Hostname()) == "" {
		return "other"
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	reqHost := strings.ToLower(strings.TrimSpace(requestHost))
	if idx := strings.IndexByte(reqHost, ':'); idx >= 0 {
		reqHost = reqHost[:idx]
	}
	if host == "localhost" || host == "127.0.0.1" || host == "::1" || host == "truco.jvguidi.com.br" || (reqHost != "" && host == reqHost) {
		return "direct"
	}
	if isSearchHost(host) {
		return "search"
	}
	if isSocialHost(host) {
		return "social"
	}
	if host == "github.com" || strings.HasSuffix(host, ".github.com") {
		return "github"
	}
	return "other"
}

func matchesHostOrSubdomain(host, domain string) bool {
	return host == domain || strings.HasSuffix(host, "."+domain)
}

func isSearchHost(host string) bool {
	if host == "google.com" || strings.HasPrefix(host, "www.google.") || strings.HasPrefix(host, "google.") || strings.Contains(host, ".google.") {
		return true
	}
	for _, domain := range []string{
		"bing.com",
		"duckduckgo.com",
		"search.yahoo.com",
		"br.search.yahoo.com",
		"yahoo.com",
		"ecosia.org",
		"search.brave.com",
		"yandex.com",
		"yandex.ru",
		"startpage.com",
		"qwant.com",
		"kagi.com",
	} {
		if matchesHostOrSubdomain(host, domain) {
			return true
		}
	}
	return false
}

func isSocialHost(host string) bool {
	for _, domain := range []string{
		"t.co",
		"x.com",
		"twitter.com",
		"facebook.com",
		"fb.com",
		"instagram.com",
		"whatsapp.com",
		"wa.me",
		"t.me",
		"telegram.org",
		"reddit.com",
		"linkedin.com",
		"lnkd.in",
		"youtube.com",
		"youtu.be",
		"tiktok.com",
		"discord.com",
		"bsky.app",
		"threads.net",
		"news.ycombinator.com",
	} {
		if matchesHostOrSubdomain(host, domain) {
			return true
		}
	}
	return false
}

func (ps *productStats) recordMatchStarted(mode, variant string, numPlayers int, originBucket string) {
	if ps == nil {
		return
	}
	v := normalizeStatsVariant(variant)
	sz := normalizeStatsSize(numPlayers)
	if mode == "" {
		mode = "solo"
	}
	ps.mu.Lock()
	defer ps.mu.Unlock()
	ps.matchesStarted++
	ps.startedByMode[mode]++
	ps.startedByVariant[v]++
	ps.startedBySize[sz]++
	if originBucket != "" {
		ps.origins[originBucket]++
	}
}

func (ps *productStats) recordMatchCompleted(mode, variant string) {
	if ps == nil {
		return
	}
	v := normalizeStatsVariant(variant)
	if mode == "" {
		mode = "solo"
	}
	ps.mu.Lock()
	defer ps.mu.Unlock()
	ps.matchesCompleted++
	ps.completedByMode[mode]++
	// Keep variant key normalized even if completed map isn't split by variant.
	_ = v
}

func copyCounts(src map[string]int64) map[string]int64 {
	out := make(map[string]int64, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

func (ps *productStats) snapshot(bi buildInfo) map[string]interface{} {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	out := map[string]interface{}{
		"ok":               true,
		"commit":           bi.Commit,
		"startedAt":        ps.startedAt.Format(time.RFC3339),
		"matchesStarted":   ps.matchesStarted,
		"matchesCompleted": ps.matchesCompleted,
		"byMode": map[string]interface{}{
			"started":   copyCounts(ps.startedByMode),
			"completed": copyCounts(ps.completedByMode),
		},
		"byVariant": copyCounts(ps.startedByVariant),
		"bySize":    copyCounts(ps.startedBySize),
		"origins":   copyCounts(ps.origins),
	}
	if bi.BuildTime != "" {
		out["buildTime"] = bi.BuildTime
	}
	return out
}
