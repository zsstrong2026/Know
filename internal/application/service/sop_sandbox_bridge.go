package service

import (
	"context"
	"fmt"
	"log"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/Tencent/WeKnora/internal/application/service/sop/executor"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/sandbox"
	"github.com/Tencent/WeKnora/internal/types"
)

// soSandboxBridge 把 SOP 节点的宿主机工作区与执行会话的沙箱对齐。
//
// 平台智能体跑在沙箱里，模型只认 /workspace 这类沙箱路径，而 SOP 工作区在
// 宿主机上。没有这层映射时，任务书给出的宿主机路径在沙箱里不存在，
// write_sandbox_file 会以「超出可写范围」拒绝，产物永远写不出来。
//
// 映射口径（会话按节点隔离，一个节点一个会话）：
//   - 宿主机 inputs/<node> → 沙箱 layout.InputDir
//   - 宿主机 out/<node>    → 沙箱 layout.OutputDir
//   - 宿主机运行根          → 沙箱 layout.Root
type soSandboxBridge struct {
	mgr      sandbox.Manager
	resolver sandbox.TenantSandboxResolver
	pinner   *SessionSandboxPinner
	policy   WorkspaceSandboxPolicy
	host     HostSandboxManager
}

// NewSOPSandboxBridge 构造 SOP 沙箱桥。依赖与 agentService 解析沙箱时完全一致，
// 保证「同一个会话解析到同一个沙箱」。
func NewSOPSandboxBridge(
	mgr sandbox.Manager,
	resolver sandbox.TenantSandboxResolver,
	pinner *SessionSandboxPinner,
	policy WorkspaceSandboxPolicy,
	host HostSandboxManager,
) executor.SandboxBridge {
	return &soSandboxBridge{mgr: mgr, resolver: resolver, pinner: pinner, policy: policy, host: host}
}

var _ executor.SandboxBridge = (*soSandboxBridge)(nil)

// PrepareNodeSandbox 解析会话的沙箱目录，并把宿主机上的输入推进去。
func (b *soSandboxBridge) PrepareNodeSandbox(
	ctx context.Context, tb executor.TaskBook, sessionID string,
) (executor.SandboxPaths, error) {
	store, layout, err := b.resolve(ctx, tb, sessionID)
	if err != nil || store == nil {
		return executor.SandboxPaths{}, err
	}
	// 宿主布局（桌面 Lite）下 InputDir/OutputDir 为空：模型直接读写真实目录，
	// 不需要也不应该改写路径。
	if strings.TrimSpace(layout.InputDir) == "" || strings.TrimSpace(layout.OutputDir) == "" {
		return executor.SandboxPaths{}, nil
	}
	paths := executor.SandboxPaths{
		HostRoot:      tb.WorkspaceRoot,
		HostInputsDir: tb.InputsDir,
		HostOutDir:    tb.OutDir,
		OutDirRel:     hostOutRel(tb),
		Root:          layout.Root,
		InputsDir:     layout.InputDir,
		OutDir:        layout.OutputDir,
	}
	kept, err := b.uploadInputs(ctx, store, sessionID, tb, paths)
	if err != nil {
		return executor.SandboxPaths{}, err
	}
	// 输入目录还会被智能体回合的附件暂存清理一次：把本次写入的文件声明为
	// 保留路径，避免刚推进去的上游产物被当成陈旧附件删除。
	paths.KeepInputPaths = kept
	return paths, nil
}

// CollectNodeArtifacts 把沙箱产物目录里的文件拉回宿主机节点产物目录。
func (b *soSandboxBridge) CollectNodeArtifacts(
	ctx context.Context, tb executor.TaskBook, sessionID string, paths executor.SandboxPaths,
) error {
	if !paths.Usable() || strings.TrimSpace(tb.OutDir) == "" {
		return nil
	}
	store, _, err := b.resolve(ctx, tb, sessionID)
	if err != nil || store == nil {
		return err
	}
	entries, err := store.ListSessionFiles(ctx, sessionID, paths.OutDir)
	if err != nil {
		return fmt.Errorf("列出沙箱产物失败：%w", err)
	}
	for _, entry := range entries {
		if entry.Type != sandbox.RemoteEntryFile {
			continue
		}
		rel, err := relativeTo(paths.OutDir, entry.Path)
		if err != nil {
			continue
		}
		// 模型有时会把清单里的 out/<node>/ 前缀照搬进输出目录，多出一层；
		// 回收时去掉，落点与引擎按宿主路径校验的一致。
		rel = trimExtraNodeDir(rel, paths.OutDirRel)
		content, err := store.ReadSessionFile(ctx, sessionID, entry.Path)
		if err != nil {
			logger.Warnf(ctx, "[sop-sandbox] 读取沙箱产物 %s 失败：%v", entry.Path, err)
			continue
		}
		target := filepath.Join(tb.OutDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return fmt.Errorf("创建产物目录失败：%w", err)
		}
		if err := os.WriteFile(target, content, 0o644); err != nil {
			return fmt.Errorf("写回产物 %s 失败：%w", target, err)
		}
	}
	return nil
}

// resolve 解析会话沙箱与布局；返回的 store 为 nil 表示本次不走沙箱。
func (b *soSandboxBridge) resolve(
	ctx context.Context, tb executor.TaskBook, sessionID string,
) (sandbox.SessionFileStore, sandbox.WorkspaceLayout, error) {
	if b == nil || strings.TrimSpace(sessionID) == "" {
		// 会话为空意味着本次无法定位沙箱：输入上传与产物回收都会被跳过，
		// 这里显式告警，避免再次出现“无日志、无产物”的静默失败。
		log.Printf("[sop-sandbox] 节点 %s 会话为空，跳过沙箱输入与产物桥接", tb.NodeID)
		return nil, sandbox.WorkspaceLayout{}, nil
	}
	tenantID, _ := types.TenantIDFromContext(ctx)
	if tenantID == 0 {
		tenantID = tb.TenantID
	}
	configID := ""
	if tb.Role != nil {
		configID = tb.Role.Config.SandboxConfigID
	}
	mgr, _, err := resolveSandboxForExecution(
		ctx, b.resolver, b.mgr, b.pinner, tenantID, sessionID, configID, b.policy,
		withLiteHostSandbox(b.host.Manager), withLiteDesktop(b.host.Desktop),
	)
	if err != nil {
		return nil, sandbox.WorkspaceLayout{}, fmt.Errorf("解析会话沙箱失败：%w", err)
	}
	layout := sessionWorkspaceLayout(ctx, sessionID, mgr, nil, b.host.Manager, configID)
	return sessionSandboxFileStore(mgr), layout, nil
}

// uploadInputs 把宿主机输入目录与项目简报推进沙箱输入目录，并返回写入的
// 沙箱路径，供调用方在智能体回合中声明保留。
//
// 只覆盖推送，不删除沙箱里已有的文件：沙箱可能残留上一次尝试的内容，清理
// 属于会话生命周期的事，这里不做。
func (b *soSandboxBridge) uploadInputs(
	ctx context.Context,
	store sandbox.SessionFileStore,
	sessionID string,
	tb executor.TaskBook,
	paths executor.SandboxPaths,
) ([]string, error) {
	kept := make([]string, 0, 4)
	hostInputs := strings.TrimSpace(tb.InputsDir)
	// 首个节点没有上游产物，输入目录可能压根没建：这不是错误，跳过即可。
	if info, statErr := os.Stat(hostInputs); hostInputs != "" && statErr == nil && info.IsDir() {
		err := filepath.WalkDir(hostInputs, func(p string, d os.DirEntry, walkErr error) error {
			if walkErr != nil || d.IsDir() {
				return walkErr
			}
			rel, err := filepath.Rel(hostInputs, p)
			if err != nil {
				return err
			}
			content, err := os.ReadFile(p)
			if err != nil {
				return fmt.Errorf("读取输入 %s 失败：%w", p, err)
			}
			target := path.Join(paths.InputsDir, filepath.ToSlash(rel))
			if err := store.WriteSessionInputFile(ctx, sessionID, target, content); err != nil {
				return fmt.Errorf("上传输入 %s 失败：%w", target, err)
			}
			kept = append(kept, target)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	// 项目简报在运行根的 inputs/ 下，与节点输入目录不是同一级，单独推一次。
	if root := strings.TrimSpace(paths.HostRoot); root != "" {
		brief := filepath.Join(root, "inputs", "project-brief.md")
		if content, err := os.ReadFile(brief); err == nil {
			target := path.Join(paths.InputsDir, "project-brief.md")
			if err := store.WriteSessionInputFile(ctx, sessionID, target, content); err != nil {
				return nil, fmt.Errorf("上传项目简报失败：%w", err)
			}
			kept = append(kept, target)
		}
	}
	if len(kept) > 0 {
		return kept, nil
	}
	// 一处都没写时也要触发一次：WriteSessionInputFile 是唯一会按需启动沙箱的
	// 入口，不写就不会有 live sandbox，后续 read_file / write_sandbox_file
	// 全部会以「no live sandbox」失败。
	target := path.Join(paths.InputsDir, "no-upstream-inputs.md")
	if err := store.WriteSessionInputFile(ctx, sessionID, target,
		[]byte("# 无上游产物\n\n本次节点没有上游产物文件。\n")); err != nil {
		return nil, fmt.Errorf("初始化沙箱输入目录失败：%w", err)
	}
	return []string{target}, nil
}

// hostOutRel 取节点产物目录相对运行根的斜杠路径（如 out/<node>），
// 用于把任务书产物清单里的相对前缀映射到沙箱输出目录。
func hostOutRel(tb executor.TaskBook) string {
	root := strings.TrimSpace(tb.WorkspaceRoot)
	out := strings.TrimSpace(tb.OutDir)
	if root == "" || out == "" {
		return ""
	}
	rel, err := filepath.Rel(filepath.FromSlash(root), filepath.FromSlash(out))
	if err != nil {
		return ""
	}
	rel = filepath.ToSlash(rel)
	if rel == "." || strings.HasPrefix(rel, "../") || rel == ".." {
		return ""
	}
	return rel
}

// relativeTo 取 entry 相对 base 的斜杠路径；越界（含 ..）返回错误。
func relativeTo(base, entry string) (string, error) {
	rel, err := filepath.Rel(filepath.FromSlash(base), filepath.FromSlash(entry))
	if err != nil {
		return "", err
	}
	rel = filepath.ToSlash(rel)
	if rel == "." || strings.HasPrefix(rel, "../") || rel == ".." {
		return "", fmt.Errorf("产物路径越界：%s", entry)
	}
	return rel, nil
}

// trimExtraNodeDir 去掉产物相对路径上多写的一层节点目录（out/<node>/ 里的 <node>）。
func trimExtraNodeDir(rel, outDirRel string) string {
	node := path.Base(strings.Trim(strings.TrimSpace(outDirRel), "/"))
	if node == "" || node == "." || node == "/" {
		return rel
	}
	if strings.HasPrefix(rel, node+"/") {
		return strings.TrimPrefix(rel, node+"/")
	}
	return rel
}
