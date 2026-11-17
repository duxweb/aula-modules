package contract

import (
	"github.com/duxweb/runa/ai/rag"
	"github.com/duxweb/runa/ai/vector"
)

const VectorDrivers = "ai.vector.drivers"
const ParserDrivers = "rag.parsers"

type Vectors struct{ Registry *vector.Registry }
type Parsers struct{ Registry *rag.ParserRegistry }
