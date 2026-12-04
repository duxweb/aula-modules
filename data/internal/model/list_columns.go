package model

func (col Collection) ListColumns() []ListColumn {
	if len(col.ListConfig.Columns) > 0 {
		return col.ListConfig.Columns
	}
	title := col.TitleField
	if title == "" {
		for _, f := range col.Fields {
			if f.Type == "text" {
				title = f.Key
				break
			}
		}
	}
	out := []ListColumn{}
	if title != "" {
		out = append(out, ListColumn{Key: title, Sortable: true})
	}
	explicit := false
	for _, f := range col.Fields {
		explicit = explicit || f.ListVisible
	}
	for _, f := range col.Fields {
		if f.Key == title || explicit && !f.ListVisible {
			continue
		}
		if !explicit && (len(out) >= 5 || f.Type == "textarea" || f.Type == "richtext" || f.Type == "repeater") {
			continue
		}
		out = append(out, ListColumn{Key: f.Key, Sortable: f.Indexed || f.Unique})
	}
	return out
}

// Display metadata uses a prefix excluded by the collection field-key grammar.
func (f FieldSchema) ListLabelKey() string { return "_cms_label_" + f.Key }
func (f FieldSchema) ListImageKey() string { return "_cms_image_" + f.Key }
