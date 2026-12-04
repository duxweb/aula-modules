package spec

import (
	"testing"

	"github.com/duxweb/aula-modules/data/internal/model"
)

func TestSpecCompilerRegressions(t *testing.T) {
	col := model.Collection{
		Name: "Orders",
		Slug: "orders",
		Kind: "collection",
		Fields: model.Fields{
			{
				Key:        "customer_id",
				Label:      "Customer",
				Type:       "relation",
				Filterable: true,
				Relation:   &model.Relation{Collection: "customers", LabelField: "name"},
			},
			{
				Key:         "amount",
				Label:       "Amount",
				Type:        "number",
				Required:    false,
				Validation:  model.Validation{Min: ptrFloat(1)},
				Placeholder: "0",
			},
			{
				Key:   "items",
				Label: "Items",
				Type:  "repeater",
				Subfields: []model.FieldSchema{
					{Key: "active", Label: "Active", Type: "boolean", Placeholder: "should-not-emit"},
				},
			},
		},
	}

	// 1. filterFields[].source must not contain searchField.
	list := CompileListSpec(col)
	lp := list.Elements["list"]["props"].(object)
	filters := lp["filterFields"].([]object)
	if len(filters) != 1 {
		t.Fatalf("expected 1 filter field, got %d", len(filters))
	}
	src := filters[0]["source"].(object)
	if _, bad := src["searchField"]; bad {
		t.Fatalf("filterFields[].source must not include searchField: %+v", src)
	}

	// 2. Switch inside Repeater must not emit placeholder; optional number $cond must not treat 0 as falsy.
	form := CompileFormSpec(col, FormSpecOptions{Mode: "admin_create"})
	subSwitch := form.Elements["field-0-2-sub-0"]["props"].(object)
	if _, bad := subSwitch["placeholder"]; bad {
		t.Fatalf("Switch must not emit placeholder: %+v", subSwitch)
	}
	amountProps := form.Elements["field-0-1"]["props"].(object)
	checksCond := amountProps["checks"].(object)["$cond"].(object)
	if _, ok := checksCond["$and"]; !ok {
		t.Fatalf("optional number checks $cond should guard null/empty with $and instead of truthiness: %+v", checksCond)
	}
}

func ptrFloat(v float64) *float64 { return &v }
