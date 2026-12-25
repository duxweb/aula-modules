package contract

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/duxweb/aula"
)

// StorageUsage sums stored bytes and active pending upload bytes, excluding retired files and expired tickets.
var StorageUsage = aula.RequestOf[StorageUsageInput, StorageBytes]("system.storage.usage")

// FileExists reports whether a file record with the given ID exists in the target database,
// including incomplete and retired records.
var FileExists = aula.RequestOf[FileExistsInput, bool]("system.file.exists")

type StorageUsageInput struct {
	Target
	// Lock performs a locking read and requires an active transaction
	// created via db.TransactionContext, oro.WithTx, or an explicit transaction-bound Target.DB.
	Lock bool
}

type StorageBytes struct {
	Stored  int64
	Pending int64
}

type FileExistsInput struct {
	Target
	ID string
}

type File struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Size         int64     `json:"size"`
	Type         string    `json:"type"`
	DepartmentID uint64    `json:"department_id"`
	FolderID     uint64    `json:"folder_id"`
	CreatedAt    time.Time `json:"created_at"`
	Previewable  bool      `json:"previewable"`
	MediaKind    string    `json:"media_kind,omitempty"`
}

type FileAttachment struct {
	File
	Kind string `json:"kind"`
}

func fileParent(resource string) aula.RequestContract[struct{}, bool] {
	return aula.RequestOf[struct{}, bool]("system.file.parent." + resource)
}

// RegisterFileParent opts one of the calling module's registered scoped resources into attachments.
func RegisterFileParent(kit *aula.Kit, resource string) error {
	if kit == nil || kit.ModuleName() == "" || !strings.HasPrefix(resource, kit.ModuleName()+".") ||
		len(resource) > 128 || !slices.Contains(kit.DataScopeResources(), resource) {
		return fmt.Errorf("system: attachments require a scoped resource of the calling module: %q", resource)
	}
	return aula.Handle(kit, fileParent(resource), func(context.Context, struct{}) (bool, error) { return true, nil })
}

func FileParentEnabled(ctx context.Context, kit *aula.Kit, resource string) (bool, error) {
	return aula.Request(ctx, kit, fileParent(resource), struct{}{})
}
