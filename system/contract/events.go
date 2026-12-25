package contract

// Checkpoint events emitted by the system module during administrator creation and file registration.
//
// Listeners that need to reject EventAdminCreating or EventFileCreating MUST register with
// event.Isolate(false) or kit.Events().OnSource(...), because kit.Events().On isolates listener
// errors by default. Returning a *route.HTTPError preserves its HTTP status and message.
const (
	// EventAdminCreating fires synchronously inside the transaction before inserting an administrator.
	// It is not emitted by CreateAdmin (installer) or EnsureOwner.
	EventAdminCreating = "system.admin.creating"
	// EventFileCreating fires synchronously inside the transaction before registering a file record
	// (signed direct uploads, backend multipart uploads, private library files, and attachments).
	EventFileCreating = "system.file.creating"
	// EventFileCompleted fires after commit when a direct upload ticket transitions to completed.
	EventFileCompleted = "system.file.completed"
)

type AdminCreatingEvent struct {
	Username string
	RoleID   uint64
}

type FileCreatingEvent struct {
	ID        string
	Size      int64
	Completed bool
}

type FileCompletedEvent struct {
	ID   string
	Size int64
}
