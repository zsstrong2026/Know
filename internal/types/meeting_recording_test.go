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

func TestMeetingRecordingHasTranscriptEmptyArrayAndNull(t *testing.T) {
	// 空数组、null、纯空白都不算有转写：否则会为空内容白跑一次「只重跑摘要」。
	for _, raw := range []string{`[]`, `null`, ``, `   `, "\n\t "} {
		r := baseMeeting()
		r.Segments = JSON(raw)
		if r.HasTranscript() {
			t.Fatalf("segments %q must not count as transcript", raw)
		}
	}
	r := baseMeeting()
	r.Segments = nil
	if r.HasTranscript() {
		t.Fatal("nil segments must not count as transcript")
	}
	r.Segments = JSON(`not json`)
	if r.HasTranscript() {
		t.Fatal("invalid segments must not count as transcript")
	}
}

func TestMeetingRecordingNilReceiverGuards(t *testing.T) {
	var r *MeetingRecording
	if r.IsTerminal() {
		t.Fatal("nil receiver is not terminal")
	}
	if r.HasTranscript() {
		t.Fatal("nil receiver has no transcript")
	}
}
