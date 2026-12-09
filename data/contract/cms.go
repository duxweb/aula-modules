package contract

const (
	CMSEntryCreatedEvent   = "cms.entry.created"
	CMSEntryUpdatedEvent   = "cms.entry.updated"
	CMSEntryDeletedEvent   = "cms.entry.deleted"
	CMSFormSubmittedEvent  = "cms.form.submitted"
	CMSValidateEventPrefix = "aula.cms.validate."
)

type CMSEntryEventPayload struct {
	CollectionID   uint64         `json:"collection_id"`
	CollectionSlug string         `json:"collection_slug"`
	Kind           string         `json:"kind"`
	EntryID        uint64         `json:"entry_id"`
	Status         string         `json:"status"`
	Title          string         `json:"title"`
	Data           map[string]any `json:"data"`
	OwnerID        uint64         `json:"owner_id,omitempty"`
	SubmittedIP    string         `json:"submitted_ip,omitempty"`
}

type CMSFieldError struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

// CMSValidation is sent before persisting an entry. Validators append field
// errors, which the caller returns to the form alongside built-in validation errors.
type CMSValidation struct {
	CMSEntryEventPayload
	Errors []CMSFieldError `json:"errors,omitempty"`
}
