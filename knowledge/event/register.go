package event

import (
	"context"
	"encoding/json"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/knowledge/contract"
	"github.com/duxweb/aula-modules/knowledge/internal/service"
	"github.com/duxweb/runa/ai/vector"
	"github.com/duxweb/runa/event"
)

func Register(kit *aula.Kit, state *service.Service) {
	kit.Events().On(contract.VectorDrivers, func(_ context.Context, item *event.EventOf[*contract.Vectors]) error {
		return item.Payload.Registry.RegisterDriver(vector.Driver{Name: "database", Label: "Database", New: func(context.Context, json.RawMessage) (vector.Store, error) { return state.Vectors, nil }})
	}, event.ListenerName("knowledge.database.driver"), event.Priority(100), event.Isolate(false), event.Meta("aula.source_only", true))
	kit.Events().On(contract.ParserDrivers, func(context.Context, *event.EventOf[*contract.Parsers]) error { return nil }, event.ListenerName("knowledge.parser.defaults"), event.Meta("aula.source_only", true))
}

func Boot(ctx context.Context, kit *aula.Kit) error {
	state, err := service.FromKit(kit)
	if err != nil {
		return err
	}
	if err := kit.Events().Emit(ctx, contract.VectorDrivers, &contract.Vectors{Registry: state.VectorDrivers}); err != nil {
		return err
	}
	return kit.Events().Emit(ctx, contract.ParserDrivers, &contract.Parsers{Registry: state.Parsers})
}
