package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/authz"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/input"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/people"
)

// fakePeople writes down each call, and answers with err.
type fakePeople struct {
	err   error
	calls []string
}

func (f *fakePeople) note(caller authz.Caller, format string, args ...any) error {
	who := "a stranger"
	if caller.ID == testPerson.Caller.ID {
		who = "Mona"
	}
	f.calls = append(f.calls, who+": "+fmt.Sprintf(format, args...))
	return f.err
}

var testLink = people.Link{Person: authz.ID{0xee}, Token: "the-secret-token", Expires: time.Date(2027, 1, 8, 9, 0, 0, 0, time.FixedZone("", 7200))}

func (f *fakePeople) Invite(_ context.Context, c authz.Caller, in people.Invitation) (people.Link, error) {
	return testLink, f.note(c, "invite %+v", in)
}

func (f *fakePeople) InviteAgain(_ context.Context, c authz.Caller, person authz.ID) (people.Link, error) {
	return testLink, f.note(c, "invite again %s", authz.FormatID(person))
}

func (f *fakePeople) Invited(_ context.Context, token string) (people.Person, error) {
	return people.Person{Name: "عمر", Email: "omar@acme.test"}, f.note(authz.Caller{}, "open %s", token)
}

func (f *fakePeople) Join(ctx context.Context, token, password string) error {
	if _, limited := ctx.Deadline(); !limited {
		return errors.New("no time limit")
	}
	return f.note(authz.Caller{}, "join %s %s", token, password)
}

func (f *fakePeople) ResetPassword(_ context.Context, c authz.Caller, person authz.ID) (people.Link, error) {
	return testLink, f.note(c, "reset %s", authz.FormatID(person))
}

func (f *fakePeople) Resetting(_ context.Context, token string) (people.Person, error) {
	return people.Person{Name: "عمر", Email: "omar@acme.test"}, f.note(authz.Caller{}, "open reset %s", token)
}

func (f *fakePeople) Reset(ctx context.Context, token, password string) error {
	if _, limited := ctx.Deadline(); !limited {
		return errors.New("no time limit")
	}
	return f.note(authz.Caller{}, "use reset %s %s", token, password)
}

func (f *fakePeople) CreateCohort(_ context.Context, c authz.Caller, in people.NewCohort) (authz.ID, error) {
	return authz.ID{0xcc}, f.note(c, "cohort %+v", in)
}

func (f *fakePeople) Cohorts(_ context.Context, c authz.Caller) ([]people.Cohort, error) {
	day := time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)
	return []people.Cohort{{ID: authz.ID{0xcc}, Department: authz.ID{0xcd}, Name: "Spring", StartsOn: day, EndsOn: day.AddDate(0, 2, 0)}}, f.note(c, "cohorts")
}

const (
	personID = "ee000000-0000-0000-0000-000000000000"
	cohortID = "cc000000-0000-0000-0000-000000000000"
	linkJSON = `{"person_id":"` + personID + `","link":"https://mile.example.org/join#the-secret-token","expires_at":"2027-01-08T07:00:00Z"}`
)

var peopleRequests = []struct {
	method, path, body string
	signedIn           bool // whether the route needs it
	call, answer       string
}{
	{"POST", "/api/v1/invitations", `{"name": "Omar", "email": "omar@acme.test", "cohort_id": "` + cohortID + `"}`, true,
		"Mona: invite {Name:Omar Email:omar@acme.test Cohort:" + cohortID + " Roles:[]}", linkJSON},
	{"POST", "/api/v1/invitations", `{"name": "Omar", "email": "omar@acme.test", "roles": [{"role": "mentor", "department_id": "d"}, {"role": "system_admin"}]}`, true,
		"Mona: invite {Name:Omar Email:omar@acme.test Cohort: Roles:[{Role:mentor Department:d} {Role:system_admin Department:}]}", linkJSON},
	{"POST", "/api/v1/people/" + personID + "/invitation", "", true, "Mona: invite again " + personID, linkJSON},
	{"GET", "/api/v1/cohorts", "", true, "Mona: cohorts", `{"cohorts":[{"id":"` + cohortID + `","department_id":"cd000000-0000-0000-0000-000000000000","name":"Spring","starts_on":"2027-02-01","ends_on":"2027-04-01"}]}`},
	{"POST", "/api/v1/cohorts", `{"name": "Spring", "department_id": "d", "starts_on": "2027-02-01", "ends_on": "2027-04-01"}`, true,
		"Mona: cohort {Name:Spring Department:d StartsOn:2027-02-01 EndsOn:2027-04-01}", `{"id":"` + cohortID + `"}`},
	{"POST", "/api/v1/join/owner", `{"token": "the-secret-token"}`, false, "a stranger: open the-secret-token", `{"name":"عمر","email":"omar@acme.test"}`},
	{"POST", "/api/v1/join", `{"token": "the-secret-token", "password": "the-private-password"}`, false, "a stranger: join the-secret-token the-private-password", ""},
	{"POST", "/api/v1/people/" + personID + "/password-reset", "", true, "Mona: reset " + personID, strings.Replace(linkJSON, "/join#", "/reset#", 1)},
	{"POST", "/api/v1/reset/owner", `{"token": "the-secret-token"}`, false, "a stranger: open reset the-secret-token", `{"name":"عمر","email":"omar@acme.test"}`},
	{"POST", "/api/v1/reset", `{"token": "the-secret-token", "password": "the-private-password"}`, false, "a stranger: use reset the-secret-token the-private-password", ""},
}

func peopleApp(logs *bytes.Buffer, service *fakePeople, organised bool) http.Handler {
	options := testOptions(logs)
	options.Setup, options.Sessions, options.People = &fakeSetup{done: true, organised: organised}, &fakeSessions{}, service
	options.PublicURL = "https://mile.example.org"
	return New(options)
}

func send(app http.Handler, method, path, body, cookie string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	if cookie != "" {
		r.Header.Set("Cookie", cookie)
	}
	rr := httptest.NewRecorder()
	app.ServeHTTP(rr, r)
	return rr
}

func TestPeopleRoutes(t *testing.T) {
	for _, tc := range peopleRequests {
		name := tc.method + " " + tc.path
		var logs bytes.Buffer
		service := &fakePeople{}
		cookie := ""
		if tc.signedIn {
			cookie = "mile_session=good"
		}
		rr := send(peopleApp(&logs, service, true), tc.method, tc.path, tc.body, cookie)
		want := http.StatusOK
		if tc.answer == "" {
			want = http.StatusNoContent
		}
		if rr.Code != want || strings.TrimSpace(rr.Body.String()) != tc.answer {
			t.Errorf("%s: status %d, body %s; want %d, %s", name, rr.Code, rr.Body, want, tc.answer)
		}
		if len(service.calls) != 1 || service.calls[0] != tc.call {
			t.Errorf("%s: calls %q; want %q", name, service.calls, tc.call)
		}
		for _, private := range []string{"the-secret-token", "the-private-password", "omar@acme.test", "Omar"} {
			if strings.Contains(logs.String(), private) {
				t.Errorf("%s: %q is in the log", name, private)
			}
		}

		// Without a session, or before the organisation exists, nothing happens.
		service.calls = nil
		stranger := send(peopleApp(&logs, service, true), tc.method, tc.path, tc.body, "")
		early := send(peopleApp(&logs, service, false), tc.method, tc.path, tc.body, "mile_session=good")
		if tc.signedIn && (stranger.Code != http.StatusUnauthorized || early.Code != http.StatusConflict || len(service.calls) != 0) {
			t.Errorf("%s: a stranger got %d, and before the organisation %d; calls %q", name, stranger.Code, early.Code, service.calls)
		}
	}
}

func TestPeopleRefusals(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		body   string
	}{
		{input.Invalid{"email": input.Taken}, http.StatusUnprocessableEntity, `"errors":{"email":"taken"}`},
		{authz.ErrForbidden, http.StatusForbidden, "not allowed"},
		{authz.ErrNotFound, http.StatusNotFound, "no such record"},
		{people.ErrBadLink, http.StatusNotFound, "Ask for a new one"},
		{people.ErrNotWaiting, http.StatusConflict, "already joined"},
		{people.ErrNotJoined, http.StatusConflict, "no password to reset"},
		{context.DeadlineExceeded, http.StatusServiceUnavailable, "busy"},
		{errors.New("private database detail"), http.StatusInternalServerError, "could not be completed"},
	} {
		for _, request := range peopleRequests {
			service := &fakePeople{err: fmt.Errorf("wrapped: %w", tc.err)}
			rr := send(peopleApp(&bytes.Buffer{}, service, true), request.method, request.path, request.body, "mile_session=good")
			if rr.Code != tc.status || !strings.Contains(rr.Body.String(), tc.body) {
				t.Errorf("%s %s, %v: status %d, body %s; want %d, %q", request.method, request.path, tc.err, rr.Code, rr.Body, tc.status, tc.body)
			}
			for _, private := range []string{"private database detail", "the-secret-token"} {
				if strings.Contains(rr.Body.String(), private) {
					t.Errorf("%s %s, %v: the answer holds %q", request.method, request.path, tc.err, private)
				}
			}
		}
	}
	service := &fakePeople{}
	if rr := send(peopleApp(&bytes.Buffer{}, service, true), "POST", "/api/v1/people/mona/invitation", "", "mile_session=good"); rr.Code != http.StatusNotFound || len(service.calls) != 0 {
		t.Errorf("a person who is not an id: status %d, calls %q", rr.Code, service.calls)
	}
}
