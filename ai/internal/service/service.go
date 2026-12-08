package service

import (
	"errors"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai/internal/secret"
	runaai "github.com/duxweb/runa/ai"
	aisearch "github.com/duxweb/runa/ai/search"
	aistore "github.com/duxweb/runa/ai/session/orostore"
)

type Service struct {
	Kit         *aula.Kit
	Models      *runaai.Registry
	Search      *aisearch.Registry
	Sessions    *aistore.Store
	Checkpoints *aistore.Checkpoints
	Secrets     *secret.Codec
	// Discovery bounds remote model listing; zero values use the defaults.
	Discovery DiscoveryOptions
	// CatalogURL overrides the models.dev catalog URL (defaults to DefaultCatalogURL).
	CatalogURL string
	// CatalogRefreshTTL controls how often the model catalog auto-refreshes when viewed (default 24h).
	CatalogRefreshTTL time.Duration
	// DisableAutoCatalogRefresh disables background catalog auto-refresh (intended for offline unit tests).
	DisableAutoCatalogRefresh bool
	// AllowPrivateMCP allows connecting to private/loopback MCP endpoints (for local tests).
	AllowPrivateMCP bool
	// HTTPTransport optionally overrides the SSRF-hardened aula.SafeHTTPTransport()
	// used for remote provider discovery and model catalog refresh (intended for tests).
	HTTPTransport http.RoundTripper
	catalog       catalogCache
	router          *modelRouterState
	rpm             *rpmLimiter
	metaCacheOnce   sync.Once
	metaCache       atomic.Pointer[assistantMetaCache]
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
	svc := &Service{
		Kit:         kit,
		Models:      runaai.NewRegistry(),
		Search:      aisearch.NewRegistry(),
		Sessions:    &aistore.Store{DB: kit.DB()},
		Checkpoints: &aistore.Checkpoints{DB: kit.DB()},
		Secrets:     secrets,
		router:      newModelRouterState(),
		rpm:         newRPMLimiter(),
	}
	svc.metaCache.Store(newAssistantMetaCache(defaultAssistantMetaCacheTTL))
	return svc, nil
}
func FromKit(kit *aula.Kit) (*Service, error) {
	state, ok := kit.RouteRegistry().Services()["aula.ai"].(*Service)
	if !ok {
		return nil, errors.New("ai: module state is unavailable")
	}
	return state, nil
}
