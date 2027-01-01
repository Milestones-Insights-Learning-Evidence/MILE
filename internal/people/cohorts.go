package people

import (
	"context"
	"errors"
	"fmt"
	"time"
	_ "time/tzdata" // the container image has no time-zone files of its own

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/authz"
	queries "github.com/Milestones-Insights-Learning-Evidence/MILE/internal/db"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/input"
)

// maxCohortDays is about five years. Records are kept for a time after the
// cohort ends, so one without an end would keep them forever (O64).
const maxCohortDays = 1830

// checkpoints are the days after joining on which a review is due (DEC55).
var checkpoints = []int32{30, 60, 90}

// NewCohort describes one intake of interns. The dates are like 2027-02-01.
type NewCohort struct {
	Name       string `json:"name"`
	Department string `json:"department_id"`
	StartsOn   string `json:"starts_on"`
	EndsOn     string `json:"ends_on"`
}

// Cohort is an existing one.
type Cohort struct {
	ID, Department   authz.ID
	Name             string
	StartsOn, EndsOn time.Time
}

// CreateCohort adds a cohort, which has nobody in it yet.
func (s *Service) CreateCohort(ctx context.Context, caller authz.Caller, in NewCohort) (authz.ID, error) {
	invalid := input.Invalid{}
	in.Name = input.Name(in.Name, "name", invalid)
	department := input.ID(in.Department, "department_id", invalid)
	starts := readDate(in.StartsOn, "starts_on", invalid)
	ends := readDate(in.EndsOn, "ends_on", invalid)
	if !starts.IsZero() && !ends.IsZero() {
		switch {
		case ends.Before(starts):
			invalid["ends_on"] = input.Wrong
		case ends.After(starts.AddDate(0, 0, maxCohortDays)):
			invalid["ends_on"] = input.TooLong
		}
	}
	if len(invalid) > 0 {
		return authz.ID{}, invalid
	}
	if err := authz.Check(caller, authz.CohortManage, authz.Record{Department: department}); err != nil {
		return authz.ID{}, err
	}
	var cohort pgtype.UUID
	err := s.db.InTx(ctx, pgx.TxOptions{}, func(tx pgx.Tx) error {
		q := queries.New(tx)
		var err error
		cohort, err = q.CreateCohort(ctx, queries.CreateCohortParams{
			DepartmentID: id(department), Name: in.Name, StartsOn: date(starts), EndsOn: date(ends), CreatedBy: id(caller.ID),
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return input.Invalid{"name": input.Taken}
		}
		if err != nil {
			return err
		}
		if err := q.AddCheckpoints(ctx, queries.AddCheckpointsParams{CohortID: cohort, Days: checkpoints}); err != nil {
			return err
		}
		return record(ctx, q, caller.ID, "cohort.change", "cohort", cohort.Bytes)
	})
	if err != nil {
		return authz.ID{}, fmt.Errorf("create a cohort: %w", err)
	}
	return cohort.Bytes, nil
}

// Cohorts lists the cohorts the caller manages, the newest first.
func (s *Service) Cohorts(ctx context.Context, caller authz.Caller) ([]Cohort, error) {
	everywhere, departments := authz.Scope(caller, authz.CohortManage)
	if !everywhere && len(departments) == 0 {
		return nil, authz.ErrForbidden
	}
	ids := make([]pgtype.UUID, len(departments))
	for i, d := range departments {
		ids[i] = id(d)
	}
	rows, err := queries.New(s.db.Pool()).Cohorts(ctx, queries.CohortsParams{AllDepartments: everywhere, Departments: ids})
	if err != nil {
		return nil, fmt.Errorf("list the cohorts: %w", err)
	}
	cohorts := make([]Cohort, len(rows))
	for i, r := range rows {
		cohorts[i] = Cohort{ID: r.ID.Bytes, Department: r.DepartmentID.Bytes, Name: r.Name, StartsOn: r.StartsOn.Time, EndsOn: r.EndsOn.Time}
	}
	return cohorts, nil
}

// firstDay returns a cohort's department and the day on which someone who is
// added now joins it: today, or its first day if that is still to come. The day
// is zero when the cohort has ended. An unknown cohort has no department, so it
// is refused exactly like one the caller may not touch.
func firstDay(ctx context.Context, q *queries.Queries, cohort authz.ID) (department authz.ID, day time.Time, err error) {
	c, err := q.CohortByID(ctx, id(cohort))
	if errors.Is(err, pgx.ErrNoRows) {
		return authz.ID{}, time.Time{}, nil
	}
	if err != nil {
		return authz.ID{}, time.Time{}, fmt.Errorf("look the cohort up: %w", err)
	}
	clock, err := q.Now(ctx)
	if err != nil {
		return authz.ID{}, time.Time{}, fmt.Errorf("read the time: %w", err)
	}
	zone, err := time.LoadLocation(clock.TimeZone)
	if err != nil {
		return authz.ID{}, time.Time{}, fmt.Errorf("load the installation's time zone: %w", err)
	}
	year, month, dayOfMonth := clock.Now.Time.In(zone).Date()
	today := time.Date(year, month, dayOfMonth, 0, 0, 0, 0, time.UTC)
	switch {
	case today.After(c.EndsOn.Time):
		return c.DepartmentID.Bytes, time.Time{}, nil
	case today.Before(c.StartsOn.Time):
		return c.DepartmentID.Bytes, c.StartsOn.Time, nil
	}
	return c.DepartmentID.Bytes, today, nil
}

func readDate(text, field string, invalid input.Invalid) time.Time {
	day, err := time.Parse(time.DateOnly, text)
	switch {
	case text == "":
		invalid[field] = input.Required
	case err != nil || day.Year() < 2000: // a year typed as 27 is a mistake
		invalid[field] = input.Wrong
		return time.Time{}
	}
	return day
}
