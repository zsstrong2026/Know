package cli

import (
	"testing"

	"github.com/Tencent/WeKnora/internal/application/service/sop/executor"
	"github.com/stretchr/testify/require"
)

func TestAppendSkillFiles(t *testing.T) {
	out := appendSkillFiles("你是工程师", []executor.StagedSkill{{
		Name: "pdf-tools",
		File: "/ws/.sop/skills/pdf-tools/SKILL.md",
	}})
	require.Contains(t, out, "你是工程师")
	require.Contains(t, out, "## 技能文件位置")
	require.Contains(t, out, "pdf-tools")
	require.Contains(t, out, "/ws/.sop/skills/pdf-tools/SKILL.md")
}
