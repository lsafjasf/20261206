package delivery

import "errors"

var (
	// ErrPermissionDenied 表示当前角色没有投递权限。
	ErrPermissionDenied = errors.New("delivery: permission denied for current role")
	// ErrNotFound 表示投递目录内找不到指定产物。
	ErrNotFound = errors.New("delivery: artifact not found")
	// ErrIllegalName 表示产物名包含目录穿越等非法成分。
	ErrIllegalName = errors.New("delivery: illegal artifact name")
)
