package api

import (
	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai/internal/service"
)

func Register(kit *aula.Kit) error {
	state, err := service.FromKit(kit)
	if err != nil {
		return err
	}
	if err := registerChat(kit, state); err != nil {
		return err
	}
	return registerExternal(kit, state)
}
