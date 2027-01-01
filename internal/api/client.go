package api

import (
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"sync"

	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/auth"
)

// clients finds out where a request comes from.
type clients struct {
	proxies []netip.Prefix // the operator's reverse proxies
	logger  *slog.Logger
	warn    sync.Once
}

func (c *clients) of(r *http.Request) auth.Client {
	return auth.Client{Address: c.address(r), Browser: describeBrowser(r.UserAgent())}
}

// address returns the address of the person's computer. Anyone can send an
// X-Forwarded-For header, so it counts only when the connection comes from a
// listed proxy. Each proxy adds the address it saw at the end; reading from the
// end, the first address that is not a proxy's is the client, and whatever
// stands before it is the client's own claim.
func (c *clients) address(r *http.Request) netip.Addr {
	client := parseAddress(r.RemoteAddr)
	forwarded := r.Header.Values("X-Forwarded-For")
	if !c.isProxy(client) {
		if len(forwarded) > 0 {
			c.warn.Do(func() {
				c.logger.Warn("a request had an X-Forwarded-For header but did not come from a trusted proxy, so the header was ignored; " +
					"if MILE is behind a reverse proxy, put the proxy's address in MILE_TRUSTED_PROXIES. Logged once")
			})
		}
		return client
	}
	hops := strings.Split(strings.Join(forwarded, ","), ",")
	for i := len(hops) - 1; i >= 0; i-- {
		hop := parseAddress(strings.TrimSpace(hops[i]))
		if !hop.IsValid() {
			break // the nearest address known for certain
		}
		client = hop
		if !c.isProxy(hop) {
			break
		}
	}
	return client
}

func (c *clients) isProxy(a netip.Addr) bool {
	for _, prefix := range c.proxies {
		if prefix.Contains(a) {
			return true
		}
	}
	return false
}

// parseAddress reads an address with or without a port. It returns the zero
// address when the text is neither.
func parseAddress(text string) netip.Addr {
	a, err := netip.ParseAddr(strings.Trim(text, "[]"))
	if err != nil {
		withPort, err := netip.ParseAddrPort(text)
		if err != nil {
			return netip.Addr{}
		}
		a = withPort.Addr()
	}
	return a.Unmap().WithZone("")
}

// describeBrowser turns a User-Agent header into words a person recognises in
// their list of sessions. The header itself is not kept: it can identify someone.
func describeBrowser(agent string) string {
	find := func(names [][2]string) string {
		for _, n := range names {
			if strings.Contains(agent, n[0]) {
				return n[1]
			}
		}
		return ""
	}
	// The order matters: Edge and Opera also say Chrome, and Chrome says Safari.
	browser := find([][2]string{{"Edg", "Edge"}, {"OPR/", "Opera"}, {"Firefox/", "Firefox"}, {"FxiOS/", "Firefox"},
		{"Chrome/", "Chrome"}, {"CriOS/", "Chrome"}, {"Safari/", "Safari"}})
	system := find([][2]string{{"Windows", "Windows"}, {"Android", "Android"}, {"iPhone", "iPhone"}, {"iPad", "iPad"},
		{"Mac OS X", "macOS"}, {"CrOS", "ChromeOS"}, {"Linux", "Linux"}})
	if browser == "" || system == "" {
		return browser + system
	}
	return browser + " on " + system
}
