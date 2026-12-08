package admin

import (
	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/knowledge/internal/service"
)

type controller struct{ *service.Service }

func controllerFor(kit *aula.Kit) (*controller, error) {
	state, err := service.FromKit(kit)
	if err != nil {
		return nil, err
	}
	return &controller{Service: state}, nil
}
func Register(kit *aula.Kit) error {
	for _, register := range []func(*aula.Kit) error{registerBases, registerDocuments, registerSearch, registerDashboard} {
		if err := register(kit); err != nil {
			return err
		}
	}
	return nil
}
