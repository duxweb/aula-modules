package model

import "github.com/duxweb/oro"

type KnowledgeBase struct {
	oro.Model
	Name             string      `json:"name"`
	Description      string      `json:"description"`
	EmbeddingModelID uint64      `json:"embedding_model_id"`
	Dimensions       int         `json:"dimensions"`
	Driver           string      `json:"driver"`
	DriverConfig     oro.JSONRaw `json:"driver_config"`
	ChunkSize        int         `json:"chunk_size"`
	ChunkOverlap     int         `json:"chunk_overlap"`
	Enabled          bool        `json:"enabled"`
}

func (KnowledgeBase) Define(schema *oro.SchemaBuilder) {
	schema.Table("knowledge_bases")
	schema.Field("Name").String().Size(128)
	schema.Field("Description").Text().Nullable()
	schema.Field("EmbeddingModelID").UnsignedBigInt().Index()
	schema.Field("Dimensions").Int().Default(0)
	schema.Field("Driver").String().Size(64).Default("database")
	schema.Field("DriverConfig").JSON().Nullable()
	schema.Field("ChunkSize").Int().Default(1200)
	schema.Field("ChunkOverlap").Int().Default(150)
	schema.Field("Enabled").Bool().Default(true).Index()
}

type Document struct {
	oro.Model
	KnowledgeBaseID uint64 `json:"knowledge_base_id"`
	DocumentID      string `json:"document_id"`
	Filename        string `json:"filename"`
	StoragePath     string `json:"-"`
	Size            int64  `json:"size"`
	ChunkCount      int    `json:"chunk_count"`
	Status          string `json:"status"`
	Error           string `json:"error,omitempty"`
}

func (Document) Define(schema *oro.SchemaBuilder) {
	schema.Table("knowledge_documents")
	schema.Field("KnowledgeBaseID").UnsignedBigInt().Index()
	schema.Field("DocumentID").String().Size(64).Unique()
	schema.Field("Filename").String().Size(255)
	schema.Field("StoragePath").String().Size(512).Hidden()
	schema.Field("Size").BigInt().Default(0)
	schema.Field("ChunkCount").Int().Default(0)
	schema.Field("Status").String().Size(16).Index()
	schema.Field("Error").Text().Nullable()
}
