package setup

import (
	"slices"
	"time"
	_ "time/tzdata" // the container image has no time-zone files of its own

	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/input"
)

// Administrator is the first person to have an account.
type Administrator struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

// clean returns the input in the form it is stored in, and what is wrong with it.
func (in Administrator) clean() (Administrator, input.Invalid) {
	invalid := input.Invalid{}
	in.Name = input.Name(in.Name, "name", invalid)
	in.Email = input.Email(in.Email, "email", invalid)
	input.Password(in.Password, "password", invalid)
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
func (in Organisation) clean() (Organisation, input.Invalid) {
	invalid := input.Invalid{}
	in.Name = input.Name(in.Name, "organisation", invalid)
	in.Department = input.Name(in.Department, "department", invalid)
	checkTimeZone(in.TimeZone, "time_zone", invalid)
	in.WorkingDays = slices.Clone(in.WorkingDays)
	slices.Sort(in.WorkingDays)
	checkWorkingDays(in.WorkingDays, "working_days", invalid)
	return in, invalid
}

func checkTimeZone(name, field string, invalid input.Invalid) {
	if name == "" {
		invalid[field] = input.Required
		return
	}
	// "Local" would mean whatever the server's own clock is set to.
	if _, err := time.LoadLocation(name); err != nil || name == "Local" {
		invalid[field] = input.Wrong
	}
}

// checkWorkingDays expects sorted days.
func checkWorkingDays(days []int, field string, invalid input.Invalid) {
	switch {
	case len(days) == 0:
		invalid[field] = input.Required
	case days[0] < 0 || days[len(days)-1] > 6 || len(slices.Compact(slices.Clone(days))) != len(days):
		invalid[field] = input.Wrong
	}
}
