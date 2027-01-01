package auth

import (
	"net/netip"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestLimiter(t *testing.T) {
	now := time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC)
	l := NewLimiter(2, time.Minute)
	l.now = func() time.Time { return now }
	take := func(key string, want time.Duration) {
		t.Helper()
		if got := l.Take(key); got != want {
			t.Errorf("Take(%s) at %s: wait %v; want %v", key, now.Format("15:04:05"), got, want)
		}
	}
	take("a", 0)
	now = now.Add(20 * time.Second)
	take("a", 0)
	take("a", 40*time.Second) // the period started at the first attempt
	take("b", 0)              // keys do not share
	l.Return("a")
	take("a", 0)
	take("a", 40*time.Second)
	now = now.Add(40 * time.Second)
	take("a", 0)
	take("a", 0)
	take("a", time.Minute)
	l.Return("never taken")
	if len(l.attempts) != 2 {
		t.Errorf("%d keys; want 2", len(l.attempts))
	}
}

func TestLimiterCountsAttemptsAtTheSameMoment(t *testing.T) {
	l := NewLimiter(5, time.Minute)
	var allowed atomic.Int32
	var group sync.WaitGroup
	for range 50 {
		group.Go(func() {
			if l.Take("a") == 0 {
				allowed.Add(1)
			}
		})
	}
	group.Wait()
	if allowed.Load() != 5 {
		t.Errorf("%d allowed; want 5", allowed.Load())
	}
}

func TestLimiterMemoryIsBounded(t *testing.T) {
	now := time.Now()
	l := NewLimiter(1, time.Minute)
	l.now = func() time.Time { return now }
	for i := range maxLimited + 5 {
		if l.Take(strconv.Itoa(i)) != 0 {
			t.Fatal("a new key was refused")
		}
	}
	if n := len(l.attempts); n > maxLimited || n < maxLimited*8/10 {
		t.Errorf("%d keys; want at most %d, and most of them kept", n, maxLimited)
	}
	now = now.Add(time.Hour)
	for i := range maxLimited { // makes room again, now from ended periods
		l.Take("later " + strconv.Itoa(i))
	}
	if n := len(l.attempts); n > maxLimited {
		t.Errorf("%d keys; want at most %d", n, maxLimited)
	}
}

func TestAddressKey(t *testing.T) {
	for address, want := range map[string]string{
		"41.33.10.7":              "41.33.10.7",
		"::ffff:41.33.10.7":       "41.33.10.7",
		"2001:db8:1:2:aaaa::1":    "2001:db8:1:2::/64",
		"2001:db8:1:2:bbbb::9%e0": "2001:db8:1:2::/64",
	} {
		if got := AddressKey(netip.MustParseAddr(address)); got != want {
			t.Errorf("%s: %s; want %s", address, got, want)
		}
	}
	if AddressKey(netip.Addr{}) == "" {
		t.Error("an unknown address needs a key too")
	}
}
