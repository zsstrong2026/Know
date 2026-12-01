package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// 模型常把产物清单里的 out/<node>/ 前缀照搬进沙箱输出目录，回收时要剥掉这一层。
func TestTrimExtraNodeDir(t *testing.T) {
	require.Equal(t, "a.md", trimExtraNodeDir("market_research/a.md", "out/market_research"))
	require.Equal(t, "sub/a.md", trimExtraNodeDir("market_research/sub/a.md", "out/market_research"))
	require.Equal(t, "a.md", trimExtraNodeDir("a.md", "out/market_research"))
	require.Equal(t, "other/a.md", trimExtraNodeDir("other/a.md", "out/market_research"))
	require.Equal(t, "a.md", trimExtraNodeDir("a.md", ""), "没有相对前缀时保持原样")
}
