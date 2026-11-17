package contract

import "github.com/duxweb/aula"

var EmbeddingModel = aula.RequestOf[EmbeddingModelInput, EmbeddingModelInfo]("ai.embedding.model")
var Embed = aula.RequestOf[EmbedInput, [][]float64]("ai.embedding.embed")

type EmbeddingModelInput struct {
	ModelID uint64 `json:"model_id"`
}

type EmbeddingModelInfo struct {
	ModelID    uint64 `json:"model_id"`
	Dimensions int    `json:"dimensions"`
}
type EmbedInput struct {
	ModelID uint64   `json:"model_id"`
	Texts   []string `json:"texts"`
	Task    string   `json:"task"`
}
