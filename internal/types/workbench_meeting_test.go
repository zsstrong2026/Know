package types

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWorkbenchItemMeetingKindIsValid(t *testing.T) {
	it := &WorkbenchItem{Kind: WorkbenchKindMeeting, Title: "周会",
		SnapshotVersion: WorkbenchSnapshotVersionInitial, EditorSchemaVersion: 1,
		Visibility: WorkbenchVisibilityPrivate}
	require.NoError(t, it.Validate(), "meeting kind should be valid")
	require.True(t, it.IsMeeting(), "IsMeeting should be true")
}

func TestMeetingItemCannotCarryJournalDate(t *testing.T) {
	it := &WorkbenchItem{Kind: WorkbenchKindMeeting, Title: "周会",
		SnapshotVersion: WorkbenchSnapshotVersionInitial, EditorSchemaVersion: 1,
		Visibility: WorkbenchVisibilityPrivate}
	it.JournalDate = DateOnly{Valid: true, Date: "2026-11-27"}
	// 断言具体哨兵而非「有错就行」：否则 kind 白名单的失败也会让测试通过。
	require.ErrorIs(t, it.Validate(), ErrWorkbenchInvalidJournalDate,
		"meeting must not join journals")
}

// DefaultModeForKind 对 meeting 必须兜底成 page：会议没有 edgeless 形态，
// 否则老数据（current_mode IS NULL）会被当成画布打开。
func TestDefaultModeForMeetingIsPage(t *testing.T) {
	require.Equal(t, WorkbenchModePage, DefaultModeForKind(WorkbenchKindMeeting))
}
