package profile

import "github.com/Tencent/WeKnora/internal/types"

// planItem 是一次刷新里「待重算」的单个 facet 及其证据。
type planItem struct {
	spec types.ProfileFacetSpec
	ev   []types.ProfileEvidence
	fp   string
}
