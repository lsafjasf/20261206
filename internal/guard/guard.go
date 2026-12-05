package guard

import (
	"fmt"
	"sync"
	"time"
)

// Lease 描述资源租约：只有未过期且持租者匹配时动作才被允许。
type Lease struct {
	Resource  string
	Holder    string
	ExpiresAt time.Time
}

// CheckError 解释守卫拒绝动作的原因，可写入执行记录。
type CheckError struct {
	Reason string
}

func (e *CheckError) Error() string { return e.Reason }

// Guard 核对资源租约与操作权限。
type Guard struct {
	mu     sync.RWMutex
	leases map[string]Lease
	perm   map[string]map[string]bool
	now    func() time.Time
}

func New(now func() time.Time) *Guard {
	if now == nil {
		now = time.Now
	}
	return &Guard{
		leases: make(map[string]Lease),
		perm:   make(map[string]map[string]bool),
		now:    now,
	}
}

func (g *Guard) PutLease(lease Lease) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.leases[lease.Resource] = lease
}

func (g *Guard) RevokeLease(resource string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.leases, resource)
}

// Grant 授予某负责人对某动作的权限。
func (g *Guard) Grant(owner, action string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.perm[owner] == nil {
		g.perm[owner] = make(map[string]bool)
	}
	g.perm[owner][action] = true
}

// Authorize 只核对操作权限，不涉及资源租约。
func (g *Guard) Authorize(owner, action string) error {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.authorize(owner, action)
}

func (g *Guard) authorize(owner, action string) error {
	if !g.perm[owner][action] {
		return &CheckError{Reason: fmt.Sprintf("permission denied: owner %q lacks action %q", owner, action)}
	}
	return nil
}

// Check 依次核对权限与租约，任一不满足即返回带原因的错误。
func (g *Guard) Check(owner, action, resource string) error {
	g.mu.RLock()
	defer g.mu.RUnlock()

	if err := g.authorize(owner, action); err != nil {
		return err
	}
	lease, ok := g.leases[resource]
	if !ok {
		return &CheckError{Reason: fmt.Sprintf("lease missing for resource %q", resource)}
	}
	if !lease.ExpiresAt.After(g.now()) {
		return &CheckError{Reason: fmt.Sprintf("lease expired for resource %q", resource)}
	}
	if lease.Holder != owner {
		return &CheckError{Reason: fmt.Sprintf("lease holder mismatch: resource %q held by %q, not %q", resource, lease.Holder, owner)}
	}
	return nil
}

// AsCheckError 提取守卫错误，便于记录拒绝原因。
func AsCheckError(err error) (*CheckError, bool) {
	ce, ok := err.(*CheckError)
	return ce, ok
}
