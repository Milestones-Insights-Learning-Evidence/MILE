package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/auth"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/authz"
)

var testPerson = auth.Session{
	ID: authz.ID{9}, Name: "منى", Email: "mona@acme.test",
	Caller: authz.Caller{ID: authz.ID{0xab, 1}, Grants: []authz.Grant{{Role: authz.SystemAdmin}, {Role: authz.HRAdmin, Department: authz.ID{0xcd}}}},
}

// fakeSessions knows one open session, whose token is "good".
type fakeSessions struct {
	err             error
	email, password string
	previous        string
	client          auth.Client
	signedOut       int
	current, next   string
}

func (f *fakeSessions) ChangePassword(ctx context.Context, session auth.Session, current, next string, client auth.Client) (string, time.Time, error) {
	if _, limited := ctx.Deadline(); !limited || session.ID != testPerson.ID {
		return "", time.Time{}, errors.New("no time limit, or another person")
	}
	f.current, f.next, f.client = current, next, client
	return "fresh", time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC), f.err
}

func (f *fakeSessions) SignIn(_ context.Context, email, password string, client auth.Client, previous string) (string, time.Time, error) {
	f.email, f.password, f.client, f.previous = email, password, client, previous
	return "good", time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC), f.err
}

func (f *fakeSessions) Authenticate(_ context.Context, token string) (auth.Session, error) {
	if token == "good" {
		return testPerson, nil
	}
	return auth.Session{}, auth.ErrNotSignedIn
}

func (f *fakeSessions) SignOut(_ context.Context, session auth.Session, client auth.Client) error {
	f.client = client
	f.signedOut++
	return f.err
}

const signInBody = `{"email": "mona@acme.test", "password": "the-private-password"}`

func sessionRequest(method, body, cookie string) *http.Request {
	r := httptest.NewRequest(method, "/api/v1/session", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	if cookie != "" {
		r.Header.Set("Cookie", cookie)
	}
	return r
}

func TestSignInAnswers(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		status int
		retry  string
	}{
		{"right", nil, http.StatusNoContent, ""},
		{"wrong", auth.ErrWrongCredentials, http.StatusUnauthorized, ""},
		{"too many", auth.TooManyAttempts{Wait: 90*time.Second + time.Millisecond}, http.StatusTooManyRequests, "91"},
		{"too busy", errors.Join(errors.New("wait"), context.DeadlineExceeded), http.StatusServiceUnavailable, "5"},
		{"a database error", errors.New("private database detail"), http.StatusInternalServerError, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var logs bytes.Buffer
			service := &fakeSessions{err: tc.err}
			options := testOptions(&logs)
			options.Setup, options.Sessions = &fakeSetup{}, service
			rr := httptest.NewRecorder()
			New(options).ServeHTTP(rr, sessionRequest(http.MethodPost, signInBody, "mile_session=old"))
			if rr.Code != tc.status || rr.Header().Get("Retry-After") != tc.retry {
				t.Fatalf("status %d, Retry-After %q; want %d, %q", rr.Code, rr.Header().Get("Retry-After"), tc.status, tc.retry)
			}
			if service.email != "mona@acme.test" || service.password != "the-private-password" || service.previous != "old" {
				t.Errorf("the service received %+v", service)
			}
			if got := rr.Header().Get("Set-Cookie") != ""; got != (tc.err == nil) {
				t.Errorf("Set-Cookie %q", rr.Header().Get("Set-Cookie"))
			}
			for _, private := range []string{"the-private-password", "mona@acme.test", "192.0.2.1"} {
				if strings.Contains(logs.String()+rr.Body.String(), private) {
					t.Errorf("%q appears in the log or the response", private)
				}
			}
			if strings.Contains(rr.Body.String(), "private database detail") {
				t.Error("the response repeats the database error")
			}
		})
	}
}

func TestSessionCookie(t *testing.T) {
	for _, tc := range []struct {
		secure bool
		want   string
	}{
		{true, "__Host-mile_session=good; Path=/; Expires=Sat, 02 Jan 2027 03:04:05 GMT; HttpOnly; Secure; SameSite=Lax"},
		{false, "mile_session=good; Path=/; Expires=Sat, 02 Jan 2027 03:04:05 GMT; HttpOnly; SameSite=Lax"},
	} {
		options := testOptions(&bytes.Buffer{})
		options.Setup, options.Sessions, options.SecureCookies = &fakeSetup{}, &fakeSessions{}, tc.secure
		app := New(options)
		rr := httptest.NewRecorder()
		app.ServeHTTP(rr, sessionRequest(http.MethodPost, signInBody, ""))
		if got := rr.Header().Get("Set-Cookie"); got != tc.want {
			t.Errorf("secure %v: %s\nwant %s", tc.secure, got, tc.want)
		}
		// Only this mode's own cookie counts.
		other := "mile_session=good"
		if !tc.secure {
			other = "__Host-mile_session=good"
		}
		rr = httptest.NewRecorder()
		app.ServeHTTP(rr, sessionRequest(http.MethodGet, "", other))
		if rr.Code != http.StatusUnauthorized {
			t.Errorf("secure %v: the other cookie answered %d; want 401", tc.secure, rr.Code)
		}
	}
}

func TestShowSessionAndSignOut(t *testing.T) {
	service, first := &fakeSessions{}, &fakeSetup{}
	options := testOptions(&bytes.Buffer{})
	options.Setup, options.Sessions = first, service
	app := New(options)
	do := func(method, cookie string) *httptest.ResponseRecorder {
		rr := httptest.NewRecorder()
		app.ServeHTTP(rr, sessionRequest(method, "", cookie))
		return rr
	}
	const person = `{"person":{"id":"ab010000-0000-0000-0000-000000000000","name":"منى","email":"mona@acme.test"},` +
		`"roles":[{"role":"system_admin"},{"role":"hr_admin","department_id":"cd000000-0000-0000-0000-000000000000"}],"needs_organisation":`
	if rr := do(http.MethodGet, "mile_session=good"); rr.Code != http.StatusOK || strings.TrimSpace(rr.Body.String()) != person+"true}" {
		t.Errorf("status %d, body %s", rr.Code, rr.Body)
	}
	first.organised = true
	if rr := do(http.MethodGet, "mile_session=good"); !strings.HasSuffix(strings.TrimSpace(rr.Body.String()), `"needs_organisation":false}`) {
		t.Errorf("with an organisation: %s", rr.Body)
	}

	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		if rr := do(method, ""); rr.Code != http.StatusUnauthorized || rr.Header().Get("Set-Cookie") != "" {
			t.Errorf("%s with no cookie: status %d, Set-Cookie %q", method, rr.Code, rr.Header().Get("Set-Cookie"))
		}
		if rr := do(method, "mile_session=ended"); rr.Code != http.StatusUnauthorized || !strings.Contains(rr.Header().Get("Set-Cookie"), "Max-Age=0") {
			t.Errorf("%s with an ended session: status %d, Set-Cookie %q", method, rr.Code, rr.Header().Get("Set-Cookie"))
		}
	}
	if service.signedOut != 0 {
		t.Error("a stranger signed someone out")
	}
	if rr := do(http.MethodDelete, "mile_session=good"); rr.Code != http.StatusNoContent || service.signedOut != 1 || !strings.Contains(rr.Header().Get("Set-Cookie"), "mile_session=; Path=/; Max-Age=0") {
		t.Errorf("sign out: status %d, %d ended, Set-Cookie %q", rr.Code, service.signedOut, rr.Header().Get("Set-Cookie"))
	}
	service.err = errors.New("the database is down")
	if rr := do(http.MethodDelete, "mile_session=good"); rr.Code != http.StatusInternalServerError || rr.Header().Get("Set-Cookie") != "" {
		t.Errorf("a failed sign-out: status %d, Set-Cookie %q; the session is still open, so the cookie must stay", rr.Code, rr.Header().Get("Set-Cookie"))
	}
}

func TestClientAddress(t *testing.T) {
	proxies := []netip.Prefix{netip.MustParsePrefix("10.0.0.5/32"), netip.MustParsePrefix("10.42.0.0/16"), netip.MustParsePrefix("fd00::/8")}
	for _, tc := range []struct {
		name, peer string
		forwarded  []string
		want       string
	}{
		{"direct", "41.33.10.7:5000", nil, "41.33.10.7"},
		{"direct, with a forged header", "41.33.10.7:5000", []string{"1.2.3.4"}, "41.33.10.7"},
		{"direct, claiming to be a proxy", "41.33.10.7:5000", []string{"1.2.3.4, 10.0.0.5"}, "41.33.10.7"},
		{"through the proxy", "10.0.0.5:5000", []string{"41.33.10.7"}, "41.33.10.7"},
		{"through the proxy, with a forged header", "10.0.0.5:5000", []string{"1.2.3.4, 41.33.10.7"}, "41.33.10.7"},
		{"forged in a header of its own", "10.0.0.5:5000", []string{"1.2.3.4", "41.33.10.7"}, "41.33.10.7"},
		{"through two proxies", "10.0.0.5:5000", []string{"1.2.3.4, 41.33.10.7, 10.42.3.3"}, "41.33.10.7"},
		{"the proxy itself", "10.0.0.5:5000", nil, "10.0.0.5"},
		{"text that is no address", "10.0.0.5:5000", []string{"41.33.10.7, unknown"}, "10.0.0.5"},
		{"an empty header", "10.0.0.5:5000", []string{""}, "10.0.0.5"},
		{"with a port", "10.0.0.5:5000", []string{"41.33.10.7:4711"}, "41.33.10.7"},
		{"IPv6", "[fd00::1]:5000", []string{"2001:db8::7"}, "2001:db8::7"},
		{"IPv6 with a port", "[fd00::1]:5000", []string{"[2001:db8::7]:4711"}, "2001:db8::7"},
		{"IPv4 written as IPv6", "[::ffff:10.0.0.5]:5000", []string{"::ffff:41.33.10.7"}, "41.33.10.7"},
	} {
		var logs bytes.Buffer
		c := &clients{proxies: proxies, logger: testOptions(&logs).Logger}
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = tc.peer
		for _, value := range tc.forwarded {
			r.Header.Add("X-Forwarded-For", value)
		}
		c.address(r)
		if got := c.address(r).String(); got != tc.want {
			t.Errorf("%s: %s; want %s", tc.name, got, tc.want)
		}
		warned := strings.Count(logs.String(), "MILE_TRUSTED_PROXIES")
		if want := map[bool]int{true: 1}[strings.HasPrefix(tc.peer, "41.") && tc.forwarded != nil]; warned != want {
			t.Errorf("%s: %d warnings; want %d", tc.name, warned, want)
		}
		if strings.Contains(logs.String(), "41.33") {
			t.Errorf("%s: the log has an address", tc.name)
		}
	}
}

func TestSignInUsesTheTrustedProxies(t *testing.T) {
	service := &fakeSessions{}
	options := testOptions(&bytes.Buffer{})
	options.Setup, options.Sessions = &fakeSetup{}, service
	options.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("192.0.2.1/32")} // httptest's client
	r := sessionRequest(http.MethodPost, signInBody, "")
	r.Header.Set("X-Forwarded-For", "41.33.10.7")
	r.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:140.0) Gecko/20100101 Firefox/140.0")
	New(options).ServeHTTP(httptest.NewRecorder(), r)
	if service.client.Address.String() != "41.33.10.7" || service.client.Browser != "Firefox on Windows" {
		t.Errorf("client %+v", service.client)
	}
}

func TestDescribeBrowser(t *testing.T) {
	for agent, want := range map[string]string{
		"": "", "curl/8.9.1": "",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36":                        "Chrome on Windows",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36 Edg/140.0.0.0":          "Edge on Windows",
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15":                  "Safari on macOS",
		"Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) CriOS/140.0 Mobile/15E148 Safari/604.1": "Chrome on iPhone",
		"Mozilla/5.0 (Linux; Android 10; K) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Mobile Safari/537.36":                        "Chrome on Android",
		"Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0":                                                                 "Firefox on Linux",
	} {
		if got := describeBrowser(agent); got != want {
			t.Errorf("%s: %q; want %q", agent, got, want)
		}
	}
}

func TestSignInRefusesOtherSitesAndUnknownFields(t *testing.T) {
	service := &fakeSessions{}
	options := testOptions(&bytes.Buffer{})
	options.Setup, options.Sessions = &fakeSetup{}, service
	app := New(options)
	r := sessionRequest(http.MethodPost, signInBody, "")
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	rr := httptest.NewRecorder()
	app.ServeHTTP(rr, r)
	if rr.Code != http.StatusForbidden {
		t.Errorf("another site: status %d; want 403", rr.Code)
	}
	rr = httptest.NewRecorder()
	app.ServeHTTP(rr, sessionRequest(http.MethodPost, `{"username": "mona"}`, ""))
	var p problem
	if err := json.Unmarshal(rr.Body.Bytes(), &p); err != nil || rr.Code != http.StatusBadRequest || service.email != "" {
		t.Errorf("an unknown field: status %d, err %v", rr.Code, err)
	}
}

func TestChangePasswordAnswers(t *testing.T) {
	const good = `{"current_password": "the-old-password", "new_password": "the-new-password"}`
	for _, tc := range []struct {
		name, body, cookie string
		err                error
		unorganised        bool
		status             int
		answer             string
	}{
		{"right", good, "good", nil, false, http.StatusNoContent, ""},
		{"wrong", good, "good", auth.ErrWrongCredentials, false, http.StatusUnprocessableEntity, `"errors":{"current_password":"invalid"}`},
		{"short", `{"current_password": "the-old-password", "new_password": "short"}`, "good", nil, false, http.StatusUnprocessableEntity, `"errors":{"new_password":"too_short"}`},
		{"empty", `{}`, "good", nil, false, http.StatusUnprocessableEntity, `"errors":{"current_password":"required","new_password":"required"}`},
		{"too many", good, "good", auth.TooManyAttempts{Wait: time.Minute}, false, http.StatusTooManyRequests, "Try again later"},
		{"too busy", good, "good", context.DeadlineExceeded, false, http.StatusServiceUnavailable, "busy"},
		{"a database error", good, "good", errors.New("private database detail"), false, http.StatusInternalServerError, "could not be completed"},
		{"a stranger", good, "other", nil, false, http.StatusUnauthorized, "Sign in first"},
		{"before the organisation", good, "good", nil, true, http.StatusConflict, "organisation first"},
	} {
		var logs bytes.Buffer
		service := &fakeSessions{err: tc.err}
		options := testOptions(&logs)
		options.Setup, options.Sessions = &fakeSetup{done: true, organised: !tc.unorganised}, service
		rr := send(New(options), http.MethodPut, "/api/v1/session/password", tc.body, "mile_session="+tc.cookie)
		if rr.Code != tc.status || !strings.Contains(rr.Body.String(), tc.answer) {
			t.Errorf("%s: status %d, body %s; want %d, %q", tc.name, rr.Code, rr.Body, tc.status, tc.answer)
		}
		if got := strings.HasPrefix(rr.Header().Get("Set-Cookie"), "mile_session=fresh;"); got != (tc.status == http.StatusNoContent) {
			t.Errorf("%s: Set-Cookie %q", tc.name, rr.Header().Get("Set-Cookie"))
		}
		asked := service.current == "the-old-password" && service.next == "the-new-password"
		if want := tc.body == good && tc.cookie == "good" && !tc.unorganised; asked != want {
			t.Errorf("%s: the service was asked: %v; want %v", tc.name, asked, want)
		}
		for _, private := range []string{"the-old-password", "the-new-password", "private database detail"} {
			if strings.Contains(rr.Body.String(), private) || private != "private database detail" && strings.Contains(logs.String(), private) {
				t.Errorf("%s: %q appears in the log or the answer", tc.name, private)
			}
		}
	}
}
