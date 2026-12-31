package setup

import (
	"errors"
	"maps"
	"net/mail"
	"slices"
	"strings"
	"time"
	_ "time/tzdata" // the container image has no time-zone files of its own
	"unicode"
	"unicode/utf8"

	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/auth"
)

// Administrator is the first person to have an account.
type Administrator struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

// clean returns the input in the form it is stored in, and what is wrong with it.
func (in Administrator) clean() (Administrator, Invalid) {
	invalid := Invalid{}
	in.Name = cleanName(in.Name, "name", invalid)
	in.Email = cleanEmail(in.Email, "email", invalid)
	checkPassword(in.Password, "password", invalid)
	return in, invalid
}

// Organisation is what MILE needs to know before anyone can work in it.
type Organisation struct {
	Name       string `json:"organisation"`
	Department string `json:"department"`
	// TimeZone is a name from the IANA database, such as Africa/Cairo.
	TimeZone string `json:"time_zone"`
	// WorkingDays are the days of the working week; 0 is Sunday.
	WorkingDays []int `json:"working_days"`
}

// clean returns the input in the form it is stored in, and what is wrong with it.
func (in Organisation) clean() (Organisation, Invalid) {
	invalid := Invalid{}
	in.Name = cleanName(in.Name, "organisation", invalid)
	in.Department = cleanName(in.Department, "department", invalid)
	checkTimeZone(in.TimeZone, "time_zone", invalid)
	in.WorkingDays = slices.Clone(in.WorkingDays)
	slices.Sort(in.WorkingDays)
	checkWorkingDays(in.WorkingDays, "working_days", invalid)
	return in, invalid
}

// Invalid says what is wrong with the input: a code for each field, which the
// interface turns into a sentence in the reader's language.
type Invalid map[string]string

const (
	codeRequired = "required"
	codeTooLong  = "too_long"
	codeTooShort = "too_short"
	codeInvalid  = "invalid"
)

func (v Invalid) Error() string {
	return "invalid setup input: " + strings.Join(slices.Sorted(maps.Keys(v)), ", ")
}

func cleanName(name, field string, invalid Invalid) string {
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		invalid[field] = codeRequired
	case !utf8.ValidString(name) || strings.ContainsFunc(name, unicode.IsControl):
		invalid[field] = codeInvalid
	case utf8.RuneCountInString(name) > 200:
		invalid[field] = codeTooLong
	}
	return name
}

// cleanEmail accepts a plain address and stores it in lower case, so one person
// cannot have two accounts that differ only in capitals.
func cleanEmail(email, field string, invalid Invalid) string {
	email = strings.ToLower(strings.TrimSpace(email))
	parsed, err := mail.ParseAddress(email)
	switch {
	case email == "":
		invalid[field] = codeRequired
	case len(email) > 254: // the longest address that mail can be sent to
		invalid[field] = codeTooLong
	case err != nil || parsed.Address != email || strings.ContainsFunc(email, func(c rune) bool { return c <= ' ' || c > '~' }):
		invalid[field] = codeInvalid
	}
	return email
}

func checkTimeZone(name, field string, invalid Invalid) {
	if name == "" {
		invalid[field] = codeRequired
		return
	}
	// "Local" would mean whatever the server's own clock is set to.
	if _, err := time.LoadLocation(name); err != nil || name == "Local" {
		invalid[field] = codeInvalid
	}
}

// checkWorkingDays expects sorted days.
func checkWorkingDays(days []int, field string, invalid Invalid) {
	switch {
	case len(days) == 0:
		invalid[field] = codeRequired
	case days[0] < 0 || days[len(days)-1] > 6 || len(slices.Compact(slices.Clone(days))) != len(days):
		invalid[field] = codeInvalid
	}
}

func checkPassword(password, field string, invalid Invalid) {
	err := auth.CheckNewPassword(password)
	switch {
	case password == "":
		invalid[field] = codeRequired
	case errors.Is(err, auth.ErrPasswordTooShort):
		invalid[field] = codeTooShort
	case errors.Is(err, auth.ErrPasswordTooLong):
		invalid[field] = codeTooLong
	case err != nil:
		invalid[field] = codeInvalid
	}
}
