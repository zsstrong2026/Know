// credential.go 是 CLI 凭据的业务层：写入（加密由模型负责）、脱敏列表、删除，
// 以及「本机装了哪些 CLI」的探测与安装指引。
//
// 两条口径：
//   - 明文永不回显：列表只给尾 4 位；解密后的明文只在执行器注入 env 时使用；
//   - 探测是只读且带超时：`<binary> --version` 卡住不能挂住整个设置页（3s 上限），
//     未安装时给一条可照着做的安装指引，而不是只返回「未安装」。
package sop

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/application/service/sop/executor/cli"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// CLIStatus 一个本地 CLI 的安装状态（设置页「本地 CLI」区块的数据源）。
type CLIStatus struct {
	Kind      string `json:"kind"`
	Binary    string `json:"binary"`
	Installed bool   `json:"installed"`
	Version   string `json:"version,omitempty"`
	Guidance  string `json:"guidance,omitempty"`
	// Installable 表示该 CLI 有内置安装源，设置页可给「一键安装」按钮。
	Installable bool `json:"installable"`
}

// cliAdapters 是全部 10 个适配器（顺序即设置页展示顺序）。
func cliAdapters() []cli.Adapter {
	return []cli.Adapter{
		cli.ClaudeAdapter{}, cli.OpencodeAdapter{}, cli.CursorAdapter{}, cli.AgyAdapter{},
		cli.KimiAdapter{}, cli.PiAdapter{}, cli.DshAdapter{}, cli.ZcodeAdapter{},
		cli.CodebuddyAdapter{}, cli.CodexAdapter{},
	}
}

// cliGuidance 是各 CLI 的安装指引（白话，给出包名与官方方式）。
var cliGuidance = map[string]string{
	"claude":       "安装 Claude Code：npm install -g @anthropic-ai/claude-code，安装后运行 claude 完成登录",
	"opencode":     "安装 opencode：npm install -g opencode-ai，详见 opencode 官方文档",
	"cursor-agent": "安装 Cursor CLI：见 Cursor 官网 Agent 文档，安装后运行 cursor-agent login",
	"agy":          "安装 Antigravity CLI：见官方文档，安装后运行 agy 完成登录",
	"kimi":         "安装 Kimi Code CLI：见 Moonshot 官方文档，安装后运行 kimi 完成登录",
	"pi":           "安装 pi-coding-agent：npm install -g @mariozechner/pi-coding-agent",
	"dsh":          "安装 DeepSeek CLI：见 DeepSeek 官方文档，安装后配置 API Key",
	"zcode":        "安装 zcode CLI：见官方文档，安装后在设置里填写 API Key",
	"codebuddy":    "安装 CodeBuddy CLI：见官方文档，安装后在设置里填写 API Key",
	"codex":        "安装 OpenAI Codex CLI：npm install -g @openai/codex，安装后运行 codex login",
}

// cliInstallPackages 是「一键安装」白名单：kind → 官方 npm 包名。
//
// 只收官方 npm 包。cursor-agent / agy / kimi / zcode 的官方安装方式不是 npm，
// 硬写包名容易装到同名山寨包，因此继续走设置页的手动指引。
var cliInstallPackages = map[string]string{
	"claude":   "@anthropic-ai/claude-code",
	"opencode": "opencode-ai",
	"pi":       "@earendil-works/pi-coding-agent",
	// dsh 的 latest 指向 rc 预发布版，npm 10 解析 `*` 时会把预发布排除掉
	//（ETARGET），必须锁版本；升级时同步 docker/Dockerfile.anydoc 的 DSH_VERSION。
	"dsh":       "@deepseek-ai/dsh@0.2.2-rc.5",
	"codebuddy": "@tencent-ai/codebuddy-code",
	"codex":     "@openai/codex",
}

// cliInstallTimeout 是单次一键安装的总上限（可能包含 Node 运行时下载 + npm 安装）。
const cliInstallTimeout = 10 * time.Minute

// cliInstallOutputLimit 回传给前端的日志尾部长度（字符），避免刷屏。
const cliInstallOutputLimit = 4000

// cliNpmRegistryFallback 是官方源失败后的备用镜像：
// 容器内直连 registry.npmjs.org 常超时（ETIMEDOUT），本地部署基本都在国内网络。
const cliNpmRegistryFallback = "https://registry.npmmirror.com"

// nodeRuntimeVersion 是一键安装时自举的 Node 版本：
// 基础镜像只带 Node 18，而 pi / codebuddy / dsh 等新 CLI 要求 >=20/22/24，
// 装上也会运行失败。取 Node 24 LTS（当前 CLI 生态的最高下限）。
// 必须与 docker/Dockerfile.anydoc 的 node_ver 保持一致。
const nodeRuntimeVersion = "v24.22.3"

// nodeRuntimeMinMajor 是可用 Node 的最低主版本：dsh 0.2.2-rc 起要求 >=24.9。
const nodeRuntimeMinMajor = 24

// nodeRuntimeMirror 同走国内镜像：容器内下载 nodejs.org 经常超时。
const nodeRuntimeMirror = "https://npmmirror.com/mirrors/node"

// CredentialService CLI 凭据与安装状态。
type CredentialService struct {
	repo interfaces.SopCredentialRepository
	// cliStatus* 是 Status 的进程内缓存（见 Status 注释）。
	cliStatusMu sync.Mutex
	cliStatus   []CLIStatus
	cliStatusAt time.Time
	// installMu 保证同一时刻只跑一个 npm 全局安装：并发写全局 node_modules 会互相踩。
	installMu sync.Mutex
}

// cliStatusTTL 是 CLI 探测结果的缓存时长：设置页轮询与多人同时打开都会反复调
// Status，每次 10 次 LookPath + 10 次 --version 的代价没必要重复付。
const cliStatusTTL = time.Minute

// NewCredentialService 构造凭据服务；repo 可 nil（只做 PATH 探测时）。
func NewCredentialService(repo interfaces.SopCredentialRepository) *CredentialService {
	// 必须在服务启动早期挂好用户级运行时路径：容器里后端以 appuser 运行，
	// 一键安装只能落到 HOME，而探测/执行 CLI 都走进程 PATH。
	prependUserRuntimePaths()
	return &CredentialService{repo: repo}
}

// cliHomeDir 返回当前用户 HOME；拿不到时返回空。
func cliHomeDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return home
}

// cliUserNpmPrefix 是用户级 npm 全局前缀；HOME 不可用时返回空（退回系统前缀）。
func cliUserNpmPrefix() string {
	if home := cliHomeDir(); home != "" {
		return filepath.Join(home, ".npm-global")
	}
	return ""
}

// prependUserRuntimePaths 把用户级 Node 与 npm 全局 bin 目录插到 PATH 最前面。
// 顺序保证 ~/.node/bin 在 ~/.npm-global/bin 之前：npm 脚本的 shebang 要用新 node。
func prependUserRuntimePaths() {
	if home := cliHomeDir(); home != "" {
		prependPath(filepath.Join(home, ".npm-global", "bin"))
		prependPath(filepath.Join(home, ".node", "bin"))
	}
	// 镜像固化版 Node（docker/Dockerfile.anydoc 装在 /opt/node）：
	// 老镜像里它可能不在 PATH，显式探测一次，保证拉起 CLI 时用新版 Node。
	if nodeMajor(exec.Command("/opt/node/bin/node", "-v")) >= nodeRuntimeMinMajor {
		prependPath("/opt/node/bin")
	}
}

// prependPath 幂等置顶 PATH；目录不存在时不加，避免污染 PATH。
// 已存在但不在首位时也移到首位，保证调用顺序即优先级（如 ~/.node/bin 优先于 npm 全局 bin）。
func prependPath(dir string) {
	if _, err := os.Stat(dir); err != nil {
		return
	}
	sep := string(os.PathListSeparator)
	kept := make([]string, 0, 8)
	for _, p := range filepath.SplitList(os.Getenv("PATH")) {
		if p != dir {
			kept = append(kept, p)
		}
	}
	next := dir
	if len(kept) > 0 {
		next += sep + strings.Join(kept, sep)
	}
	_ = os.Setenv("PATH", next)
}

// ensureNodeRuntime 保证 PATH 上有 >=nodeRuntimeMinMajor 的 node；返回需要回显给用户的说明。
//
// 基础镜像自带 Node 18，而 pi / codebuddy / dsh 等新 CLI 要求更高版本：
// 不补齐运行时，「装上了」也跑不起来。首次安装时把官方包解压到 ~/.node，
// 不动系统 /usr/bin/node。
func ensureNodeRuntime(ctx context.Context) (string, error) {
	if nodeMajor(exec.Command("node", "-v")) >= nodeRuntimeMinMajor {
		return "", nil
	}
	home := cliHomeDir()
	if home == "" {
		return "", errors.New("无法定位用户目录，不能准备 Node 运行时")
	}
	dest := filepath.Join(home, ".node")
	bin := filepath.Join(dest, "bin")
	if nodeMajor(exec.Command(filepath.Join(bin, "node"), "-v")) >= nodeRuntimeMinMajor {
		prependPath(bin)
		return "", nil
	}
	if err := installNodeRuntime(ctx, dest); err != nil {
		return "", fmt.Errorf("准备 Node %s 运行时失败：%w", nodeRuntimeVersion, err)
	}
	prependPath(bin)
	return fmt.Sprintf("已准备 Node %s 运行时（%s）\n", nodeRuntimeVersion, dest), nil
}

// nodeMajor 执行 `node -v` 并解析主版本号；失败返回 0。
func nodeMajor(cmd *exec.Cmd) int {
	out, err := cmd.Output()
	if err != nil {
		return 0
	}
	v := strings.TrimPrefix(strings.TrimSpace(string(out)), "v")
	if i := strings.IndexByte(v, '.'); i > 0 {
		v = v[:i]
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0
	}
	return n
}

// installNodeRuntime 下载官方 Linux 包、校验 SHA256 后解压到 dest。
func installNodeRuntime(ctx context.Context, dest string) error {
	arch := "x64"
	if runtime.GOARCH == "arm64" {
		arch = "arm64"
	}
	name := fmt.Sprintf("node-%s-linux-%s", nodeRuntimeVersion, arch)
	base := nodeRuntimeMirror + "/" + nodeRuntimeVersion

	sums, err := httpGet(ctx, base+"/SHASUMS256.txt")
	if err != nil {
		return err
	}
	want := ""
	for _, line := range strings.Split(string(sums), "\n") {
		if f := strings.Fields(line); len(f) == 2 && f[1] == name+".tar.gz" {
			want = f[0]
			break
		}
	}
	if want == "" {
		return fmt.Errorf("镜像里找不到 %s.tar.gz 的校验值", name)
	}
	blob, err := httpGet(ctx, base+"/"+name+".tar.gz")
	if err != nil {
		return err
	}
	sum := sha256.Sum256(blob)
	if hex.EncodeToString(sum[:]) != want {
		return errors.New("Node 安装包校验失败，已中止（请重试或检查镜像）")
	}
	tmp := dest + ".tmp"
	_ = os.RemoveAll(tmp)
	if err := extractNodeTarGz(blob, name, tmp); err != nil {
		return err
	}
	_ = os.RemoveAll(dest)
	return os.Rename(tmp, dest)
}

// httpGet 统一带 UA 的 GET（部分镜像会拒绝空 UA）。
func httpGet(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "WeKnora-CLI-Installer")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("下载 %s 失败：HTTP %d", url, resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

// extractNodeTarGz 解压 Node 包，剥掉顶层目录，只保留运行时需要的目录。
func extractNodeTarGz(blob []byte, root, dest string) error {
	zr, err := gzip.NewReader(bytes.NewReader(blob))
	if err != nil {
		return err
	}
	defer zr.Close()
	tr := tar.NewReader(zr)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(filepath.Clean(hdr.Name), root), "/")
		if rel == "" || rel == "." || strings.HasPrefix(rel, "..") {
			continue
		}
		isWanted := strings.HasPrefix(rel, "bin/") || strings.HasPrefix(rel, "lib/") ||
			strings.HasPrefix(rel, "include/") || strings.HasPrefix(rel, "share/")
		if !isWanted {
			continue
		}
		target := filepath.Join(dest, rel)
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeSymlink:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			_ = os.Remove(target)
			if err := os.Symlink(hdr.Linkname, target); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			f, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, os.FileMode(hdr.Mode)&0o777)
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(f, tr)
			closeErr := f.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
		}
	}
}

// CredentialView 脱敏后的凭据（列表与写入响应共用）。
type CredentialView struct {
	CLIKind      string `json:"cli_kind"`
	Name         string `json:"name"`
	BaseURL      string `json:"base_url,omitempty"`
	DefaultModel string `json:"default_model,omitempty"`
	// APIKeyTail 只保留末 4 位，用于「是不是同一把密钥」的肉眼确认。
	APIKeyTail string `json:"api_key_tail"`
	UpdatedAt  string `json:"updated_at,omitempty"`
}

// Upsert 写入/更新凭据（apiKey 为空表示沿用旧密钥）。
func (s *CredentialService) Upsert(
	ctx context.Context, tenantID uint64, userID, kind, name, apiKey, baseURL, model string,
) (*CredentialView, error) {
	if s.repo == nil {
		return nil, errors.New("凭据服务未就绪：仓储未注入")
	}
	kind = strings.TrimSpace(kind)
	if kind == "" {
		return nil, errors.New("请选择本地 CLI 类型")
	}
	c := &types.SopCLICredential{
		TenantID: tenantID, OwnerUserID: userID, CLIKind: kind,
		APIKey: strings.TrimSpace(apiKey), BaseURL: strings.TrimSpace(baseURL),
		DefaultModel: strings.TrimSpace(model), Extra: map[string]any{},
	}
	if n := strings.TrimSpace(name); n != "" {
		c.Extra["name"] = n
	}
	if err := s.repo.Upsert(ctx, c); err != nil {
		return nil, err
	}
	// 回读再出视图：api_key 留空时库里仍是旧密钥，用入参拼尾号会误导。
	if saved, err := s.repo.Get(ctx, tenantID, userID, kind); err == nil && saved != nil {
		c = saved
	}
	return credentialView(c), nil
}

// ListMasked 列当前用户的凭据（脱敏）。
func (s *CredentialService) ListMasked(
	ctx context.Context, tenantID uint64, userID string,
) ([]CredentialView, error) {
	if s.repo == nil {
		return nil, errors.New("凭据服务未就绪：仓储未注入")
	}
	list, err := s.repo.ListByOwner(ctx, tenantID, userID)
	if err != nil {
		return nil, err
	}
	out := make([]CredentialView, 0, len(list))
	for _, c := range list {
		out = append(out, *credentialView(&c))
	}
	return out, nil
}

// Delete 删除某 CLI 种类的凭据（软删）。
func (s *CredentialService) Delete(ctx context.Context, tenantID uint64, userID, kind string) error {
	if s.repo == nil {
		return errors.New("凭据服务未就绪：仓储未注入")
	}
	cur, err := s.repo.Get(ctx, tenantID, userID, strings.TrimSpace(kind))
	if err != nil {
		return err
	}
	return s.repo.Delete(ctx, tenantID, cur.ID)
}

// credentialView 把凭据转成脱敏视图。
func credentialView(c *types.SopCLICredential) *CredentialView {
	name, _ := c.Extra["name"].(string)
	view := &CredentialView{
		CLIKind: c.CLIKind, Name: name, BaseURL: c.BaseURL,
		DefaultModel: c.DefaultModel, APIKeyTail: tail4(c.APIKey),
	}
	if !c.UpdatedAt.IsZero() {
		view.UpdatedAt = c.UpdatedAt.Format("2006-01-02 15:04:05")
	}
	return view
}

// tail4 取字符串末 4 位（不足 4 位就全给）。
func tail4(s string) string {
	rs := []rune(strings.TrimSpace(s))
	if len(rs) <= 4 {
		return string(rs)
	}
	return string(rs[len(rs)-4:])
}

// cliVersionTimeout 是 `<binary> --version` 的上限：探测不该挂住设置页。
const cliVersionTimeout = 3 * time.Second

// Status 逐个 CLI 探测安装状态（结果进程内缓存 cliStatusTTL，返回副本）。
//
// 探测涉及 10 次 LookPath 与最多 10 次 `--version`（每次 3s 上限）：设置页轮询
// 与多人同时打开会把开销叠加起来，而 CLI 是否安装在一分钟内不会变。
func (s *CredentialService) Status(ctx context.Context) []CLIStatus {
	s.cliStatusMu.Lock()
	defer s.cliStatusMu.Unlock()
	if s.cliStatus != nil && time.Since(s.cliStatusAt) < cliStatusTTL {
		return append([]CLIStatus(nil), s.cliStatus...)
	}
	out := s.probeStatus(ctx)
	s.cliStatus = append([]CLIStatus(nil), out...)
	s.cliStatusAt = time.Now()
	return out
}

// probeStatus 实际执行一次全量探测（不加锁、不缓存）。
func (s *CredentialService) probeStatus(ctx context.Context) []CLIStatus {
	out := make([]CLIStatus, 0, len(cliAdapters()))
	for _, a := range cliAdapters() {
		binary := a.BinaryName()
		status := CLIStatus{
			Kind: a.Kind(), Binary: binary,
			Installable: cliInstallPackages[a.Kind()] != "",
		}
		if path, err := exec.LookPath(binary); err == nil && path != "" {
			status.Installed = true
			status.Version = cliVersion(ctx, binary)
		} else {
			status.Guidance = cliGuidance[a.Kind()]
		}
		out = append(out, status)
	}
	return out
}

// cliVersion 调 `<binary> --version` 取首行（失败返回空，不影响「已安装」判定）。
func cliVersion(ctx context.Context, binary string) string {
	runCtx, cancel := context.WithTimeout(ctx, cliVersionTimeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, binary, "--version")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	line := strings.SplitN(strings.TrimSpace(string(out)), "\n", 2)[0]
	return strings.TrimSpace(line)
}

// Install 一键把某个 CLI 装进当前运行环境（通常是后端容器）。
//
// 只允许 cliInstallPackages 白名单里的官方 npm 包；装完清空状态缓存，
// 设置页刷新即可看到「已安装」。返回日志尾部，失败时供用户/运维排查。
func (s *CredentialService) Install(ctx context.Context, kind string) (string, error) {
	kind = strings.TrimSpace(kind)
	pkg, ok := cliInstallPackages[kind]
	if !ok {
		return "", errors.New("该 CLI 暂无内置安装源，请按安装指引手动安装")
	}
	if _, err := exec.LookPath("npm"); err != nil {
		return "", errors.New("当前运行环境没有 npm，无法一键安装")
	}
	if !s.installMu.TryLock() {
		return "", errors.New("已有安装任务在进行，请稍后再试")
	}
	defer s.installMu.Unlock()

	runCtx, cancel := context.WithTimeout(ctx, cliInstallTimeout)
	defer cancel()
	// 先补齐 Node 运行时：容器自带 Node 18，新 CLI 装上也跑不起来。
	prepLog, err := ensureNodeRuntime(runCtx)
	if err != nil {
		return "", err
	}
	prefix := cliUserNpmPrefix()
	out, err := runNpmGlobalInstall(runCtx, pkg, prefix, "")
	if err != nil && runCtx.Err() == nil {
		// 官方源超时/不可达时回退到镜像再试一次；两次共用同一个总超时。
		out, err = runNpmGlobalInstall(runCtx, pkg, prefix, cliNpmRegistryFallback)
	}
	// 安装产物落在用户级目录（~/.npm-global/bin）。若进程启动时这些目录还不存在，
	// 启动期补过的 PATH 里就没有它们；这里重新补一次，避免「装成功但仍显示未安装」。
	prependUserRuntimePaths()
	// 无论成败都清缓存：失败后也允许用户重试后再刷新状态。
	s.clearStatusCache()
	logTail := tailText(out, cliInstallOutputLimit)
	if err != nil {
		if runCtx.Err() == context.DeadlineExceeded {
			return prepLog + logTail, errors.New("安装超时，请稍后重试")
		}
		return prepLog + logTail, errors.New("安装失败：" + err.Error())
	}
	return prepLog + logTail, nil
}

// runNpmGlobalInstall 执行一次全局安装；prefix 为空用 npm 默认前缀，
// registry 为空用 npm 配置里的源。
func runNpmGlobalInstall(ctx context.Context, pkg, prefix, registry string) ([]byte, error) {
	args := []string{"install", "-g", "--no-fund", "--no-audit"}
	if prefix != "" {
		args = append(args, "--prefix="+prefix)
	}
	args = append(args, pkg)
	if registry != "" {
		args = append(args, "--registry="+registry)
	}
	return exec.CommandContext(ctx, "npm", args...).CombinedOutput()
}

// clearStatusCache 让下一次 Status 重新探测（安装完成后立即生效）。
func (s *CredentialService) clearStatusCache() {
	s.cliStatusMu.Lock()
	s.cliStatus = nil
	s.cliStatusAt = time.Time{}
	s.cliStatusMu.Unlock()
}

// tailText 只保留输出尾部 limit 个字符，避免 npm 日志把响应撑爆。
func tailText(b []byte, limit int) string {
	rs := []rune(strings.TrimSpace(string(b)))
	if len(rs) > limit {
		rs = rs[len(rs)-limit:]
	}
	return string(rs)
}
