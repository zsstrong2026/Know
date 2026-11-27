package types

import (
	"testing"
	"time"
)

func baseMeeting() *MeetingRecording {
	now := time.Now().UTC()
	return &MeetingRecording{
		ID: "r1", TenantID: 1, OwnerID: "u1", ItemID: "i1",
		Source: MeetingSourceUpload, Status: MeetingStatusQueued,
		CreatedAt: now, UpdatedAt: now,
	}
}

func TestMeetingRecordingValidateRejectsUnknownStatus(t *testing.T) {
	r := baseMeeting()
	r.Status = "weird"
	if err := r.Validate(); err == nil {
		t.Fatal("expected error for unknown status")
	}
}

func TestMeetingRecordingValidateRejectsUnknownSource(t *testing.T) {
	r := baseMeeting()
	r.Source = "tape"
	if err := r.Validate(); err == nil {
		t.Fatal("expected error for unknown source")
	}
}

func TestMeetingRecordingValidateAcceptsPartial(t *testing.T) {
	r := baseMeeting()
	r.Status = MeetingStatusPartial
	if err := r.Validate(); err != nil {
		t.Fatalf("partial is a valid terminal status: %v", err)
	}
	if !r.IsTerminal() {
		t.Fatal("partial must be terminal")
	}
}

func TestMeetingRecordingRequiresItemID(t *testing.T) {
	r := baseMeeting()
	r.ItemID = ""
	if err := r.Validate(); err == nil {
		t.Fatal("expected error when item_id is empty")
	}
}

func TestMeetingRecordingHasTranscript(t *testing.T) {
	r := baseMeeting()
	if r.HasTranscript() {
		t.Fatal("empty segments must not count as transcript")
	}
	r.Segments = JSON(`[{"startMs":0,"endMs":1000,"text":"好","speaker":"spk0"}]`)
	if !r.HasTranscript() {
		t.Fatal("non-empty segments must count as transcript")
	}
}
