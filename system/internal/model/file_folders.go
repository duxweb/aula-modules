package model

import "github.com/duxweb/oro"

type FileFolder struct {
	oro.Model
	ParentID     uint64 `json:"parent_id"`
	Name         string `json:"name"`
	OwnerID      uint64 `json:"owner_id"`
	DepartmentID uint64 `json:"department_id"`
	Retired      bool   `json:"-"`
}

func (FileFolder) Define(s *oro.SchemaBuilder) {
	s.Table("system_file_folders")
	s.Field("ParentID").UnsignedBigInt().Default(0).Index()
	s.Field("Name").String().Size(255)
	s.Field("OwnerID").UnsignedBigInt().Index()
	s.Field("DepartmentID").UnsignedBigInt().Default(0).Index()
	s.Field("Retired").Bool().Default(false)
}
