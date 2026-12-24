package container

import (
	"testing"

	"go.uber.org/dig"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/application/service/workbench"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// 以下的空壳只为让 provider 函数签名可解析；本测试从不调用它们的方法
// （AIService 的构造只做赋值，HTTP handler 只保存服务指针）。
type stubWorkbenchRepo struct{ interfaces.WorkbenchRepository }

type stubModelService struct{ interfaces.ModelService }

type stubCustomAgentService struct{ interfaces.CustomAgentService }

type stubSessionService struct{ interfaces.SessionService }

type stubKnowledgeBaseService struct {
	interfaces.KnowledgeBaseService
}

type stubCompileService struct {
	interfaces.CompileService
}

// TestWorkbenchTodoWiringResolvesHandler pins the IM 待办 DI 切片：
// 仓储 → *workbench.AIService（WithTodoRepo）→ *handler.WorkbenchTodoHandler。
//
// 这条链路断掉不会编译失败也不会让服务起不来：router.go 对
// params.WorkbenchTodoHandler 做 nil 判断，缺 provider 只是静默不注册路由，
// 表现为线上 404。handler 单测直接 new 出 handler，同样看不到这个问题。
//
// 容器不设 DryRun：dry-run 的零返回值会让下面的非 nil 断言变成空转，
// 而这里要证明的正是「真正的 provider 跑完以后 handler 是有内容的」。
func TestWorkbenchTodoWiringResolvesHandler(t *testing.T) {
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
	provide(func() interfaces.WorkbenchRepository { return &stubWorkbenchRepo{} })
	provide(func() interfaces.ModelService { return &stubModelService{} })
	provide(func() interfaces.CustomAgentService { return &stubCustomAgentService{} })
	provide(func() interfaces.SessionService { return &stubSessionService{} })
	provide(func() interfaces.KnowledgeBaseService { return &stubKnowledgeBaseService{} })
	provide(func() interfaces.CompileService { return &stubCompileService{} })
	provide(func() *config.Config { return &config.Config{} })
	// 技能服务在生产里是可选的（AIService 的 provider 判空才 WithSkills），
	// 这里给一个零值实例即可，不需要可用的依赖。
	provide(func() *service.TenantSkillService { return &service.TenantSkillService{} })
	provide(repository.NewWorkbenchTodoRepository)
	provide(provideWorkbenchAIService)
	provide(handler.NewWorkbenchTodoHandler)

	err = c.Invoke(func(
		h *handler.WorkbenchTodoHandler,
		svc *workbench.AIService,
		todoRepo interfaces.WorkbenchTodoRepository,
	) {
		if todoRepo == nil {
			t.Fatal("WorkbenchTodoRepository resolved to nil")
		}
		if svc == nil {
			t.Fatal("workbench.AIService resolved to nil")
		}
		if h == nil {
			// 路由按非 nil 注册：nil 就等于线上 404。
			t.Fatal("WorkbenchTodoHandler resolved to nil; router would skip the todo routes")
		}
	})
	if err != nil {
		t.Fatalf("container could not build the workbench todo graph: %v", err)
	}
}
