package service

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/oro"
)

// NoticeRetentionKey is the setting that says how many days a notice is kept.
const NoticeRetentionKey = "notice.retention_days"

// DefaultNoticeRetention keeps a month of notices.
const DefaultNoticeRetention = 30

// NoticeView is a notice as its reader receives it.
type NoticeView struct {
	ID        uint64            `json:"id"`
	Module    string            `json:"module"`
	Kind      string            `json:"kind"`
	Title     string            `json:"title"`
	TitleKey  string            `json:"title_key,omitempty"`
	Body      string            `json:"body,omitempty"`
	BodyKey   string            `json:"body_key,omitempty"`
	Params    map[string]string `json:"params,omitempty"`
	Link      string            `json:"link,omitempty"`
	Read      bool              `json:"read"`
	CreatedAt time.Time         `json:"created_at"`
}

// NoticeEvent is the payload of a realtime message on the notices' resource
// channel: the notice created, or the ids read or deleted, always with the
// reader's unread count. Being the resource's channel, it also makes an open
// notice list refetch.
type NoticeEvent struct {
	Notice *NoticeView `json:"notice,omitempty"`
	IDs    []uint64    `json:"ids,omitempty"`
	Unread int64       `json:"unread"`
}

// NoticeChannel is the realtime channel of notice changes.
const NoticeChannel = "resources/system/notices"

// Notices stores notices and pushes each change to its reader's open pages.
type Notices struct {
	kit *aula.Kit
}

func NewNotices(kit *aula.Kit) *Notices {
	return &Notices{kit: kit}
}

func noticeView(row *model.Notice) NoticeView {
	view := NoticeView{ID: row.ID, Module: row.Module, Kind: row.Kind, Title: row.Title, TitleKey: row.TitleKey, Body: row.Body, BodyKey: row.BodyKey, Link: row.Link, Read: row.Read, CreatedAt: row.CreatedAt}
	if row.Params != "" {
		_ = json.Unmarshal([]byte(row.Params), &view.Params)
	}
	return view
}

// publish tells the recipient's open pages; change is created, updated or deleted.
func (notices *Notices) publish(ctx context.Context, recipient, change string, item NoticeEvent) {
	// A closed tab simply misses it; the bell reloads the list when it opens.
	_ = notices.kit.Publish(ctx, aula.RealtimeMessage{Channel: NoticeChannel, Type: change, Recipients: []string{recipient}, Payload: item})
}

func (notices *Notices) retention(ctx context.Context) time.Duration {
	values, err := notices.kit.Settings().Get(ctx, NoticeRetentionKey)
	days := DefaultNoticeRetention
	if err == nil {
		if parsed, err := strconv.Atoi(values[NoticeRetentionKey]); err == nil && parsed > 0 {
			days = parsed
		}
	}
	return time.Duration(days) * 24 * time.Hour
}

// Send stores a notice for each recipient, replacing one with the same key,
// drops their notices older than the retention, and tells their streams.
func (notices *Notices) Send(ctx context.Context, notice aula.Notice) error {
	params := ""
	if len(notice.Params) > 0 {
		encoded, err := json.Marshal(notice.Params)
		if err != nil {
			return err
		}
		params = string(encoded)
	}
	db := notices.kit.DB()
	cutoff := time.Now().Add(-notices.retention(ctx))
	for _, recipient := range notice.Recipients {
		var row *model.Notice
		err := db.Transaction(ctx, func(tx *oro.DB) error {
			if notice.Key != "" {
				existing, err := tx.Use[model.Notice]().Where("RecipientID", recipient).Where("Key", notice.Key).First(ctx)
				if err != nil {
					return err
				}
				if existing != nil {
					// A replaced notice moves to the top as a new one.
					if _, err := tx.Use[model.Notice]().Where("ID", existing.ID).Delete(ctx); err != nil {
						return err
					}
				}
			}
			created, err := tx.Use[model.Notice]().Create(ctx, &model.Notice{
				RecipientID: recipient, Module: notice.Module, Kind: notice.Kind, Title: notice.Title, TitleKey: notice.TitleKey,
				Body: notice.Body, BodyKey: notice.BodyKey, Params: params, Link: notice.Link, Key: notice.Key,
			})
			if err != nil {
				return err
			}
			row = created
			if _, err := tx.Use[model.Notice]().Where("RecipientID", recipient).Where("CreatedAt", "<", cutoff).Delete(ctx); err != nil {
				return err
			}
			return nil
		})
		if err != nil {
			return err
		}
		unread, err := notices.Unread(ctx, recipient)
		if err != nil {
			return err
		}
		view := noticeView(row)
		notices.publish(ctx, recipient, "created", NoticeEvent{Notice: &view, Unread: unread})
	}
	return nil
}

// Resolve marks the unread notices sent under key as read, for the given
// recipients or everyone.
func (notices *Notices) Resolve(ctx context.Context, input aula.NoticeResolveInput) error {
	query := notices.kit.DB().Use[model.Notice]().Select("ID", "RecipientID").Where("Key", input.Key).Where("Read", false)
	rows, err := query.Get(ctx)
	if err != nil {
		return err
	}
	wanted := map[string]bool{}
	for _, recipient := range input.Recipients {
		wanted[recipient] = true
	}
	byRecipient := map[string][]uint64{}
	for _, row := range rows {
		if len(wanted) == 0 || wanted[row.RecipientID] {
			byRecipient[row.RecipientID] = append(byRecipient[row.RecipientID], row.ID)
		}
	}
	for recipient, ids := range byRecipient {
		if err := notices.setRead(ctx, recipient, ids, true); err != nil {
			return err
		}
	}
	return nil
}

func (notices *Notices) setRead(ctx context.Context, recipient string, ids []uint64, read bool) error {
	if len(ids) == 0 {
		return nil
	}
	var readAt *time.Time
	if read {
		now := time.Now()
		readAt = &now
	}
	const batchSize = 500
	for start := 0; start < len(ids); start += batchSize {
		end := min(start+batchSize, len(ids))
		batch := make([]any, end-start)
		for i, id := range ids[start:end] {
			batch[i] = id
		}
		if _, err := notices.kit.DB().Use[model.Notice]().Where(oro.Field("ID").In(batch...)).Where("RecipientID", recipient).Update(ctx, oro.Map{"Read": read, "ReadAt": readAt}); err != nil {
			return err
		}
	}
	unread, err := notices.Unread(ctx, recipient)
	if err != nil {
		return err
	}
	notices.publish(ctx, recipient, "updated", NoticeEvent{IDs: ids, Unread: unread})
	return nil
}

// Unread counts an administrator's unread notices.
func (notices *Notices) Unread(ctx context.Context, recipient string) (int64, error) {
	return notices.kit.DB().Use[model.Notice]().Where("RecipientID", recipient).Where("Read", false).Count(ctx)
}

// List returns one page of an administrator's notices, newest first.
func (notices *Notices) List(ctx context.Context, recipient string, unreadOnly bool, page, size int) ([]NoticeView, int64, error) {
	query := notices.kit.DB().Use[model.Notice]().Where("RecipientID", recipient)
	if unreadOnly {
		query = query.Where("Read", false)
	}
	total, err := query.Count(ctx)
	if err != nil {
		return nil, 0, err
	}
	rows, err := query.OrderByDesc("ID").Limit(size).Offset((page - 1) * size).Get(ctx)
	if err != nil {
		return nil, 0, err
	}
	items := make([]NoticeView, 0, len(rows))
	for _, row := range rows {
		items = append(items, noticeView(row))
	}
	return items, total, nil
}

// Read returns the unread IDs from a bulk action so Undo can restore just that set.
func (notices *Notices) Read(ctx context.Context, recipient string, ids []uint64, unread bool) ([]uint64, error) {
	if len(ids) > 0 || unread {
		return nil, notices.setRead(ctx, recipient, ids, !unread)
	}
	rows, err := notices.kit.DB().Use[model.Notice]().Select("ID", "RecipientID").Where("RecipientID", recipient).Where("Read", false).Get(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	return ids, notices.setRead(ctx, recipient, ids, true)
}

// Delete removes one of an administrator's notices.
func (notices *Notices) Delete(ctx context.Context, recipient string, id uint64) error {
	if _, err := notices.kit.DB().Use[model.Notice]().Where("ID", id).Where("RecipientID", recipient).Delete(ctx); err != nil {
		return err
	}
	unread, err := notices.Unread(ctx, recipient)
	if err != nil {
		return err
	}
	notices.publish(ctx, recipient, "deleted", NoticeEvent{IDs: []uint64{id}, Unread: unread})
	return nil
}
