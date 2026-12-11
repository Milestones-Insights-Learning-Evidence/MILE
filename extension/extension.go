// Package extension is the contract between MILE's Community edition and an
// edition built on top of it in another repository, such as the private
// Enterprise edition (ADR-06).
//
// The Community edition adds nothing through this package. Another edition
// implements Bridge and passes it to app.Main. Packages under internal/ cannot
// be imported from another module, so this package and package app are the
// whole surface such an edition can use: a breaking change here is a breaking
// change for it as well.
package extension

import "net/http"

// Bridge is what an edition adds to the Community core.
//
// Further registration points (migrations, job handlers, settings,
// entitlements and UI assets) are added here when the subsystems they extend
// are built.
type Bridge interface {
	// Edition names the edition, for example "community". It is printed by
	// the version command and exported as the edition label of
	// mile_build_info, so it must be a short fixed word: 1 to 32 characters
	// from a-z, 0-9 and '-'. Start-up fails otherwise.
	Edition() string

	// Enabled reports whether a paid feature is available. The Community
	// edition enables none.
	Enabled(feature string) bool

	// RegisterRoutes adds the edition's HTTP routes. It is called once, before
	// the core routes are registered. A pattern that conflicts with a core
	// route makes start-up fail with an error.
	RegisterRoutes(mux *http.ServeMux)
}

// Community returns the Community edition's bridge. It adds no routes and
// enables no paid feature.
func Community() Bridge { return community{} }

type community struct{}

func (community) Edition() string               { return "community" }
func (community) Enabled(string) bool           { return false }
func (community) RegisterRoutes(*http.ServeMux) {}
