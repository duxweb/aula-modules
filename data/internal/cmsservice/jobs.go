package cmsservice

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/duxweb/aula"
	datacontract "github.com/duxweb/aula-modules/data/contract"
	"github.com/duxweb/aula-modules/data/internal/model"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/task"
)

type hookJob struct {
	Event   string                            `json:"event"`
	Payload datacontract.CMSEntryEventPayload `json:"payload"`
	Hooks   model.HooksConfig                 `json:"hooks"`
	Public  bool                              `json:"public"`
}

func (s *Service) RegisterJobs() error {
	k := s.Kit
	k.Tasks().Register[uploadRef]("data.upload.cleanup", func(ctx context.Context, t *task.TaskOf[uploadRef]) error { return s.expireUpload(ctx, t.Payload) }, task.Meta("aula.internal", true))
	k.Tasks().Register[uint64]("data.reindex", func(ctx context.Context, t *task.TaskOf[uint64]) error { return s.Reindex(ctx, t.Payload) }, task.Meta("aula.internal", true))
	k.Tasks().Register[hookJob]("data.entry.notify", func(ctx context.Context, t *task.TaskOf[hookJob]) error {
		return s.deliverNotifications(ctx, t.Payload)
	}, task.Meta("aula.internal", true))
	k.Tasks().Register[hookJob]("data.entry.webhook", func(ctx context.Context, t *task.TaskOf[hookJob]) error { return s.deliverWebhook(ctx, t.Payload) }, task.Meta("aula.internal", true))
	return nil
}
func (s *Service) QueueReindex(ctx context.Context, id uint64) (string, error) {
	if !s.Kit.ReportAllowed(ctx, "data.collection.reindex") {
		return "", aula.ReportPermissionDenied("data.collection.reindex")
	}
	row, err := s.Kit.DB().Use[model.Collection]().Select("ID").Where("ID", id).First(ctx)
	if err != nil {
		return "", err
	}
	if row == nil {
		return "", &aula.HTTPError{Status: 404, Message: "Content model not found"}
	}
	return s.Kit.Tasks().Dispatch(ctx, "data.reindex", id, task.Queue("data"))
}
func (s *Service) queueReindex(ctx context.Context, id uint64) error {
	_, err := s.Kit.Tasks().Dispatch(ctx, "data.reindex", id, task.Queue("data"))
	return err
}
func (s *Service) entryCommitted(ctx context.Context, tx *oro.DB, col *model.Collection, row *model.Entry, event string, public bool) error {
	payload := datacontract.CMSEntryEventPayload{CollectionID: col.ID, CollectionSlug: col.Slug, Kind: col.Kind, EntryID: row.ID, Status: row.Status, Title: row.Title, OwnerID: row.OwnerID, SubmittedIP: row.SubmittedIP, Data: row.Data}
	return tx.OnCommit(func() {
		done, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		if err := s.Kit.Events().Emit(done, event, &payload); err != nil {
			s.Kit.Logger().ErrorContext(done, "CMS entry event failed", "event", event, "entry_id", row.ID, "error", err)
		}
		if public {
			if _, err := s.Kit.Tasks().Dispatch(done, "data.entry.notify", hookJob{datacontract.CMSFormSubmittedEvent, payload, col.Hooks, true}, task.Queue("data")); err != nil {
				s.Kit.Logger().ErrorContext(done, "CMS notification dispatch failed", "entry_id", row.ID, "error", err)
			}
		}
		if col.Hooks.WebhookURL != "" {
			webhookEvent := event
			if public {
				webhookEvent = datacontract.CMSFormSubmittedEvent
			}
			if _, err := s.Kit.Tasks().Dispatch(done, "data.entry.webhook", hookJob{webhookEvent, payload, col.Hooks, public}, task.Queue("data")); err != nil {
				s.Kit.Logger().ErrorContext(done, "CMS webhook dispatch failed", "entry_id", row.ID, "error", err)
			}
		}
	})
}

func (s *Service) deliverNotifications(ctx context.Context, job hookJob) error {
	var err error
	if job.Public {
		err = s.Kit.Events().Emit(ctx, datacontract.CMSFormSubmittedEvent, &job.Payload)
		ids := slices.Clone(job.Hooks.NotifyAdminIDs)
		if len(job.Hooks.NotifyRoleIDs) > 0 {
			roles, e := aula.Request(ctx, s.Kit, aula.NoticeRoleRecipients, job.Hooks.NotifyRoleIDs)
			err = errors.Join(err, e)
			ids = append(ids, roles...)
		}
		slices.Sort(ids)
		var recipients []string
		for _, id := range slices.Compact(ids) {
			if id > 0 {
				recipients = append(recipients, strconv.FormatUint(id, 10))
			}
		}
		if len(recipients) > 0 {
			n := aula.Notice{Kind: aula.NoticeInfo, Recipients: recipients, Title: "New form submission", TitleKey: "cms.notice.submitted", Body: job.Payload.Title, Key: fmt.Sprintf("cms-submission-%d", job.Payload.EntryID), Link: "/data/entries/" + job.Payload.CollectionSlug}
			err = errors.Join(err, s.Kit.Notify(ctx, n))
		}
	}
	return err
}

func (s *Service) deliverWebhook(ctx context.Context, job hookJob) error {
	if job.Hooks.WebhookURL == "" {
		return nil
	}
	return sendWebhook(ctx, job.Hooks.WebhookURL, job.Event, job.Payload)
}

var hookClient = &http.Client{
	Timeout:       10 * time.Second,
	Transport:     aula.SafeHTTPTransport(),
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func sendWebhook(ctx context.Context, rawURL, event string, payload datacontract.CMSEntryEventPayload) error {
	if _, err := aula.ValidatePublicURL(rawURL); err != nil {
		return err
	}
	return postWebhook(ctx, hookClient, rawURL, event, payload)
}

func postWebhook(ctx context.Context, client *http.Client, rawURL, event string, payload datacontract.CMSEntryEventPayload) error {
	u, err := url.Parse(rawURL)
	if err != nil || u.User != nil || u.Hostname() == "" || !(u.Scheme == "https" || u.Scheme == "http") {
		return errors.New("invalid webhook URL")
	}
	body, err := json.Marshal(struct {
		Event string                            `json:"event"`
		Data  datacontract.CMSEntryEventPayload `json:"data"`
	}{event, payload})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("CMS webhook returned %s", strings.TrimSpace(resp.Status))
	}
	return nil
}
