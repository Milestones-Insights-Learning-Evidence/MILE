module example.com/mile-extension-test

go 1.26.0

require github.com/Milestones-Insights-Learning-Evidence/MILE v0.0.0

require (
	github.com/beorn7/perks v1.0.1 // indirect
	github.com/cespare/xxhash/v2 v2.3.0 // indirect
	github.com/munnerz/goautoneg v0.0.0-20191010083416-a7dc8b61c822 // indirect
	github.com/prometheus/client_golang v1.25.0 // indirect
	github.com/prometheus/client_model v0.6.3 // indirect
	github.com/prometheus/common v0.72.0 // indirect
	github.com/prometheus/procfs v0.22.0 // indirect
	golang.org/x/sys v0.48.0 // indirect
	google.golang.org/protobuf v1.36.12 // indirect
)

// CI copies this module outside the repository and points this replace at the
// checkout, the way a separate repository would use a local copy of MILE.
replace github.com/Milestones-Insights-Learning-Evidence/MILE => ../..
