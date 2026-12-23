package compile

import (
	"strings"
	"unicode"
)

// NormalizeCompileName 做稳定键归一化：全角转半角、去首尾空白、合并空白、转小写。
func NormalizeCompileName(name string) string {
	var b strings.Builder
	b.Grow(len(name))
	for _, r := range name {
		switch {
		case r == '\u3000':
			b.WriteRune(' ')
		case r >= '\uFF01' && r <= '\uFF5E':
			b.WriteRune(r - 0xFEE0)
		default:
			b.WriteRune(r)
		}
	}
	fields := strings.Fields(b.String())
	return strings.ToLower(strings.Join(fields, " "))
}

// CompileEntityStableKey 生成实体稳定键：类型 + 规范化名称。
func CompileEntityStableKey(entityType, name string) string {
	return strings.TrimSpace(entityType) + ":" + NormalizeCompileName(name)
}

// CompileRelationStableKey 生成关系稳定键：关系类型 + 源 / 目标稳定键。
func CompileRelationStableKey(relationType, sourceKey, targetKey string) string {
	return strings.TrimSpace(relationType) + "|" + sourceKey + "->" + targetKey
}

// NormalizeCompileAliases 归一化别名并去重（排除与主名称相同的项）。
func NormalizeCompileAliases(name string, aliases []string) []string {
	seen := map[string]struct{}{}
	main := NormalizeCompileName(name)
	if main != "" {
		seen[main] = struct{}{}
	}
	out := make([]string, 0, len(aliases))
	for _, alias := range aliases {
		alias = strings.TrimSpace(alias)
		if alias == "" {
			continue
		}
		key := NormalizeCompileName(alias)
		if key == "" {
			continue
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, alias)
	}
	return out
}

// IsValidCompileAttributeType 校验属性类型。
func IsValidCompileAttributeType(t string) bool {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case "string", "number", "integer", "boolean", "enum", "date":
		return true
	default:
		return false
	}
}

// NormalizeEvidenceText 仅保留字母、数字与 CJK 字符，用于证据表面匹配。
func NormalizeEvidenceText(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// isBlankRune 用于清理不可见字符（保留给后续扩展）。
func isBlankRune(r rune) bool { return unicode.IsSpace(r) }
