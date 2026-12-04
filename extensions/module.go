package extensions

import (
	"context"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/extensions/admin"
	"github.com/duxweb/aula-modules/extensions/internal/service"
)

type Module struct{}

func (Module) Name() string { return "extensions" }

func (Module) Register(_ context.Context, kit *aula.Kit) error {
	svc := service.New(kit)
	if err := admin.Register(kit, svc); err != nil {
		return err
	}
	return kit.Assets(assets)
}
