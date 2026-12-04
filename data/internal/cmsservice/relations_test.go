package cmsservice

import (
	"fmt"
	"testing"

	"github.com/duxweb/aula-modules/data/internal/model"
)

func TestRelationSurvivesTargetRename(t *testing.T) {
	s := contentService(t)
	admin := contentActor(1, "*")
	parent := model.CollectionInput{Slug: "areas", Name: "Areas", Access: model.AccessConfig{DataScopeEnabled: true}, Fields: model.Fields{
		{Key: "name", Type: "text", Label: "Name"},
		{Key: "parent", Type: "relation", Label: "Parent area", Relation: &model.Relation{Collection: "areas"}},
	}}
	target, err := s.SaveCollection(admin, 0, parent)
	if err != nil {
		t.Fatal(err)
	}
	child := model.CollectionInput{Slug: "offices", Name: "Offices", Fields: model.Fields{
		{Key: "area", Label: "Area", Type: "relation", Relation: &model.Relation{Collection: "areas"}},
		{Key: "area_route", Label: "Area resource", Type: "relation", Relation: &model.Relation{Resource: "data/areas/entries"}},
		{Key: "dept", Label: "Department", Type: "relation", Relation: &model.Relation{Resource: "departments"}},
	}}
	source, err := s.SaveCollection(admin, 0, child)
	if err != nil {
		t.Fatal(err)
	}
	entry, err := s.SaveEntry(admin, "areas", 0, EntryInput{Data: model.Document{"name": "North"}})
	if err != nil {
		t.Fatal(err)
	}
	office, err := s.SaveEntry(admin, "offices", 0, EntryInput{Data: model.Document{"area": entry.ID}})
	if err != nil {
		t.Fatal(err)
	}
	parent.Slug = "regions"
	target, err = s.SaveCollection(admin, target.ID, parent)
	if err != nil {
		t.Fatal(err)
	}
	source, err = s.Collection(admin, source.ID)
	if err != nil {
		t.Fatal(err)
	}
	if target.Fields[1].Relation.Collection != "regions" || source.Fields[0].Relation.Collection != "regions" || source.Fields[1].Relation.Resource != "data/regions/entries" || source.Fields[2].Relation.Resource != "departments" {
		t.Fatalf("target %+v, source %+v", target.Fields, source.Fields)
	}
	if _, err = s.SaveEntry(admin, "offices", office.ID, EntryInput{Data: model.Document{"area": entry.ID}}); err != nil {
		t.Fatal(err)
	}
	if kept, err := s.Entry(admin, "offices", office.ID); err != nil || fmt.Sprint(kept.Data["area"]) != fmt.Sprint(entry.ID) {
		t.Fatal(kept, err)
	}
	_, err = s.SaveEntry(contentActor(2, "data.entry.create", "data.entry.list"), "offices", 0, EntryInput{Data: model.Document{"area": entry.ID}})
	requireField(t, err, "area")
}
