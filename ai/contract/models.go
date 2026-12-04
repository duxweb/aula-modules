package contract

import "github.com/duxweb/aula"

var ModelNames = aula.RequestOf[ModelNamesInput, map[string]string]("ai.model.names")

type ModelNamesInput struct {
	IDs []uint64 `json:"ids"`
}
