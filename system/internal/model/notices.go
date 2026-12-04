package model

import (
	"time"

	"github.com/duxweb/oro"
)

// Notice is one notice for one administrator. Title and body are the
// fallback-language text; the reader's admin translates them by key.
type Notice struct {
	oro.Model
	RecipientID string `json:"-"`
	Module      string `json:"module"`
	Kind        string `json:"kind"`
	Title       string `json:"title"`
	TitleKey    string `json:"title_key"`
	Body        string `json:"body"`
	BodyKey     string `json:"body_key"`
	// Params holds the placeholder values as a JSON object.
	Params string `json:"-"`
	Link   string `json:"link"`
	// Key groups the notices about one thing, so a new one replaces the old.
	Key    string     `json:"-"`
	Read   bool       `json:"read"`
	ReadAt *time.Time `json:"read_at"`
}

func (Notice) Define(s *oro.SchemaBuilder) {
	s.Table("system_notices")
	s.Field("RecipientID").String().Size(64).Index()
	s.Field("Module").String().Size(64)
	s.Field("Kind").String().Size(16)
	s.Field("Title").String().Size(255)
	s.Field("TitleKey").String().Size(191)
	s.Field("Body").Text()
	s.Field("BodyKey").String().Size(191)
	s.Field("Params").Text()
	s.Field("Link").String().Size(512)
	s.Field("Key").String().Size(191).Index()
	s.Field("Read").Bool().Default(false).Index()
	s.Field("ReadAt").Timestamp().Nullable()
}
