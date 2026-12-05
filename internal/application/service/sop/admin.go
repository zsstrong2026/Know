// admin.go 是管理端点的业务层：CLI 凭据删除。
package sop

import (
	"context"
	"errors"

	"gorm.io/gorm"
)

// CredentialDeleter 删除某条 CLI 凭据（实现 = 仓储的 Delete）。
type CredentialDeleter interface {
	Delete(ctx context.Context, tenantID uint64, id string) error
}

// DeleteCredential 删除凭据：仓储没配删除能力时返回白话未就绪错误。
func DeleteCredential(
	ctx context.Context, tenantID uint64, id string, deleter CredentialDeleter,
) error {
	if deleter == nil {
		return errors.New("凭据删除通道未就绪")
	}
	if id == "" {
		return gorm.ErrRecordNotFound
	}
	return deleter.Delete(ctx, tenantID, id)
}
