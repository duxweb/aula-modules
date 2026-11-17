package contract

import "github.com/duxweb/runa/ai"

// ModelDrivers is a source-only collection of executable model factories.
const ModelDrivers = "ai.model.drivers"

type Drivers struct{ Registry *ai.Registry }
