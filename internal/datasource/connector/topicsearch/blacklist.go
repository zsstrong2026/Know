package topicsearch

import (
	"context"
	"regexp"
	"strings"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
)

// filterBlacklist 按配置的黑名单规则剔除搜索结果。
func filterBlacklist(results []*types.WebSearchResult, blacklist []string) []*types.WebSearchResult {
	if len(blacklist) == 0 || len(results) == 0 {
		return results
	}
	out := make([]*types.WebSearchResult, 0, len(results))
	for _, result := range results {
		if result == nil || isBlacklisted(result.URL, blacklist) {
			continue
		}
		out = append(out, result)
	}
	return out
}

func isBlacklisted(url string, rules []string) bool {
	for _, rule := range rules {
		if matchesBlacklistRule(url, rule) {
			return true
		}
	}
	return false
}

// matchesBlacklistRule 支持两种写法：/regex/ 正则，以及 *://*.example.com/* 通配。
func matchesBlacklistRule(url, rule string) bool {
	if strings.HasPrefix(rule, "/") && strings.HasSuffix(rule, "/") {
		pattern := rule[1 : len(rule)-1]
		matched, err := regexp.MatchString(pattern, url)
		if err != nil {
			logger.Warnf(context.Background(), "Invalid regex pattern in blacklist: %s, error: %v", rule, err)
			return false
		}
		return matched
	}

	pattern := "^" + strings.ReplaceAll(rule, "*", ".*") + "$"
	matched, err := regexp.MatchString(pattern, url)
	if err != nil {
		logger.Warnf(context.Background(), "Invalid pattern in blacklist: %s, error: %v", rule, err)
		return false
	}
	return matched
}
