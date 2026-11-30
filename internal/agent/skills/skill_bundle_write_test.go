package skills

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// bundleZip 构造一个最小技能包（根目录可带一层名字）。
func bundleZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, content := range files {
		f, err := w.Create(name)
		require.NoError(t, err)
		_, err = f.Write([]byte(content))
		require.NoError(t, err)
	}
	require.NoError(t, w.Close())
	return buf.Bytes()
}

func TestWriteBundleToExtractsSkillDir(t *testing.T) {
	dst := t.TempDir()
	archive := bundleZip(t, map[string]string{
		"my-skill/SKILL.md":        "# my-skill",
		"my-skill/scripts/run.sh":  "echo hi",
		"my-skill/templates/a.txt": "x",
	})
	n, err := WriteBundleTo(archive, dst)
	require.NoError(t, err)
	require.Equal(t, 3, n)

	got, err := os.ReadFile(filepath.Join(dst, "SKILL.md"))
	require.NoError(t, err)
	require.Equal(t, "# my-skill", string(got))

	script, err := os.ReadFile(filepath.Join(dst, "scripts", "run.sh"))
	require.NoError(t, err)
	require.Equal(t, "echo hi", string(script))
}

// 路径越界必须在解压阶段被拒绝，不能在磁盘上留下工作区外的文件。
func TestWriteBundleToRejectsEscape(t *testing.T) {
	dst := t.TempDir()
	archive := bundleZip(t, map[string]string{
		"SKILL.md":      "# s",
		"../escape.txt": "no",
	})
	_, err := WriteBundleTo(archive, dst)
	require.Error(t, err)
}
