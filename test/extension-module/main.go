// Command extensiontest is a stand-in for an edition built in another
// repository. CI builds and tests it from a copy outside MILE's module tree, to
// prove that such an edition can register itself through package extension
// and start MILE through package app (plan section 6.4, ADR-06).
//
// It holds no Enterprise code. It only exercises the contract.
package main

import (
	"io"
	"net/http"

	"github.com/Milestones-Insights-Learning-Evidence/MILE/app"
)

// stubBridge implements extension.Bridge without importing anything else from
// MILE, which also shows that the interface needs nothing from internal/.
type stubBridge struct{}

func (stubBridge) Edition() string { return "extension-test" }

func (stubBridge) Enabled(feature string) bool { return feature == "stub-feature" }

func (stubBridge) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /extension-test", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, "registered through the bridge\n")
	})
}

var options = app.Options{Version: "extension-test", Bridge: stubBridge{}}

func main() {
	app.Main(options)
}
