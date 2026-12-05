package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/oro"
)

const SessionRevocationAction = "system.administrator.revoke_sessions"

var (
	ErrSessionRevocationTargetNotFound = errors.New("Administrator not found")
	ErrSessionRevocationForbidden      = errors.New("Cannot revoke sessions for this administrator")
)

func CanRevokeSessions(actorID uint64, actorSuperuser bool, target *model.Administrator) bool {
	return actorID != 0 && (actorID == target.ID || actorSuperuser || !target.Superuser)
}

func (svc *Service) RevokeSessions(ctx context.Context, actorID, targetID uint64, token, ip string) (int64, error) {
	var revoked int64
	err := svc.DB.Transaction(ctx, func(tx *oro.DB) error {
		actor, err := tx.Use[model.Administrator]().Where("ID", actorID).First(ctx)
		if err != nil {
			return err
		}
		if actor == nil || !actor.Enabled {
			return ErrSessionRevocationForbidden
		}
		target := actor
		if targetID != actorID {
			target, err = tx.Use[model.Administrator]().Where("ID", targetID).First(ctx)
			if err != nil {
				return err
			}
			if target == nil {
				return ErrSessionRevocationTargetNotFound
			}
		}
		if !CanRevokeSessions(actor.ID, actor.Superuser, target) {
			return ErrSessionRevocationForbidden
		}

		sessions := tx.Use[model.Session]().Where("AdminID", target.ID).Where(oro.Field("Expires").Gt(time.Now().Unix()))
		if target.ID == actor.ID {
			sessions = sessions.Where(oro.Field("TokenHash").NotEq(TokenHash(token)))
		}
		revoked, err = sessions.Delete(ctx)
		if err != nil {
			return err
		}
		_, err = tx.Use[model.Log]().Create(ctx, &model.Log{
			Kind: "operation", AdminID: actor.ID,
			Action: fmt.Sprintf("%s target=%d revoked=%d", SessionRevocationAction, target.ID, revoked),
			IP:     ip, Success: true,
		})
		return err
	})
	if err != nil {
		return 0, err
	}
	svc.InvalidateAdminSessions(targetID)
	return revoked, nil
}
