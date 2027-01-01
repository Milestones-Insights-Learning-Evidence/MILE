// Package input checks what people type, by the same rules in every form.
package input

import (
	"errors"
	"maps"
	"net/mail"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/auth"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/authz"
)

// Invalid says what is wrong with the input: a code for each field, which the
// interface turns into a sentence in the reader's language.
type Invalid map[string]string

const (
	Required = "required"
	TooLong  = "too_long"
	TooShort = "too_short"
	Wrong    = "invalid"
	Taken    = "taken" // someone or something else already has it
	Ended    = "ended"
)

func (v Invalid) Error() string {
	return "invalid input: " + strings.Join(slices.Sorted(maps.Keys(v)), ", ")
}

// Name returns a name in the form it is stored in.
func Name(name, field string, invalid Invalid) string {
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		invalid[field] = Required
	case !utf8.ValidString(name) || strings.ContainsFunc(name, unicode.IsControl):
		invalid[field] = Wrong
	case utf8.RuneCountInString(name) > 200:
		invalid[field] = TooLong
	}
	return name
}

// Email accepts a plain address and returns it in lower case, so one person
// cannot have two accounts that differ only in capitals.
func Email(email, field string, invalid Invalid) string {
	email = auth.NormaliseEmail(email)
	parsed, err := mail.ParseAddress(email)
	switch {
	case email == "":
		invalid[field] = Required
	case len(email) > 254: // the longest address that mail can be sent to
		invalid[field] = TooLong
	case err != nil || parsed.Address != email || strings.ContainsFunc(email, func(c rune) bool { return c <= ' ' || c > '~' }):
		invalid[field] = Wrong
	}
	return email
}

// Password checks a new password.
func Password(password, field string, invalid Invalid) {
	err := auth.CheckNewPassword(password)
	switch {
	case password == "":
		invalid[field] = Required
	case errors.Is(err, auth.ErrPasswordTooShort):
		invalid[field] = TooShort
	case errors.Is(err, auth.ErrPasswordTooLong):
		invalid[field] = TooLong
	case err != nil:
		invalid[field] = Wrong
	}
}

// ID reads the identifier of a record.
func ID(text, field string, invalid Invalid) authz.ID {
	id, ok := authz.ParseID(text)
	switch {
	case text == "":
		invalid[field] = Required
	case !ok:
		invalid[field] = Wrong
	}
	return id
}
