package service

import (
	"context"

	"github.com/cloudwego/eino/components/embedding"
	"github.com/duxweb/aula"
	aiContract "github.com/duxweb/aula-modules/ai/contract"
	"github.com/duxweb/runa/ai"
)

// Embedder keeps cross-module requests serializable and credentials private.
type Embedder struct {
	Kit     *aula.Kit
	ModelID uint64
}

func (embedder Embedder) EmbedStrings(ctx context.Context, texts []string, options ...embedding.Option) ([][]float64, error) {
	return aula.Request(ctx, embedder.Kit, aiContract.Embed, aiContract.EmbedInput{ModelID: embedder.ModelID, Texts: texts, Task: string(ai.EmbeddingTaskFromOptions(options...))})
}
