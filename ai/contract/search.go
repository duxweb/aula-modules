package contract

import aisearch "github.com/duxweb/runa/ai/search"

// SearchDrivers is a source-only collection of executable web search drivers.
// Modules or starter projects listen on this event to register custom search drivers.
const SearchDrivers = "ai.search.drivers"

// SearchDriversPayload exposes the shared search driver registry during module boot.
type SearchDriversPayload struct {
	Registry *aisearch.Registry
}
