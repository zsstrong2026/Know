package asrsupervisor

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/moby/moby/client"
)

// fakeDocker 是一个最小的 Docker Engine API 桩：只实现安装链路真正会打到的那几条，
// 用来在 CI / 无 daemon 的机器上覆盖「容器不存在 → 拉镜像 → 建卷 → 建容器 → 启动」。
type fakeDocker struct {
	mu sync.Mutex

	// containerExists 控制容器 inspect 是否命中；created 记录创建请求体。
	containerExists bool
	created         []byte
	createdName     string
	envOfCreated    []string
	started         []string
	pulled          bool
	network         string
	volumes         []string
	// 停止链路记录：重启策略改成了什么、停了哪个容器。
	updatedPolicies []string
	stopped         []string
}

func (f *fakeDocker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	path := r.URL.Path
	if i := strings.Index(path, "/v1."); i == 0 {
		if next := strings.Index(path[1:], "/"); next >= 0 {
			path = path[next+1:]
		}
	}

	switch {
	// 镜像 inspect：默认 404，让 ensureImage 真的去拉。
	case strings.HasPrefix(path, "/images/") && strings.HasSuffix(path, "/json"):
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"no such image"}`))
		return

	// 镜像拉取：返回一段 JSON 流并正常结束，client.Wait 视为成功。
	case path == "/images/create":
		f.pulled = true
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"Downloaded newer image"}` + "\n"))
		return

	// 卷列表：返回空，让 ensureModelsVolume 走「新建」分支。
	case path == "/volumes":
		_ = json.NewEncoder(w).Encode(map[string]any{"Volumes": []any{}})
		return

	// 卷创建
	case path == "/volumes/create":
		var req struct{ Name string }
		_ = json.NewDecoder(r.Body).Decode(&req)
		_ = json.NewEncoder(w).Encode(map[string]any{"Name": req.Name})
		return

	// 自身容器 inspect：提供网络与 compose 项目标签。
	case strings.HasPrefix(path, "/containers/") && strings.HasSuffix(path, "/json"):
		name := strings.TrimSuffix(strings.TrimPrefix(path, "/containers/"), "/json")
		switch {
		case name == "asr-app-host":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Id": "app-id",
				"Config": map[string]any{
					"Labels": map[string]string{"com.docker.compose.project": "know"},
				},
				"NetworkSettings": map[string]any{
					"Networks": map[string]any{"know_WeKnora-network": map[string]any{}},
				},
			})
		case name == DefaultContainer && f.containerExists:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Id":    "asr-id",
				"State": map[string]any{"Running": false, "Status": "exited"},
			})
		default:
			// 其它一律 404：容器不存在 / 镜像不存在都靠这个分支。
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"not found"}`))
		}
		return

	// 容器创建：记录名字、环境变量与网络，返回 ID。
	case path == "/containers/create":
		raw, _ := io.ReadAll(r.Body)
		f.created = raw
		f.createdName = r.URL.Query().Get("name")
		var req struct {
			// Config 是内嵌结构，Env 在请求体顶层，不是嵌套的 Config 对象。
			Env        []string
			HostConfig struct{ NetworkMode string }
		}
		_ = json.Unmarshal(raw, &req)
		f.envOfCreated = req.Env
		f.network = req.HostConfig.NetworkMode
		_ = json.NewEncoder(w).Encode(map[string]any{"Id": "new-asr-id"})
		return

	case strings.HasPrefix(path, "/containers/") && strings.HasSuffix(path, "/start"):
		f.started = append(f.started, strings.TrimSuffix(strings.TrimPrefix(path, "/containers/"), "/start"))
		w.WriteHeader(http.StatusNoContent)
		return

	// 停止链路：/update 改重启策略，/stop 停容器。
	case strings.HasPrefix(path, "/containers/") && strings.HasSuffix(path, "/update"):
		var req struct {
			RestartPolicy struct{ Name string }
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		f.updatedPolicies = append(f.updatedPolicies, req.RestartPolicy.Name)
		_ = json.NewEncoder(w).Encode(map[string]any{"Warnings": []string{}})
		return

	case strings.HasPrefix(path, "/containers/") && strings.HasSuffix(path, "/stop"):
		f.stopped = append(f.stopped, strings.TrimSuffix(strings.TrimPrefix(path, "/containers/"), "/stop"))
		w.WriteHeader(http.StatusNoContent)
		return

	case strings.HasPrefix(path, "/containers/") && strings.HasSuffix(path, "/unpause"):
		w.WriteHeader(http.StatusNoContent)
		return
	}

	// 其余端点（/version、/_ping 等）给一个能解析的 JSON 即可。
	_ = json.NewEncoder(w).Encode(map[string]any{})
}

func newFakeSupervisor(t *testing.T, fake *fakeDocker) *Supervisor {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	api, err := client.New(client.WithHost(server.URL), client.WithAPIVersionNegotiation())
	if err != nil {
		t.Fatalf("client: %v", err)
	}
	return &Supervisor{api: api, container: DefaultContainer}
}

// 关键路径：容器不存在时，必须依次拉镜像、建容器、启动，并且容器接进 app 所在网络。
func TestInstallCreatesMissingContainer(t *testing.T) {
	t.Setenv("HOSTNAME", "asr-app-host")
	t.Setenv("ASR_SIDECAR_IMAGE", "example/asr:test")

	fake := &fakeDocker{}
	s := newFakeSupervisor(t, fake)

	var stages []Stage
	if err := s.InstallASRSidecar(context.Background(), func(p Progress) {
		stages = append(stages, p.Stage)
	}); err != nil {
		t.Fatalf("install: %v", err)
	}

	if !fake.pulled {
		t.Fatal("期望拉取镜像")
	}
	if fake.createdName != DefaultContainer {
		t.Fatalf("容器名 = %q，期望 %q", fake.createdName, DefaultContainer)
	}
	if fake.network != "know_WeKnora-network" {
		t.Fatalf("网络 = %q，期望接入 app 所在网络", fake.network)
	}
	if len(fake.started) != 1 || fake.started[0] != "new-asr-id" {
		t.Fatalf("启动记录 = %v，期望启动新建的容器", fake.started)
	}
	// 模型缓存目录必须指向卷挂载点，否则权重落在容器层、重建即丢。
	if !containsEnv(fake.envOfCreated, "MODELSCOPE_CACHE=/models") {
		t.Fatalf("环境变量缺少 MODELSCOPE_CACHE=/models：%v", fake.envOfCreated)
	}
	wantStages := []Stage{StageCheck, StagePullImage, StageCreateContainer, StageStartContainer}
	if strings.Join(toStrs(stages), ",") != strings.Join(toStrs(wantStages), ",") {
		t.Fatalf("阶段序列 = %v，期望 %v", stages, wantStages)
	}
}

// 容器已存在但未运行：只启动，不重复拉镜像/建容器。
func TestInstallReusesExistingContainer(t *testing.T) {
	t.Setenv("HOSTNAME", "asr-app-host")
	fake := &fakeDocker{containerExists: true}
	s := newFakeSupervisor(t, fake)

	var stages []Stage
	if err := s.InstallASRSidecar(context.Background(), func(p Progress) {
		stages = append(stages, p.Stage)
	}); err != nil {
		t.Fatalf("install: %v", err)
	}
	if fake.pulled || fake.created != nil {
		t.Fatal("容器已存在时不应拉镜像或重建")
	}
	if len(fake.started) != 1 || fake.started[0] != "asr-id" {
		t.Fatalf("启动记录 = %v，期望启动已有容器", fake.started)
	}
	if stages[len(stages)-1] != StageReady {
		t.Fatalf("最后阶段 = %v，期望 ready", stages)
	}
}

// 关闭：必须先把重启策略改成 no 再停容器，否则 Docker 重启后服务会自己复活。
func TestStopSetsPolicyNoThenStops(t *testing.T) {
	t.Setenv("HOSTNAME", "asr-app-host")
	fake := &fakeDocker{containerExists: true}
	s := newFakeSupervisor(t, fake)

	if err := s.StopASRSidecar(context.Background()); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if len(fake.updatedPolicies) != 1 || fake.updatedPolicies[0] != "no" {
		t.Fatalf("重启策略变更 = %v，期望先改为 no", fake.updatedPolicies)
	}
	if len(fake.stopped) != 1 || fake.stopped[0] != "asr-id" {
		t.Fatalf("停止记录 = %v，期望停止 asr-id", fake.stopped)
	}
}

// 重新开启：把 no 恢复为 unless-stopped，宿主机重启后才会自动回来。
func TestInstallRestoresRestartPolicy(t *testing.T) {
	t.Setenv("HOSTNAME", "asr-app-host")
	fake := &fakeDocker{containerExists: true}
	s := newFakeSupervisor(t, fake)

	if err := s.InstallASRSidecar(context.Background(), nil); err != nil {
		t.Fatalf("install: %v", err)
	}
	if len(fake.updatedPolicies) != 1 || fake.updatedPolicies[0] != "unless-stopped" {
		t.Fatalf("重启策略变更 = %v，期望恢复为 unless-stopped", fake.updatedPolicies)
	}
}

// 容器从未创建过：关闭视为已关闭，不报错也不调用任何写操作。
func TestStopSkipsWhenContainerMissing(t *testing.T) {
	t.Setenv("HOSTNAME", "asr-app-host")
	fake := &fakeDocker{}
	s := newFakeSupervisor(t, fake)

	if err := s.StopASRSidecar(context.Background()); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if len(fake.stopped) != 0 || len(fake.updatedPolicies) != 0 {
		t.Fatalf("容器不存在时不应有写操作：stopped=%v updated=%v", fake.stopped, fake.updatedPolicies)
	}
}

func containsEnv(env []string, want string) bool {
	for _, item := range env {
		if item == want {
			return true
		}
	}
	return false
}

func toStrs(stages []Stage) []string {
	out := make([]string, len(stages))
	for i, s := range stages {
		out[i] = string(s)
	}
	return out
}
