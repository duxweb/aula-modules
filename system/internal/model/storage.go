package model

import "github.com/duxweb/oro"

type Storage struct {
	oro.Model
	Title        string `json:"title"`
	Name         string `json:"name"`
	Driver       string `json:"driver"`
	Root         string `json:"root"`
	Prefix       string `json:"prefix"`
	URL          string `json:"url"`
	Bucket       string `json:"bucket"`
	Region       string `json:"region"`
	Endpoint     string `json:"endpoint"`
	PathStyle    bool   `json:"path_style"`
	Enabled      bool   `json:"enabled"`
	AccessKey    string `json:"access_key"`
	SecretKey    string `json:"secret_key"`
	SessionToken string `json:"session_token"`
}

func (Storage) Define(s *oro.SchemaBuilder) {
	s.Table("system_storages")
	s.Field("Title").String().Size(128)
	s.Field("Name").String().Size(64).Unique()
	s.Field("Driver").String().Size(16)
	s.Field("Root").String().Size(1024)
	s.Field("Prefix").String().Size(255)
	s.Field("URL").String().Size(2048)
	s.Field("Bucket").String().Size(255)
	s.Field("Region").String().Size(128)
	s.Field("Endpoint").String().Size(2048)
	s.Field("PathStyle").Bool().Default(false)
	s.Field("Enabled").Bool().Default(true)
	s.Field("AccessKey").Text()
	s.Field("SecretKey").Text()
	s.Field("SessionToken").Text()
}

type UploadedFile struct {
	ID        string `json:"id"`
	Storage   string `json:"storage"`
	Path      string `json:"path"`
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	Type      string `json:"type"`
	OwnerID   string `json:"-"`
	ExpiresAt int64  `json:"-"`
	Completed bool   `json:"-"`
	Backend   bool   `json:"-"`
}

func (UploadedFile) Define(s *oro.SchemaBuilder) {
	s.Table("system_uploaded_files")
	s.Field("ID").String().Size(32).Primary()
	s.Field("Storage").String().Size(64).Index()
	s.Field("Path").String().Size(512).Unique()
	s.Field("Name").String().Size(255)
	s.Field("Size").BigInt()
	s.Field("Type").String().Size(128)
	s.Field("OwnerID").String().Size(128).Index()
	s.Field("ExpiresAt").BigInt().Index()
	s.Field("Completed").Bool().Default(false)
	s.Field("Backend").Bool().Default(false)
}
