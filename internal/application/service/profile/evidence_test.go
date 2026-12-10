package profile

import (
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

func TestEvidenceFingerprintStableRegardlessOfOrder(t *testing.T) {
	a := []types.ProfileEvidence{{Type: "memory", ID: "m2"}, {Type: "memory", ID: "m1"}}
	b := []types.ProfileEvidence{{Type: "memory", ID: "m1"}, {Type: "memory", ID: "m2"}}
	if evidenceFingerprint(a) != evidenceFingerprint(b) {
		t.Fatal("fingerprint must be order-insensitive")
	}
	c := append(append([]types.ProfileEvidence(nil), a...), types.ProfileEvidence{Type: "behavior", ID: "m3"})
	if evidenceFingerprint(a) == evidenceFingerprint(c) {
		t.Fatal("adding evidence must change fingerprint")
	}
}

func TestEvidenceFingerprintIgnoresEvidenceBeyondWindow(t *testing.T) {
	base := make([]types.ProfileEvidence, 0, ProfileEvidenceMax)
	for i := 0; i < ProfileEvidenceMax; i++ {
		base = append(base, types.ProfileEvidence{
			Type: "memory", ID: string(rune('a' + i)),
			At: time.Date(2026, 1, 1, 0, i, 0, 0, time.UTC),
		})
	}
	// 追加两条更旧的证据：截窗后集合不变 → 指纹不变。
	older := append(append([]types.ProfileEvidence(nil), base...),
		types.ProfileEvidence{Type: "memory", ID: "zzz1", At: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)},
		types.ProfileEvidence{Type: "memory", ID: "zzz2", At: time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC)})
	if evidenceFingerprint(base) != evidenceFingerprint(older) {
		t.Fatal("evidence outside the retention window must not change the fingerprint")
	}
}

func TestEvidenceFingerprintChangesWithinWindow(t *testing.T) {
	base := make([]types.ProfileEvidence, 0, ProfileEvidenceMax)
	for i := 0; i < ProfileEvidenceMax; i++ {
		base = append(base, types.ProfileEvidence{
			Type: "memory", ID: string(rune('a' + i)),
			At: time.Date(2026, 1, 1, 0, i, 0, 0, time.UTC),
		})
	}
	// 一条更新的证据挤进窗口，最旧的一条被挤出 → 指纹必须变化。
	newer := append(append([]types.ProfileEvidence(nil), base...),
		types.ProfileEvidence{Type: "memory", ID: "newest", At: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)})
	if evidenceFingerprint(base) == evidenceFingerprint(newer) {
		t.Fatal("newer evidence entering the window must change the fingerprint")
	}
}

func TestValidateEvidenceIDsRejectsForeignID(t *testing.T) {
	provided := []types.ProfileEvidence{{Type: "memory", ID: "m1"}, {Type: "memory", ID: "m2"}}
	ids, ok := validateEvidenceIDs([]string{"m1", "m1"}, provided)
	if !ok || len(ids) != 1 || ids[0] != "m1" {
		t.Fatalf("known id must pass and dedupe, got %v ok=%v", ids, ok)
	}
	if _, ok := validateEvidenceIDs([]string{"m1", "ghost"}, provided); ok {
		t.Fatal("any foreign id must invalidate the whole entry")
	}
}

func TestFilterEvidenceByIDsKeepsProvidedOrder(t *testing.T) {
	provided := []types.ProfileEvidence{
		{Type: "memory", ID: "a"}, {Type: "memory", ID: "b"}, {Type: "memory", ID: "c"},
	}
	got := filterEvidenceByIDs(provided, []string{"c", "a"})
	if len(got) != 2 || got[0].ID != "a" || got[1].ID != "c" {
		t.Fatalf("unexpected filtered order: %+v", got)
	}
}

func TestTrimEvidenceKeepsNewest(t *testing.T) {
	ev := make([]types.ProfileEvidence, 0, ProfileEvidenceMax+2)
	for i := 0; i < ProfileEvidenceMax+2; i++ {
		ev = append(ev, types.ProfileEvidence{
			Type: "memory", ID: string(rune('a' + i)),
			At: time.Date(2026, 1, 1, 0, i, 0, 0, time.UTC),
		})
	}
	trimmed := trimEvidence(ev)
	if len(trimmed) != ProfileEvidenceMax {
		t.Fatalf("want %d, got %d", ProfileEvidenceMax, len(trimmed))
	}
	// 最新一条（i 最大）必须在内。
	found := false
	for _, e := range trimmed {
		if e.ID == string(rune('a'+ProfileEvidenceMax+1)) {
			found = true
		}
	}
	if !found {
		t.Fatal("newest evidence must survive trimming")
	}
}
