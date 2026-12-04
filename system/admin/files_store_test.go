package admin_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula-modules/system/internal/service"
	"github.com/duxweb/oro"
)

func TestPrivateFileWriteFailureCleansNewObject(t *testing.T) {
	for _, rejected := range []string{"UploadedFile", "FileReference"} {
		t.Run(rejected, func(t *testing.T) {
			test := newFileTest(t, nil)
			owner := test.actor("root", 0, []string{"*"})
			live := test.createFile("live.txt", "root")
			target := "/files"
			if rejected == "FileReference" {
				target = attachmentPath(createFileTestRow(t, test.db, &fileTestWorkOrder{OwnerID: owner}))
			}
			off := test.db.On(oro.BeforeCreate, func(_ context.Context, event *oro.Event) error {
				if event.ModelName == rejected {
					return errors.New("injected private metadata failure")
				}
				return nil
			})
			t.Cleanup(off)
			w := test.multipart(target, "unpublished.txt", "text/plain", []byte("never published"), "root")
			test.expect(w, http.StatusInternalServerError)
			if strings.Contains(w.Body.String(), "injected private metadata failure") {
				t.Fatalf("internal failure details reached the client: %s", w.Body)
			}
			entries, err := os.ReadDir(filepath.Join(test.root, "storage", "system-private-files", "private", "objects"))
			if err != nil || len(entries) != 1 || entries[0].Name() != live.ID {
				t.Fatalf("rollback left the wrong private objects: %v, %v", entries, err)
			}
			count, err := test.db.Use[model.UploadedFile]().Count(context.Background())
			if err != nil || count != 1 {
				t.Fatalf("rollback left %d files, want 1: %v", count, err)
			}
			count, err = test.db.Use[model.FileReference]().Count(context.Background())
			if err != nil || count != 0 {
				t.Fatalf("rollback left %d references, want 0: %v", count, err)
			}
			test.expect(test.request("GET", "/files/"+live.ID+"/download", nil, "", "root"), 200)
		})
	}
}

func TestPrivateFileCommitErrorKeepsPublishedObject(t *testing.T) {
	test := newFileTest(t, nil)
	test.actor("root", 0, []string{"*"})
	var metadataSavepoint *oro.DB
	t.Cleanup(test.db.On(oro.AfterCreate, func(_ context.Context, event *oro.Event) error {
		if event.ModelName == "UploadedFile" {
			metadataSavepoint = event.DB
		}
		return nil
	}))
	t.Cleanup(test.db.On(oro.AfterCommit, func(_ context.Context, event *oro.Event) error {
		if metadataSavepoint != nil && event.DB != metadataSavepoint {
			metadataSavepoint = nil
			return errors.New("injected error after commit")
		}
		return nil
	}))
	payload := "published bytes"
	w := test.multipart("/files", "committed.txt", "text/plain", []byte(payload), "root")
	test.expect(w, http.StatusInternalServerError)
	row, err := test.db.Use[model.UploadedFile]().UsePrimary().Where("Name", "committed.txt").First(context.Background())
	if err != nil || row == nil {
		t.Fatalf("metadata should already be committed: %v, %v", row, err)
	}
	w = test.request("GET", "/files/"+row.ID+"/download", nil, "", "root")
	test.expect(w, http.StatusOK)
	if w.Body.String() != payload {
		t.Fatalf("compensation changed committed bytes: %q", w.Body.String())
	}
}

func TestFileMutationRejectsChangedRowScopeAtWrite(t *testing.T) {
	for _, method := range []string{http.MethodPatch, http.MethodDelete} {
		t.Run(method, func(t *testing.T) {
			test := newFileTest(t, nil)
			dept := createFileTestRow(t, test.db, &model.Department{Name: "Before"}).ID
			outside := createFileTestRow(t, test.db, &model.Department{Name: "After"}).ID
			test.actor("owner", dept, fileActions, service.RoleDataScope{Resource: service.FileResource, Read: aula.ScopeAll, Write: aula.ScopeDepartment})
			file := test.createFile("unchanged.txt", "owner")
			field := "Name"
			if method == http.MethodDelete {
				field = "Retired"
			}
			injected := false
			off := test.db.On(oro.BeforeUpdate, func(ctx context.Context, event *oro.Event) error {
				if _, updates := event.Values[field]; event.ModelName != "UploadedFile" || !updates {
					return nil
				}
				injected = true
				_, err := event.DB.Use[model.UploadedFile]().Where("ID", file.ID).SkipEvents().Update(ctx, oro.Map{"DepartmentID": outside})
				return err
			})
			t.Cleanup(off)
			target := fmt.Sprintf("/files/%s", file.ID)
			if method == http.MethodPatch {
				test.expect(test.json(method, target, map[string]string{"name": "changed.txt"}, "owner"), 404)
			} else {
				test.expect(test.request(method, target, nil, "", "owner"), 404)
			}
			if !injected {
				t.Fatal("did not exercise a scope change at write time")
			}
			row, err := test.db.Use[model.UploadedFile]().Where("ID", file.ID).First(context.Background())
			if err != nil || row == nil || row.Name != file.Name || row.Retired {
				t.Fatalf("row changed despite losing write scope: %v, %v", row, err)
			}
		})
	}
}
