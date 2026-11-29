package types

import "testing"

func TestSessionListSourceRequiresAdmin(t *testing.T) {
	tests := []struct {
		source string
		want   bool
	}{
		{"", false},
		{"web", false},
		{"WEB", false},
		{"api", true},
		{"embed", true},
		{"embed:ch-1", true},
		{"feishu", true},
		{"qqbot", true},
	}
	for _, tt := range tests {
		if got := SessionListSourceRequiresAdmin(tt.source); got != tt.want {
			t.Fatalf("SessionListSourceRequiresAdmin(%q) = %v, want %v", tt.source, got, tt.want)
		}
	}
}

func TestSessionRequiresAdminConsoleRead(t *testing.T) {
	api := &Session{UserID: SessionOwnerAPITenantKeyPrefix + "1:10"}
	if !SessionRequiresAdminConsoleRead(api, "") {
		t.Fatal("API-key session should require admin")
	}
	apiExternalUser := &Session{UserID: SessionOwnerAPIExternalUserPrefix + "1:alice"}
	if !SessionRequiresAdminConsoleRead(apiExternalUser, "") {
		t.Fatal("external-user API session should require admin")
	}

	embed := &Session{Description: EmbedSessionMarkerPrefix + "ch-1"}
	if !SessionRequiresAdminConsoleRead(embed, "") {
		t.Fatal("embed description should require admin")
	}

	embedOwner := &Session{UserID: PrincipalEmbedSession + ":1:ch-1:sess-1"}
	if !SessionRequiresAdminConsoleRead(embedOwner, "") {
		t.Fatal("embed owner id should require admin")
	}

	im := &Session{Title: "hello"}
	if !SessionRequiresAdminConsoleRead(im, "feishu") {
		t.Fatal("IM-mapped session should require admin")
	}

	maintenance := &Session{Description: SkillMaintenanceSessionMarker + "install"}
	if !SessionRequiresAdminConsoleRead(maintenance, "") {
		t.Fatal("maintenance session should require admin")
	}

	// 回音壁成文后台会话：与会议产物会话同口径，普通用户不可从控制台打开
	echo := &Session{Description: MeetingEchoSessionMarker + "rec-1"}
	if !SessionRequiresAdminConsoleRead(echo, "") {
		t.Fatal("echo wall session should require admin")
	}

	web := &Session{UserID: "alice", Title: "my chat"}
	if SessionRequiresAdminConsoleRead(web, "") {
		t.Fatal("personal web session should not require admin")
	}
}

func TestSanitizeClientSessionDescription(t *testing.T) {
	planted := SkillMaintenanceSessionMarker + "install"
	if got := SanitizeClientSessionDescription(planted, ""); got != "" {
		t.Fatalf("planted marker on create = %q, want empty", got)
	}
	if got := SanitizeClientSessionDescription(planted, "ordinary"); got != "" {
		t.Fatalf("planted marker on update = %q, want empty", got)
	}
	if got := SanitizeClientSessionDescription("hello", "ordinary"); got != "hello" {
		t.Fatalf("ordinary update = %q, want hello", got)
	}
	if got := SanitizeClientSessionDescription("unhide", planted); got != planted {
		t.Fatalf("maintenance row must keep its marker, got %q", got)
	}

	// 会议产物后台会话标记同样属保留前缀：客户端不可写入，已在库的行不可被 PUT 解除隐藏
	artifactPlanted := MeetingArtifactSessionMarker + "room-1"
	if got := SanitizeClientSessionDescription(artifactPlanted, ""); got != "" {
		t.Fatalf("planted artifact marker on create = %q, want empty", got)
	}
	if got := SanitizeClientSessionDescription(artifactPlanted, "ordinary"); got != "" {
		t.Fatalf("planted artifact marker on update = %q, want empty", got)
	}
	if got := SanitizeClientSessionDescription("unhide", artifactPlanted); got != artifactPlanted {
		t.Fatalf("artifact row must keep its marker, got %q", got)
	}

	// 回音壁后台会话标记同样是保留前缀。
	echoPlanted := MeetingEchoSessionMarker + "rec-1"
	if got := SanitizeClientSessionDescription(echoPlanted, ""); got != "" {
		t.Fatalf("planted echo marker on create = %q, want empty", got)
	}
	if got := SanitizeClientSessionDescription(echoPlanted, "ordinary"); got != "" {
		t.Fatalf("planted echo marker on update = %q, want empty", got)
	}
	if got := SanitizeClientSessionDescription("unhide", echoPlanted); got != echoPlanted {
		t.Fatalf("echo row must keep its marker, got %q", got)
	}
}
