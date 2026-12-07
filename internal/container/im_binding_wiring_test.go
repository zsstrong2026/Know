package container

import (
	"testing"

	"go.uber.org/dig"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/im"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// Embedding the interface gives the stub every method without hand-writing
// them; the binding provider only stores these collaborators, never calls them.
type stubTenantMembers struct{ interfaces.TenantMemberService }

type stubUsers struct{ interfaces.UserService }

// TestIMBindingWiringResolvesHandler pins the identity-binding DI graph:
// repository → *im.BindingService → *handler.IMBindingHandler. A missing
// provider or a mistyped dependency here is invisible to handler unit tests
// (they construct the handler directly) and would only surface as a 404 at
// runtime, because the router registers the routes behind a nil check on
// params.IMBindingHandler.
//
// The container is built without dig.DryRun so provider functions actually
// run: a zero value returned by dry-run would make the non-nil assertions
// below vacuous.
func TestIMBindingWiringResolvesHandler(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open in-mem db: %v", err)
	}

	c := dig.New()
	provide := func(constructor interface{}) {
		t.Helper()
		if err := c.Provide(constructor); err != nil {
			t.Fatalf("provide %T: %v", constructor, err)
		}
	}
	provide(func() *gorm.DB { return db })
	provide(func() interfaces.TenantMemberService { return &stubTenantMembers{} })
	provide(func() interfaces.UserService { return &stubUsers{} })
	provide(repository.NewIMBindingRepository)
	provide(provideIMBindingService)
	provide(handler.NewIMBindingHandler)

	err = c.Invoke(func(
		h *handler.IMBindingHandler,
		svc *im.BindingService,
		repo interfaces.IMBindingRepository,
	) {
		if repo == nil {
			t.Fatal("IMBindingRepository resolved to nil")
		}
		if svc == nil {
			t.Fatal("BindingService resolved to nil")
		}
		if h == nil {
			t.Fatal("IMBindingHandler resolved to nil; router would skip the binding routes")
		}
	})
	if err != nil {
		t.Fatalf("container could not build the IM binding graph: %v", err)
	}
}
