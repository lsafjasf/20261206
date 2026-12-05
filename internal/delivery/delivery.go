// Package delivery 按当前调用方权限把覆盖产物投递为受限权限的 JSON 文件。
//
// 写入通过 Go 1.24 的 os.Root 限制在投递目录内，文件以 0600 权限原子落盘；
// 无投递权限时不写任何文件，只保留 permission_denied 审计记录。
package delivery

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"covergrid/internal/domain"
)

// Role 是调用方身份。
type Role string

const (
	RoleReader   Role = "reader"
	RoleReviewer Role = "reviewer"
	RoleOwner    Role = "owner"
)

// ParseRole 解析角色，未知值按最小权限 reader 处理。
func ParseRole(v string) Role {
	switch Role(v) {
	case RoleOwner:
		return RoleOwner
	case RoleReviewer:
		return RoleReviewer
	default:
		return RoleReader
	}
}

// CanDeliver 报告角色是否有权投递 JSON 文件。
func CanDeliver(role Role) bool {
	return role == RoleOwner || role == RoleReviewer
}

// Deliverer 把产物写入受 os.Root 约束的目录。
type Deliverer struct {
	dir  string
	root *os.Root
}

// New 创建投递器并验证目录可访问。
func New(dir string) (*Deliverer, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("delivery: prepare dir: %w", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("delivery: open root: %w", err)
	}
	return &Deliverer{dir: dir, root: root}, nil
}

// Close 释放目录句柄。
func (d *Deliverer) Close() error { return d.root.Close() }

// Dir 返回投递目录的绝对路径。
func (d *Deliverer) Dir() string { return d.dir }

// ArtifactFileName 返回某轮运行某类产物的标准文件名。
func ArtifactFileName(runID string, kind domain.ArtifactKind) string {
	return fmt.Sprintf("%s.%s.json", runID, kind)
}

// Deliver 按角色权限写入一个 JSON 产物，并返回审计记录。
// 拒绝与失败都通过返回的记录体现，error 仅用于调用方决定 HTTP 状态码。
func (d *Deliverer) Deliver(role Role, runID string, kind domain.ArtifactKind, payload any) (domain.DeliveryRecord, error) {
	now := time.Now().UTC()
	fileName := ArtifactFileName(runID, kind)
	rec := domain.DeliveryRecord{
		Kind:        kind,
		RunID:       runID,
		Path:        filepath.Join(d.dir, fileName),
		Role:        string(role),
		DeliveredAt: now,
	}
	if !CanDeliver(role) {
		rec.Status = domain.DeliveryDenied
		rec.Reason = fmt.Sprintf("角色 %s 没有投递权限，仅 owner/reviewer 可写 JSON 文件", role)
		return rec, ErrPermissionDenied
	}

	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		rec.Status = domain.DeliveryFailed
		rec.Reason = "JSON 编码失败: " + err.Error()
		return rec, err
	}

	tmpName := "." + fileName + ".tmp"
	if err := validateName(tmpName); err != nil {
		rec.Status = domain.DeliveryFailed
		rec.Reason = err.Error()
		return rec, err
	}
	if err := d.writeAtomic(tmpName, fileName, data); err != nil {
		rec.Status = domain.DeliveryFailed
		rec.Reason = err.Error()
		return rec, err
	}
	rec.Status = domain.DeliveryDelivered
	rec.Bytes = len(data)
	rec.FileMode = "0600"
	return rec, nil
}

func (d *Deliverer) writeAtomic(tmpName, finalName string, data []byte) error {
	f, err := d.root.OpenFile(tmpName, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("delivery: open temp file: %w", err)
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return fmt.Errorf("delivery: write temp file: %w", err)
	}
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return fmt.Errorf("delivery: chmod temp file: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("delivery: close temp file: %w", err)
	}
	// Go 1.24 的 os.Root 还没有 Rename 方法；两个名称都经过 validateName
	// 限制为目录内单层文件名，因此这里的 os.Rename 不可能越出投递目录。
	if err := os.Rename(filepath.Join(d.dir, tmpName), filepath.Join(d.dir, finalName)); err != nil {
		return fmt.Errorf("delivery: rename into place: %w", err)
	}
	return nil
}

// ReadArtifact 在投递目录内读取一个已投递产物；越界路径会被 os.Root 拒绝。
func (d *Deliverer) ReadArtifact(name string) ([]byte, fs.FileInfo, error) {
	if err := validateName(name); err != nil {
		return nil, nil, err
	}
	f, err := d.root.Open(name)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil, fmt.Errorf("%w: %s", ErrNotFound, name)
		}
		return nil, nil, fmt.Errorf("delivery: open artifact: %w", err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, nil, fmt.Errorf("delivery: stat artifact: %w", err)
	}
	data := make([]byte, info.Size())
	if _, err := f.Read(data); err != nil {
		return nil, nil, fmt.Errorf("delivery: read artifact: %w", err)
	}
	return data, info, nil
}

// validateName 把文件名限制为投递目录内的单层名称，杜绝任何目录穿越。
func validateName(name string) error {
	if name == "" || name == "." || name == ".." ||
		filepath.IsAbs(name) || strings.ContainsAny(name, `/\`) {
		return fmt.Errorf("%w: %q", ErrIllegalName, name)
	}
	return nil
}
