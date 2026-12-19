// connection_credential.go 是外部动作连接凭据的业务层：租户级共用、脱敏列表、增删改。
//
// 明文只用于执行期拼接请求头；列表只回末 4 位。加解密由模型 BeforeSave/AfterFind 承担。
package sop

import (
	"context"
	"errors"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// ConnectionCredentialView 脱敏后的连接凭据。
type ConnectionCredentialView struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	HeaderName string `json:"header_name,omitempty"`
	Username   string `json:"username,omitempty"`
	BaseURL    string `json:"base_url,omitempty"`
	SecretTail string `json:"secret_tail"`
	UpdatedAt  string `json:"updated_at,omitempty"`
}

// ConnectionCredentialService 连接凭据服务。
type ConnectionCredentialService struct {
	repo interfaces.SopConnectionCredentialRepository
}

// NewConnectionCredentialService 构造连接凭据服务。
func NewConnectionCredentialService(repo interfaces.SopConnectionCredentialRepository) *ConnectionCredentialService {
	return &ConnectionCredentialService{repo: repo}
}

func (s *ConnectionCredentialService) ready() error {
	if s == nil || s.repo == nil {
		return errors.New("连接凭据服务未就绪：仓储未注入")
	}
	return nil
}

// ListMasked 列当前租户的连接凭据（脱敏）。
func (s *ConnectionCredentialService) ListMasked(
	ctx context.Context, tenantID uint64,
) ([]ConnectionCredentialView, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	list, err := s.repo.ListByTenant(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	out := make([]ConnectionCredentialView, 0, len(list))
	for i := range list {
		out = append(out, *connectionCredentialView(&list[i]))
	}
	return out, nil
}

// Create 新建连接凭据（secret 必填）。
func (s *ConnectionCredentialService) Create(
	ctx context.Context, tenantID uint64, in *types.SopConnectionCredential,
) (*ConnectionCredentialView, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if in == nil {
		return nil, errors.New("请求为空")
	}
	in.ID = ""
	in.TenantID = tenantID
	if err := types.ValidateSopConnectionCredential(in); err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Secret) == "" {
		return nil, errors.New("请填写凭据密钥")
	}
	if err := s.repo.Create(ctx, in); err != nil {
		return nil, err
	}
	return connectionCredentialView(in), nil
}

// Update 更新连接凭据（secret 留空表示沿用旧密钥）。
func (s *ConnectionCredentialService) Update(
	ctx context.Context, tenantID uint64, id string, in *types.SopConnectionCredential,
) (*ConnectionCredentialView, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	existing, err := s.repo.GetByID(ctx, tenantID, id)
	if err != nil || existing == nil || existing.ID == "" {
		return nil, errors.New("连接凭据不存在或无权访问")
	}
	next := *existing
	next.Name = in.Name
	next.Kind = in.Kind
	next.HeaderName = in.HeaderName
	next.Username = in.Username
	next.BaseURL = in.BaseURL
	if strings.TrimSpace(in.Secret) != "" {
		next.Secret = strings.TrimSpace(in.Secret)
	}
	if err := types.ValidateSopConnectionCredential(&next); err != nil {
		return nil, err
	}
	if err := s.repo.Update(ctx, &next); err != nil {
		return nil, err
	}
	return connectionCredentialView(&next), nil
}

// Delete 删除连接凭据（软删）。
func (s *ConnectionCredentialService) Delete(ctx context.Context, tenantID uint64, id string) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.repo.Delete(ctx, tenantID, id)
}

func connectionCredentialView(c *types.SopConnectionCredential) *ConnectionCredentialView {
	if c == nil {
		return &ConnectionCredentialView{}
	}
	v := &ConnectionCredentialView{
		ID: c.ID, Name: c.Name, Kind: c.Kind, HeaderName: c.HeaderName,
		Username: c.Username, BaseURL: c.BaseURL, SecretTail: tail4(c.Secret),
	}
	if !c.UpdatedAt.IsZero() {
		v.UpdatedAt = c.UpdatedAt.Format("2006-01-02 15:04:05")
	}
	return v
}
