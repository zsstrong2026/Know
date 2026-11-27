package types

import "testing"

func TestWorkbenchItemMeetingKindIsValid(t *testing.T) {
	it := &WorkbenchItem{Kind: WorkbenchKindMeeting, Title: "周会",
		SnapshotVersion: WorkbenchSnapshotVersionInitial, EditorSchemaVersion: 1,
		Visibility: WorkbenchVisibilityPrivate}
	if err := it.Validate(); err != nil {
		t.Fatalf("meeting kind should be valid: %v", err)
	}
	if !it.IsMeeting() {
		t.Fatal("IsMeeting should be true")
	}
}

func TestMeetingItemCannotCarryJournalDate(t *testing.T) {
	it := &WorkbenchItem{Kind: WorkbenchKindMeeting, Title: "周会",
		SnapshotVersion: WorkbenchSnapshotVersionInitial, EditorSchemaVersion: 1,
		Visibility: WorkbenchVisibilityPrivate}
	it.JournalDate = DateOnly{Valid: true, Date: "2026-11-27"}
	if err := it.Validate(); err == nil {
		t.Fatal("meeting must not join journals")
	}
}
