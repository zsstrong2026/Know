// action.go 是 action 节点的确定性外部动作执行器（阶段一：HTTP 请求 / 通知 / 知识库写入）。
//
// 三条口径：
//   - 动作节点是确定性步骤：不经过模型，只按模板配置 + 运行输入 + 上游产物执行；
//   - 凭据不进模板：只按 credential_id 取租户级连接凭据，密钥只在内存里拼请求头；
//   - 留痕脱敏：evidence 只存方法/脱敏 URL/状态/响应摘录（截断）/外部单号，不存密钥与完整响应。
package sop

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/application/service/sop/engine"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// ActionDeps 动作执行器的外部依赖（部分可 nil，运行时会给出白话错误）。
type ActionDeps struct {
	Connections interfaces.SopConnectionCredentialRepository
	Notify      interface {
		Notify(ctx context.Context, n *types.Notification)
	}
	Push      IPusher
	Bindings  interfaces.IMBindingRepository
	Knowledge interface {
		CreateKnowledgeFromManual(
			ctx context.Context, kbID string, payload *types.ManualKnowledgePayload, channel string,
		) (*types.Knowledge, error)
	}
	// Items/Projects 供 kb_ingest 自动解析「事项 KB → 项目 KB」与通知回落事项负责人；可 nil。
	Items    interfaces.SopItemRepository
	Projects interfaces.SopProjectRepository
	// HTTPClient 可空：默认 30s 超时（单次请求另有节点超时约束）。
	HTTPClient *http.Client
}

// ActionService 实现 engine.ActionExecutor。
type ActionService struct {
	d ActionDeps
}

// NewActionService 构造动作执行服务。
func NewActionService(d ActionDeps) *ActionService { return &ActionService{d: d} }

var _ engine.ActionExecutor = (*ActionService)(nil)

// ExecuteAction 执行一条 action 节点配置。
func (s *ActionService) ExecuteAction(
	ctx context.Context, req engine.ActionRequest,
) (engine.ActionOutcome, error) {
	if req.Node == nil || req.Node.Action == nil {
		return engine.ActionOutcome{}, errors.New("动作节点缺少配置")
	}
	if req.Run == nil {
		return engine.ActionOutcome{}, errors.New("动作节点缺少运行上下文")
	}
	a := req.Node.Action
	var (
		outcome engine.ActionOutcome
		err     error
	)
	switch strings.TrimSpace(a.Type) {
	case types.SopActionTypeHTTPRequest:
		outcome, err = s.execHTTP(ctx, req, a)
	case types.SopActionTypeNotify:
		outcome, err = s.execNotify(ctx, req, a)
	case types.SopActionTypeKBIngest:
		outcome, err = s.execKBIngest(ctx, req, a)
	default:
		return engine.ActionOutcome{}, fmt.Errorf("不支持的动作类型：%s", a.Type)
	}
	if err != nil {
		return outcome, err
	}
	// 条件路由标签：动作成功取 route_on_success，失败取 route_on_failure（空=不分支）。
	if strings.TrimSpace(outcome.Route) == "" {
		if outcome.GateResult == types.SopGatePass || outcome.GateResult == "" {
			outcome.Route = strings.TrimSpace(a.RouteOnSuccess)
		} else {
			outcome.Route = strings.TrimSpace(a.RouteOnFailure)
		}
	}
	if outcome.Evidence != nil && outcome.Route != "" {
		outcome.Evidence.Route = outcome.Route
	}
	return outcome, nil
}

// ---- HTTP 请求 ----

func (s *ActionService) execHTTP(
	ctx context.Context, req engine.ActionRequest, a *types.SopNodeAction,
) (engine.ActionOutcome, error) {
	if a.HTTP == nil {
		return engine.ActionOutcome{}, errors.New("HTTP 动作缺少配置")
	}
	cfg := a.HTTP
	method := strings.ToUpper(strings.TrimSpace(cfg.Method))
	if method == "" {
		method = http.MethodGet
	}
	rawURL := strings.TrimSpace(renderActionTemplate(cfg.URL, req.Run))
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return engine.ActionOutcome{}, fmt.Errorf("HTTP 请求地址不合法（仅支持 http/https）：%s", rawURL)
	}
	body := renderActionTemplate(cfg.Body, req.Run)
	httpReq, err := http.NewRequestWithContext(ctx, method, rawURL, bytes.NewReader([]byte(body)))
	if err != nil {
		return engine.ActionOutcome{}, fmt.Errorf("构造 HTTP 请求失败：%w", err)
	}
	for k, v := range cfg.Headers {
		if strings.TrimSpace(k) == "" {
			continue
		}
		httpReq.Header.Set(k, renderActionTemplate(v, req.Run))
	}
	if body != "" && httpReq.Header.Get("Content-Type") == "" {
		trimmed := strings.TrimSpace(body)
		if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
			httpReq.Header.Set("Content-Type", "application/json")
		} else {
			httpReq.Header.Set("Content-Type", "text/plain; charset=utf-8")
		}
	}
	if err := s.applyHTTPCredential(ctx, req.Run.TenantID, a.CredentialID, httpReq); err != nil {
		return engine.ActionOutcome{}, err
	}

	timeout := time.Duration(cfg.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	if timeout > 5*time.Minute {
		timeout = 5 * time.Minute
	}
	client := s.d.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: timeout}
	} else {
		copied := *client
		if copied.Timeout == 0 || copied.Timeout > timeout {
			copied.Timeout = timeout
		}
		client = &copied
	}

	// 证据摘要里的 URL 去掉查询串，避免把 query 里的 token 写进运行记录。
	summaryURL := *parsed
	summaryURL.RawQuery = ""
	summaryURL.User = nil
	summary := fmt.Sprintf("%s %s", method, summaryURL.String())

	out := engine.ActionOutcome{Evidence: &types.SopNodeEvidence{
		Type: types.SopActionTypeHTTPRequest, Summary: summary, At: time.Now(),
	}}
	resp, err := client.Do(httpReq)
	if err != nil {
		out.Evidence.Status = "failed"
		out.Evidence.Reason = "请求发送失败：" + err.Error()
		out.GateResult = types.SopGateRework
		out.GateReason = "HTTP 请求失败：" + err.Error()
		out.Output = out.GateReason
		return out, nil
	}
	defer resp.Body.Close()
	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	respText := strings.TrimSpace(string(respBytes))
	out.Evidence.ResponseExcerpt = clipActionText(respText, 500)
	out.Evidence.ExternalID = externalIDFromResponse(resp, respBytes)

	ok := httpStatusSuccess(resp.StatusCode, cfg.SuccessStatus)
	out.Evidence.Reason = fmt.Sprintf("HTTP %d", resp.StatusCode)
	if ok {
		out.Evidence.Status = "succeeded"
		out.GateResult = types.SopGatePass
		out.Output = fmt.Sprintf("HTTP %d：%s", resp.StatusCode, clipActionText(respText, 300))
		return out, nil
	}
	out.Evidence.Status = "failed"
	reason := fmt.Sprintf("HTTP %d：%s", resp.StatusCode, clipActionText(respText, 300))
	out.Evidence.Reason = reason
	out.GateResult = types.SopGateRework
	out.GateReason = "HTTP 请求未成功（" + reason + "）"
	out.Output = out.GateReason
	return out, nil
}

func (s *ActionService) applyHTTPCredential(
	ctx context.Context, tenantID uint64, credentialID string, httpReq *http.Request,
) error {
	credentialID = strings.TrimSpace(credentialID)
	if credentialID == "" {
		return nil
	}
	if s.d.Connections == nil {
		return errors.New("连接凭据仓库未就绪")
	}
	cred, err := s.d.Connections.GetByID(ctx, tenantID, credentialID)
	if err != nil || cred == nil || cred.ID == "" {
		return errors.New("连接凭据不存在或无权访问")
	}
	secret := strings.TrimSpace(cred.Secret)
	if secret == "" {
		return fmt.Errorf("连接凭据「%s」未配置密钥", cred.Name)
	}
	switch cred.Kind {
	case types.SopConnCredBearer:
		httpReq.Header.Set("Authorization", "Bearer "+secret)
	case types.SopConnCredAPIKey:
		header := strings.TrimSpace(cred.HeaderName)
		if header == "" {
			header = "X-API-Key"
		}
		httpReq.Header.Set(header, secret)
	case types.SopConnCredBasic:
		token := base64.StdEncoding.EncodeToString([]byte(cred.Username + ":" + secret))
		httpReq.Header.Set("Authorization", "Basic "+token)
	default:
		return fmt.Errorf("不支持的连接凭据类型：%s", cred.Kind)
	}
	return nil
}

func httpStatusSuccess(status int, allowed []int) bool {
	if len(allowed) == 0 {
		return status >= 200 && status < 300
	}
	for _, code := range allowed {
		if code == status {
			return true
		}
	}
	return false
}

// externalIDFromResponse 尽量提取外部单号：优先常见响应头，其次 JSON 的 id/request_id/message_id。
func externalIDFromResponse(resp *http.Response, body []byte) string {
	for _, h := range []string{"X-Request-Id", "Request-Id", "X-Correlation-Id"} {
		if v := strings.TrimSpace(resp.Header.Get(h)); v != "" {
			return clipActionText(v, 100)
		}
	}
	var obj map[string]any
	if json.Unmarshal(body, &obj) == nil {
		for _, key := range []string{"id", "request_id", "requestId", "message_id", "messageId"} {
			if v, ok := obj[key]; ok && v != nil {
				text := strings.TrimSpace(fmt.Sprint(v))
				if text != "" && text != "<nil>" {
					return clipActionText(text, 100)
				}
			}
		}
	}
	return ""
}

// ---- 通知 ----

func (s *ActionService) execNotify(
	ctx context.Context, req engine.ActionRequest, a *types.SopNodeAction,
) (engine.ActionOutcome, error) {
	if a.Notify == nil {
		return engine.ActionOutcome{}, errors.New("通知动作缺少配置")
	}
	cfg := a.Notify
	title := strings.TrimSpace(renderActionTemplate(cfg.Title, req.Run))
	if title == "" {
		return engine.ActionOutcome{}, errors.New("通知标题不能为空")
	}
	body := strings.TrimSpace(renderActionTemplate(cfg.Body, req.Run))
	channel := strings.ToLower(strings.TrimSpace(cfg.Channel))
	if channel == "" {
		channel = "both"
	}
	recipients := make([]string, 0, len(cfg.UserIDs))
	for _, id := range cfg.UserIDs {
		if id = strings.TrimSpace(id); id != "" {
			recipients = append(recipients, id)
		}
	}
	if len(recipients) == 0 {
		// 收敛口径：运行创建者 → 事项定时负责人 → 事项 owner；定时轮次 CreatedBy=system 时
		// 必须回落到事项侧，否则通知会落到不存在的 system 用户上。
		recipient := strings.TrimSpace(req.Run.CreatedBy)
		if recipient == "" || recipient == systemTriggerUser {
			recipient = s.itemOwnerForRun(ctx, req.Run)
		}
		if recipient != "" {
			recipients = append(recipients, recipient)
		}
	}
	if len(recipients) == 0 {
		return engine.ActionOutcome{}, errors.New("通知动作没有收件人：请选择成员或确认运行有创建者")
	}

	out := engine.ActionOutcome{Evidence: &types.SopNodeEvidence{
		Type:    types.SopActionTypeNotify,
		Summary: fmt.Sprintf("通知 %d 位成员：%s", len(recipients), title),
		At:      time.Now(),
	}}
	sent := 0
	for _, userID := range recipients {
		if channel == "inapp" || channel == "both" {
			if s.d.Notify != nil {
				s.d.Notify.Notify(ctx, &types.Notification{
					TenantID: req.Run.TenantID, UserID: userID, Kind: "sop_action",
					Title: title, Body: body, SourceType: "sop_run", SourceID: req.Run.ID,
					Link: "/platform/sop/runs/" + req.Run.ID,
				})
				sent++
			}
		}
		if channel == "im" || channel == "both" {
			if s.d.Push != nil && s.d.Bindings != nil {
				NotifyIM(ctx, s.d.Push, s.d.Bindings, NotifyInput{
					TenantID: req.Run.TenantID, CreatorID: userID, Kind: "sop_action",
					Title: title, Body: body, RefID: req.Run.ID,
				})
				if channel == "im" {
					sent++
				}
			}
		}
	}
	if sent == 0 {
		out.Evidence.Status = "failed"
		out.Evidence.Reason = "通知服务未就绪或没有可发送的渠道"
		out.GateResult = types.SopGateRework
		out.GateReason = out.Evidence.Reason
		out.Output = out.GateReason
		return out, nil
	}
	out.Evidence.Status = "succeeded"
	out.Evidence.Reason = fmt.Sprintf("已通知 %d 位成员", sent)
	out.Evidence.ResponseExcerpt = clipActionText(title+"："+body, 300)
	out.GateResult = types.SopGatePass
	out.Output = fmt.Sprintf("已通知 %d 位成员：%s", sent, title)
	return out, nil
}

// ---- 写入知识库 ----

func (s *ActionService) execKBIngest(
	ctx context.Context, req engine.ActionRequest, a *types.SopNodeAction,
) (engine.ActionOutcome, error) {
	if a.KBIngest == nil {
		return engine.ActionOutcome{}, errors.New("知识库写入动作缺少配置")
	}
	cfg := a.KBIngest
	kbID := strings.TrimSpace(renderActionTemplate(cfg.KBID, req.Run))
	if kbID == "" || strings.EqualFold(kbID, "auto") {
		// 事项流程自动解析绑定知识库；解析失败按动作失败（rework）返回，提示用户去绑定。
		kbID = s.resolveAutoKBID(ctx, req.Run)
		if kbID == "" {
			out := engine.ActionOutcome{Evidence: &types.SopNodeEvidence{
				Type: types.SopActionTypeKBIngest, Summary: "写入知识库", Status: "failed",
				Reason: "未找到可写入的知识库：请先在事项或项目上绑定知识库", At: time.Now(),
			}}
			out.GateResult = types.SopGateRework
			out.GateReason = out.Evidence.Reason
			out.Output = out.GateReason
			return out, nil
		}
	}
	if s.d.Knowledge == nil {
		return engine.ActionOutcome{}, errors.New("知识库服务未就绪")
	}
	title := strings.TrimSpace(renderActionTemplate(cfg.Title, req.Run))
	if title == "" {
		title = "知识库文档"
	}
	content := ""
	if strings.TrimSpace(cfg.Content) != "" {
		content = renderActionTemplate(cfg.Content, req.Run)
	} else if strings.TrimSpace(cfg.File) != "" {
		raw, err := readActionFile(req, cfg.File)
		if err != nil {
			out := engine.ActionOutcome{Evidence: &types.SopNodeEvidence{
				Type: types.SopActionTypeKBIngest, Summary: "写入知识库：" + title,
				Status: "failed", Reason: err.Error(), At: time.Now(),
			}}
			out.GateResult = types.SopGateRework
			out.GateReason = err.Error()
			out.Output = out.GateReason
			return out, nil
		}
		content = string(raw)
	}
	if strings.TrimSpace(content) == "" {
		return engine.ActionOutcome{}, errors.New("知识库写入动作没有可写入的内容：请填写正文或文件")
	}
	kn, err := s.d.Knowledge.CreateKnowledgeFromManual(ctx, kbID, &types.ManualKnowledgePayload{
		Title: title, Content: content, Status: "publish", Channel: "sop",
		FolderPath: ItemArchiveFolder(ctx, s.d.Items, req.Run),
	}, "sop")
	out := engine.ActionOutcome{Evidence: &types.SopNodeEvidence{
		Type: types.SopActionTypeKBIngest, Summary: "写入知识库：" + title, At: time.Now(),
	}}
	if err != nil {
		out.Evidence.Status = "failed"
		out.Evidence.Reason = "写入知识库失败：" + err.Error()
		out.GateResult = types.SopGateRework
		out.GateReason = "写入知识库失败：" + err.Error()
		out.Output = out.GateReason
		return out, nil
	}
	externalID := ""
	if kn != nil {
		externalID = kn.ID
	}
	out.Evidence.Status = "succeeded"
	out.Evidence.Reason = "已写入知识库 " + kbID
	out.Evidence.ExternalID = externalID
	out.Evidence.ResponseExcerpt = clipActionText(content, 300)
	out.GateResult = types.SopGatePass
	out.Output = fmt.Sprintf("已写入知识库「%s」（文档 id：%s）", title, externalID)
	return out, nil
}

// resolveAutoKBID 按「事项绑定 KB → 事项所属项目 KB → 运行所属项目 KB」解析自动归档目标。
func (s *ActionService) resolveAutoKBID(ctx context.Context, run *types.SopRun) string {
	if run == nil {
		return ""
	}
	var item *types.SopItem
	if strings.TrimSpace(run.ItemID) != "" && s.d.Items != nil {
		if it, err := s.d.Items.GetByID(ctx, run.TenantID, run.ItemID); err == nil && it != nil {
			item = it
			if kb := strings.TrimSpace(it.KBID); kb != "" {
				return kb
			}
		}
	}
	if s.d.Projects == nil {
		return ""
	}
	projectID := strings.TrimSpace(run.ProjectID)
	if projectID == "" && item != nil {
		projectID = strings.TrimSpace(item.ProjectID)
	}
	if projectID == "" {
		return ""
	}
	if proj, err := s.d.Projects.GetByID(ctx, run.TenantID, projectID); err == nil && proj != nil {
		return strings.TrimSpace(proj.KBID)
	}
	return ""
}

// itemOwnerForRun 取事项定时负责人（schedule_owner → owner → created_by），用于系统定时轮次的通知回落。
func (s *ActionService) itemOwnerForRun(ctx context.Context, run *types.SopRun) string {
	if run == nil || strings.TrimSpace(run.ItemID) == "" || s.d.Items == nil {
		return ""
	}
	it, err := s.d.Items.GetByID(ctx, run.TenantID, run.ItemID)
	if err != nil || it == nil {
		return ""
	}
	return firstNonEmptyStr(strings.TrimSpace(it.ScheduleOwner), strings.TrimSpace(it.Owner), strings.TrimSpace(it.CreatedBy))
}

// readActionFile 按「工作区相对路径 → inputs/<上游节点id>/<文件名>（上游物化产物）」读文件。
func readActionFile(req engine.ActionRequest, raw string) ([]byte, error) {
	name := strings.TrimSpace(renderActionTemplate(raw, req.Run))
	if name == "" {
		return nil, errors.New("要写入的文件名为空")
	}
	ws := &engine.Workspace{Root: req.WorkspaceRoot}
	if full, err := engine.SafeWorkspacePath(ws, name); err == nil {
		if data, rerr := os.ReadFile(full); rerr == nil {
			return data, nil
		}
	}
	base := filepath.Base(name)
	absRoot, err := filepath.Abs(req.WorkspaceRoot)
	if err != nil {
		return nil, fmt.Errorf("找不到要写入知识库的文件：%s", name)
	}
	// 上游产物按「每个上游节点一个子目录」物化：inputs/<upstream>/<文件名>。
	if strings.TrimSpace(req.InputsDir) != "" {
		matches, _ := filepath.Glob(filepath.Join(req.InputsDir, "*", base))
		for _, candidate := range matches {
			abs, aerr := filepath.Abs(candidate)
			if aerr != nil || !strings.HasPrefix(abs+string(filepath.Separator), absRoot+string(filepath.Separator)) {
				continue
			}
			if data, rerr := os.ReadFile(abs); rerr == nil {
				return data, nil
			}
		}
	}
	return nil, fmt.Errorf("找不到要写入知识库的文件：%s（可填工作区相对路径，或直接填上游产物文件名）", name)
}

// ---- 模板变量 ----

var actionTemplateRe = regexp.MustCompile(`\{\{\s*([A-Za-z0-9_.]+)\s*\}\}`)

// renderActionTemplate 把 {{input.key}} / {{run.id}} / {{run.trigger_kind}} / {{node.id}} 替换为值。
// 未知占位符保持原样，便于用户在运行记录里看出哪里没配上。
func renderActionTemplate(text string, run *types.SopRun) string {
	if !strings.Contains(text, "{{") || run == nil {
		return text
	}
	return actionTemplateRe.ReplaceAllStringFunc(text, func(match string) string {
		sub := actionTemplateRe.FindStringSubmatch(match)
		if len(sub) < 2 {
			return match
		}
		token := strings.TrimSpace(sub[1])
		switch {
		case strings.HasPrefix(token, "input."):
			key := strings.TrimPrefix(token, "input.")
			if v, ok := run.Input[key]; ok && v != nil {
				return formatActionValue(v)
			}
			return ""
		case token == "run.id":
			return run.ID
		case token == "run.trigger_kind":
			return run.TriggerKind
		default:
			return match
		}
	})
}

func formatActionValue(v any) string {
	switch val := v.(type) {
	case string:
		return val
	case float64:
		return strconv.FormatFloat(val, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(val)
	default:
		if raw, err := json.Marshal(val); err == nil {
			return string(raw)
		}
		return fmt.Sprint(val)
	}
}

// clipActionText 按 rune 截断文本，避免把超长响应/正文灌进运行记录。
func clipActionText(s string, max int) string {
	s = strings.TrimSpace(s)
	if max <= 0 || utf8.RuneCountInString(s) <= max {
		return s
	}
	rs := []rune(s)
	return string(rs[:max]) + "…"
}
