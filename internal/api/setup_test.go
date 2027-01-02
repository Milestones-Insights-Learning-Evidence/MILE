package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/authz"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/input"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/setup"
)

type fakeSetup struct {
	done, secretless, organised bool
	organisation                setup.Organisation
	caller                      authz.Caller
	err                         error
	secret                      string
	in                          setup.Administrator
	calls                       int
}

func (f *fakeSetup) NeedsAdministrator(context.Context) (bool, error) { return !f.done, f.err }
func (f *fakeSetup) SecretConfigured() bool                           { return !f.secretless }
func (f *fakeSetup) CreateAdministrator(_ context.Context, secret string, in setup.Administrator) error {
	f.secret, f.in, f.calls = secret, in, f.calls+1
	return f.err
}

func (f *fakeSetup) NeedsOrganisation(context.Context) (bool, error) { return !f.organised, nil }
func (f *fakeSetup) CreateOrganisation(_ context.Context, caller authz.Caller, in setup.Organisation) error {
	f.caller, f.organisation, f.calls = caller, in, f.calls+1
	return f.err
}

const setupBody = `{"setup_secret": "the-setup-secret", "name": "Mona", "email": "mona@acme.test", "password": "the-private-password"}`

func postSetup(app http.Handler, body string, headers map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/api/v1/setup", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	for name, value := range headers {
		r.Header.Set(name, value)
	}
	rr := httptest.NewRecorder()
	app.ServeHTTP(rr, r)
	return rr
}

func TestSetupStatus(t *testing.T) {
	for _, tc := range []struct {
		service fakeSetup
		want    string
	}{
		{fakeSetup{}, `{"needed":true,"secret_configured":true}`},
		{fakeSetup{secretless: true}, `{"needed":true,"secret_configured":false}`},
		{fakeSetup{done: true}, `{"needed":false}`},
	} {
		options := testOptions(&bytes.Buffer{})
		options.Setup = &tc.service
		options.Sessions = &fakeSessions{}
		rr := httptest.NewRecorder()
		New(options).ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/v1/setup", nil))
		if got := strings.TrimSpace(rr.Body.String()); rr.Code != http.StatusOK || got != tc.want {
			t.Errorf("status %d, body %s; want 200, %s", rr.Code, got, tc.want)
		}
	}
}

func TestSetupAnswers(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		status int
	}{
		{"done", nil, http.StatusNoContent},
		{"already set up", setup.ErrDone, http.StatusConflict},
		{"no secret on the server", setup.ErrNoSecret, http.StatusForbidden},
		{"wrong secret", setup.ErrWrongSecret, http.StatusForbidden},
		{"invalid input", input.Invalid{"email": "invalid"}, http.StatusUnprocessableEntity},
		{"a database error", fmt.Errorf("set up: %w", errors.New("private database detail")), http.StatusInternalServerError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var logs bytes.Buffer
			service := &fakeSetup{err: tc.err}
			options := testOptions(&logs)
			options.Setup = service
			options.Sessions = &fakeSessions{}
			rr := postSetup(New(options), setupBody, nil)
			if rr.Code != tc.status {
				t.Fatalf("status %d; want %d: %s", rr.Code, tc.status, rr.Body)
			}
			if service.secret != "the-setup-secret" || service.in.Name != "Mona" || service.in.Email != "mona@acme.test" || service.in.Password != "the-private-password" {
				t.Errorf("the service received %q, %+v", service.secret, service.in)
			}
			if tc.err != nil {
				assertProblem(t, rr, tc.status)
			}
			if tc.status == http.StatusUnprocessableEntity {
				var p problem
				if err := json.Unmarshal(rr.Body.Bytes(), &p); err != nil || !maps.Equal(p.Errors, map[string]string{"email": "invalid"}) {
					t.Errorf("errors %v, err %v", p.Errors, err)
				}
			}
			for _, private := range []string{"the-setup-secret", "the-private-password", "mona@acme.test"} {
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

func TestSetupRefusesBadRequests(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		headers    map[string]string
		status     int
	}{
		{"not JSON", "hello", nil, http.StatusBadRequest},
		{"empty", "", nil, http.StatusBadRequest},
		{"a misspelt field", `{"e-mail": "mona@acme.test"}`, nil, http.StatusBadRequest},
		{"two values", setupBody + setupBody, nil, http.StatusBadRequest},
		{"text after it", setupBody + "x", nil, http.StatusBadRequest},
		{"a wrong type", `{"name": 5}`, nil, http.StatusBadRequest},
		{"a form", setupBody, map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, http.StatusUnsupportedMediaType},
		{"plain text", setupBody, map[string]string{"Content-Type": "text/plain"}, http.StatusUnsupportedMediaType},
		{"another site", setupBody, map[string]string{"Sec-Fetch-Site": "cross-site"}, http.StatusForbidden},
		{"another site, older browser", setupBody, map[string]string{"Origin": "https://evil.example"}, http.StatusForbidden},
		{"too large", `{"name": "` + strings.Repeat("a", 2000) + `"}`, nil, http.StatusRequestEntityTooLarge},
	} {
		service := &fakeSetup{}
		options := testOptions(&bytes.Buffer{})
		options.Setup = service
		options.Sessions = &fakeSessions{}
		rr := postSetup(New(options), tc.body, tc.headers)
		if rr.Code != tc.status || service.calls != 0 {
			t.Errorf("%s: status %d, %d calls; want %d and none", tc.name, rr.Code, service.calls, tc.status)
		}
	}
}

func TestSetupMethodsAndSameSite(t *testing.T) {
	options := testOptions(&bytes.Buffer{})
	options.Setup = &fakeSetup{}
	options.Sessions = &fakeSessions{}
	app := New(options)
	rr := httptest.NewRecorder()
	app.ServeHTTP(rr, httptest.NewRequest(http.MethodDelete, "/api/v1/setup", nil))
	if rr.Code != http.StatusMethodNotAllowed || rr.Header().Get("Allow") != "GET, HEAD, POST" {
		t.Errorf("DELETE: status %d, Allow %q", rr.Code, rr.Header().Get("Allow"))
	}
	if rr := postSetup(app, setupBody, map[string]string{"Sec-Fetch-Site": "same-origin", "Content-Type": "application/json; charset=utf-8"}); rr.Code != http.StatusNoContent {
		t.Errorf("our own page: status %d; want 204", rr.Code)
	}
}

func TestWrongSetupSecretsAreLimited(t *testing.T) {
	service := &fakeSetup{err: setup.ErrWrongSecret}
	options := testOptions(&bytes.Buffer{})
	options.Setup, options.Sessions = service, &fakeSessions{}
	app := New(options)
	for range 10 {
		if rr := postSetup(app, setupBody, nil); rr.Code != http.StatusForbidden {
			t.Fatalf("status %d; want 403", rr.Code)
		}
	}
	rr := postSetup(app, setupBody, nil)
	if rr.Code != http.StatusTooManyRequests || rr.Header().Get("Retry-After") == "" || service.calls != 10 {
		t.Errorf("status %d, Retry-After %q, %d calls; want 429 before the service is asked", rr.Code, rr.Header().Get("Retry-After"), service.calls)
	}
}

func TestCreateOrganisationRoute(t *testing.T) {
	const body = `{"organisation": "Acme", "department": "Backend", "time_zone": "Africa/Cairo", "working_days": [0, 1]}`
	for _, tc := range []struct {
		name     string
		signedIn bool
		err      error
		status   int
	}{
		{"done", true, nil, http.StatusNoContent},
		{"not signed in", false, nil, http.StatusUnauthorized},
		{"not the system administrator", true, authz.ErrForbidden, http.StatusForbidden},
		{"already there", true, setup.ErrDone, http.StatusConflict},
		{"invalid", true, input.Invalid{"time_zone": "invalid"}, http.StatusUnprocessableEntity},
		{"a database error", true, errors.New("private database detail"), http.StatusInternalServerError},
	} {
		service := &fakeSetup{err: tc.err}
		options := testOptions(&bytes.Buffer{})
		options.Setup, options.Sessions = service, &fakeSessions{}
		r := httptest.NewRequest(http.MethodPost, "/api/v1/setup/organisation", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if tc.signedIn {
			r.AddCookie(&http.Cookie{Name: "mile_session", Value: "good"})
		}
		rr := httptest.NewRecorder()
		New(options).ServeHTTP(rr, r)
		if rr.Code != tc.status || strings.Contains(rr.Body.String(), "private") {
			t.Errorf("%s: status %d, body %s; want %d", tc.name, rr.Code, rr.Body, tc.status)
		}
		if !tc.signedIn {
			if service.calls != 0 {
				t.Errorf("%s: the service was asked", tc.name)
			}
			continue
		}
		if service.caller.ID != testPerson.Caller.ID || service.organisation.Name != "Acme" || service.organisation.TimeZone != "Africa/Cairo" || len(service.organisation.WorkingDays) != 2 {
			t.Errorf("%s: the service received %+v, %+v", tc.name, service.caller, service.organisation)
		}
	}
}
