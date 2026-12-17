package service

import (
	"context"
	"encoding/json"
	"sort"
	"strings"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
)

// MeetingProfileFact 是会议发言上下文可用的单条用户画像（扁平化后的可读文本）。
type MeetingProfileFact struct {
	Domain      string
	Name        string
	Value       string
	Unconfirmed bool
}

// MeetingProfileReader 是会议引擎读取用户画像的窄契约（真实实现由容器侧适配 profile.Service）。
type MeetingProfileReader interface {
	ReadProfileFacts(ctx context.Context, tenantID uint64, ownerID string) ([]MeetingProfileFact, error)
}

// 画像段的预算：会议发言要求短句，画像只做背景提示，避免挤占会议上下文。
const (
	meetingProfileFactMax       = 12
	meetingProfileValueMaxRunes = 120
)

// meetingProfileDomains 固定画像段的展示顺序与中文标题，与画像目录保持一致。
var meetingProfileDomains = []struct {
	Domain string
	Title  string
}{
	{types.ProfileDomainPerson, "人"},
	{types.ProfileDomainWork, "事"},
	{types.ProfileDomainResource, "物"},
}

// SetProfileReader 注入画像读取器；nil 时不注入画像（功能降级不阻断讨论）。
func (e *meetingEngine) SetProfileReader(r MeetingProfileReader) { e.profileReader = r }

// meetingProfileContext 把当前发言用户的画像渲染为会议上下文片段。
// 身份一律取自 ctx：未登录/合成用户/无画像/读取失败时返回空串，不阻断会议。
func (e *meetingEngine) meetingProfileContext(ctx context.Context) string {
	if e.profileReader == nil {
		return ""
	}
	caller := types.CallerFromContext(ctx)
	if caller.TenantID == 0 || strings.TrimSpace(caller.UserID) == "" || types.IsSyntheticUserID(caller.UserID) {
		return ""
	}
	facts, err := e.profileReader.ReadProfileFacts(ctx, caller.TenantID, caller.UserID)
	if err != nil {
		logger.Warnf(ctx, "meeting profile load failed: %v", err)
		return ""
	}
	block := renderMeetingProfileBlock(facts)
	if block == "" {
		return ""
	}
	return block + "\n"
}

// renderMeetingProfileBlock 渲染画像块：已确认条目优先占预算，限制总条数与单条长度。
func renderMeetingProfileBlock(facts []MeetingProfileFact) string {
	if len(facts) == 0 {
		return ""
	}
	ordered := make([]MeetingProfileFact, 0, len(facts))
	for _, f := range facts {
		if !f.Unconfirmed {
			ordered = append(ordered, f)
		}
	}
	for _, f := range facts {
		if f.Unconfirmed {
			ordered = append(ordered, f)
		}
	}
	lines := make(map[string][]string, len(meetingProfileDomains))
	total := 0
	for _, f := range ordered {
		if total >= meetingProfileFactMax {
			break
		}
		name := strings.TrimSpace(f.Name)
		value := clipMeetingProfileValue(readableMeetingProfileValue(f.Value), meetingProfileValueMaxRunes)
		if name == "" || value == "" {
			continue
		}
		for _, d := range meetingProfileDomains {
			if d.Domain != f.Domain {
				continue
			}
			line := "- " + name + "：" + value
			if f.Unconfirmed {
				line += "（待确认）"
			}
			lines[d.Domain] = append(lines[d.Domain], line)
			total++
			break
		}
	}
	if total == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("【用户画像】以下是该用户过往信息归纳的画像，仅用于理解其角色、偏好与约束，让发言更贴合实际；" +
		"不要逐条复述画像内容，也不要当作绝对事实：")
	for _, d := range meetingProfileDomains {
		if len(lines[d.Domain]) == 0 {
			continue
		}
		b.WriteString("\n【" + d.Title + "】\n" + strings.Join(lines[d.Domain], "\n"))
	}
	return b.String()
}

// readableMeetingProfileValue 把 facet 的 JSON 取值转成可读文本：去引号、列表顿号连接、结构体展开。
func readableMeetingProfileValue(raw string) string {
	var value any
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		return strings.TrimSpace(raw)
	}
	return strings.TrimSpace(flattenMeetingProfileValue(value))
}

func flattenMeetingProfileValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case []any:
		parts := make([]string, 0, len(typed))
		for _, item := range typed {
			if text := flattenMeetingProfileValue(item); text != "" {
				parts = append(parts, text)
			}
		}
		return strings.Join(parts, "、")
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, key := range keys {
			if text := flattenMeetingProfileValue(typed[key]); text != "" {
				parts = append(parts, key+"="+text)
			}
		}
		return strings.Join(parts, "；")
	default:
		return ""
	}
}

// clipMeetingProfileValue 按字符数截断（中文按 rune 计），超长追加省略号。
func clipMeetingProfileValue(s string, max int) string {
	if max <= 0 {
		return s
	}
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}
