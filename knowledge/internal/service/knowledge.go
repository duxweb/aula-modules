package service

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/knowledge/internal/model"
	"github.com/duxweb/runa/ai/rag"
	"github.com/duxweb/runa/ai/vector"
	"github.com/duxweb/runa/ai/vector/database"
)

type Service struct {
	Kit           *aula.Kit
	Vectors       *database.Store
	Parsers       *rag.ParserRegistry
	VectorDrivers *vector.Registry
}

func New(kit *aula.Kit, extra map[string]rag.Parser) (*Service, error) {
	sqlDB, err := kit.DB().SQLDB()
	if err != nil {
		return nil, err
	}
	dialect, err := kit.DB().Dialect()
	if err != nil {
		return nil, err
	}
	tablePrefix := strings.TrimSuffix(kit.DB().TableName("x"), "x")
	store := &database.Store{DB: sqlDB, Dialect: database.Dialect(dialect.Name()), HNSW: dialect.Name() == "postgres", TablePrefix: tablePrefix}
	parsers := rag.NewDefaultParserRegistry()
	for extension, parser := range extra {
		if err := parsers.Replace(extension, parser); err != nil {
			return nil, err
		}
	}
	return &Service{Kit: kit, Vectors: store, Parsers: parsers, VectorDrivers: vector.NewRegistry()}, nil
}
func FromKit(kit *aula.Kit) (*Service, error) {
	state, ok := kit.RouteRegistry().Services()["aula.knowledge"].(*Service)
	if !ok {
		return nil, errors.New("knowledge: module state is unavailable")
	}
	return state, nil
}
func (state *Service) VectorStore(ctx context.Context, base *model.KnowledgeBase) (vector.Store, error) {
	name := base.Driver
	if name == "" {
		name = "database"
	}
	return state.VectorDrivers.New(ctx, name, json.RawMessage(base.DriverConfig))
}

func (state *Service) KnowledgeBase(ctx context.Context, id uint64) (*model.KnowledgeBase, error) {
	value, err := state.Kit.DB().Use[model.KnowledgeBase]().Where("ID", id).First(ctx)
	if err != nil {
		return nil, err
	}
	if value == nil || !value.Enabled {
		return nil, errors.New("knowledge base is missing or disabled")
	}
	return value, nil
}

func (state *Service) Collection(id uint64) string {
	return state.Kit.DB().TableName("knowledge_bases") + "/" + strconv.FormatUint(id, 10)
}

func (state *Service) SearchResults(ctx context.Context, input SearchInput) ([]vector.Result, error) {
	if input.Limit < 0 || input.Limit > 100 {
		return nil, errors.New("search limit must be between 1 and 100")
	}
	base, err := state.KnowledgeBase(ctx, input.KnowledgeBaseID)
	if err != nil {
		return nil, err
	}
	embedder := Embedder{Kit: state.Kit, ModelID: base.EmbeddingModelID}
	vectors, err := state.VectorStore(ctx, base)
	if err != nil {
		return nil, err
	}
	service := &rag.Service{Embedder: embedder, Vectors: vectors}
	return service.Search(ctx, state.Collection(base.ID), input.Query, input.Limit)
}

type SearchInput struct {
	KnowledgeBaseID uint64 `json:"knowledge_base_id"`
	Query           string `json:"query"`
	Limit           int    `json:"limit"`
}
