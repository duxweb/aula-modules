package service

import (
	"errors"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai/internal/secret"
	runaai "github.com/duxweb/runa/ai"
	aistore "github.com/duxweb/runa/ai/session/orostore"
)

type Service struct {
	Kit         *aula.Kit
	Models      *runaai.Registry
	Sessions    *aistore.Store
	Checkpoints *aistore.Checkpoints
	Secrets     *secret.Codec
}

func New(kit *aula.Kit) (*Service, error) {
	root := ""
	if kit.Setup() != nil {
		root = kit.Setup().Root()
	}
	secrets, err := secret.Load(root)
	if err != nil {
		return nil, err
	}
	return &Service{Kit: kit, Models: runaai.NewRegistry(), Sessions: &aistore.Store{DB: kit.DB()}, Checkpoints: &aistore.Checkpoints{DB: kit.DB()}, Secrets: secrets}, nil
}
func FromKit(kit *aula.Kit) (*Service, error) {
	state, ok := kit.RouteRegistry().Services()["aula.ai"].(*Service)
	if !ok {
		return nil, errors.New("ai: module state is unavailable")
	}
	return state, nil
}
