// Command mile is the Community edition of MILE. All behaviour lives in
// package app, which the private Enterprise edition's main also calls.
package main

import "github.com/Milestones-Insights-Learning-Evidence/MILE/app"

// version can be set at build time: go build -ldflags "-X main.version=1.0.0".
var version = "dev"

func main() {
	app.Main(app.Options{Version: version})
}
