package tools

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
)

type fakeLookup struct {
	domain string
	calls  int
}

func (f *fakeLookup) Lookup(_ context.Context, _ uint64, _, domain, _ string) (*ProfileLookupResult, error) {
	f.calls++
	f.domain = domain
	return &ProfileLookupResult{Domains: []ProfileDomain{
		{Domain: "person", Items: []ProfileEntry{{Key: "trait.communication", Name: "沟通偏好", Value: "结论先行"}}},
	}}, nil
}

func callerCtx() context.Context {
	return types.WithCaller(context.Background(), types.Caller{TenantID: 1, UserID: "u1"})
}

func TestProfileLookupToolFiltersByDomain(t *testing.T) {
	f := &fakeLookup{}
	tool := NewProfileLookupTool(f)
	args, _ := json.Marshal(ProfileLookupInput{Domain: "person", Query: ""})
	res, err := tool.Execute(callerCtx(), args)
	if err != nil || !res.Success {
		t.Fatalf("execute failed: %v res=%+v", err, res)
	}
	if f.domain != "person" {
		t.Fatalf("domain must pass through, got %q", f.domain)
	}
}

func TestProfileLookupToolAllMapsToEmpty(t *testing.T) {
	f := &fakeLookup{}
	tool := NewProfileLookupTool(f)
	args, _ := json.Marshal(ProfileLookupInput{Domain: "all"})
	_, _ = tool.Execute(callerCtx(), args)
	if f.domain != "" {
		t.Fatalf("domain=all must map to empty, got %q", f.domain)
	}
}

func TestProfileLookupToolRejectsSyntheticUser(t *testing.T) {
	f := &fakeLookup{}
	tool := NewProfileLookupTool(f)
	ctx := types.WithCaller(context.Background(), types.Caller{TenantID: 1, UserID: "system-1"})
	res, err := tool.Execute(ctx, json.RawMessage(`{}`))
	if err != nil || res.Success {
		t.Fatalf("synthetic user must be rejected: %+v", res)
	}
}

func TestProfileLookupToolNilSource(t *testing.T) {
	tool := NewProfileLookupTool(nil)
	res, _ := tool.Execute(callerCtx(), json.RawMessage(`{}`))
	if res.Success {
		t.Fatal("nil source must fail gracefully")
	}
}
