package mock

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"toolplan/internal/domain"
)

type Mock struct {
	mu        sync.RWMutex
	sourceDir string
	tools     map[string]domain.Tool
	users     map[string]domain.User
	calls     map[string]int
}

type toolsFile struct {
	Tools []domain.Tool `json:"tools"`
}

type usersFile struct {
	Users []domain.User `json:"users"`
}

func Load(dir string) (*Mock, error) {
	if dir == "" {
		return nil, errors.New("mock directory is required")
	}
	m := &Mock{sourceDir: dir}
	if err := m.reload(); err != nil {
		return nil, err
	}
	return m, nil
}

func New(tools []domain.Tool, users []domain.User) *Mock {
	m := &Mock{}
	m.install(tools, users)
	return m
}

func (m *Mock) Reset() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.sourceDir == "" {
		return errors.New("mock was not loaded from a directory")
	}
	return m.reloadLocked()
}

func (m *Mock) Tools() []domain.Tool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domain.Tool, 0, len(m.tools))
	for _, tool := range m.tools {
		out = append(out, cloneTool(tool))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (m *Mock) Tool(id string) (domain.Tool, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	tool, ok := m.tools[id]
	if !ok {
		return domain.Tool{}, false
	}
	return cloneTool(tool), true
}

func (m *Mock) Users() []domain.User {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domain.User, 0, len(m.users))
	for _, user := range m.users {
		out = append(out, domain.User{ID: user.ID, Permissions: append([]string(nil), user.Permissions...)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (m *Mock) User(id string) (domain.User, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	user, ok := m.users[id]
	if !ok {
		return domain.User{}, false
	}
	return domain.User{ID: user.ID, Permissions: append([]string(nil), user.Permissions...)}, true
}

func (m *Mock) SetMode(toolID string, mode domain.ToolMode) (domain.Tool, error) {
	if mode != domain.ModeNormal && mode != domain.ModeDegraded && mode != domain.ModeUnavailable {
		return domain.Tool{}, fmt.Errorf("unsupported tool mode %q", mode)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	tool, ok := m.tools[toolID]
	if !ok {
		return domain.Tool{}, fmt.Errorf("tool %q not found", toolID)
	}
	tool.Mode = mode
	m.tools[toolID] = tool
	return cloneTool(tool), nil
}

func (m *Mock) SetPermissions(userID string, permissions []string) (domain.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	user, ok := m.users[userID]
	if !ok {
		return domain.User{}, fmt.Errorf("user %q not found", userID)
	}
	user.Permissions = uniqueSorted(permissions)
	m.users[userID] = user
	return domain.User{ID: user.ID, Permissions: append([]string(nil), user.Permissions...)}, nil
}

func (m *Mock) SetVersion(toolID, version string) (domain.Tool, error) {
	if strings.TrimSpace(version) == "" {
		return domain.Tool{}, errors.New("tool version is required")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	tool, ok := m.tools[toolID]
	if !ok {
		return domain.Tool{}, fmt.Errorf("tool %q not found", toolID)
	}
	tool.Version = version
	m.tools[toolID] = tool
	return cloneTool(tool), nil
}

func (m *Mock) Calls(toolID string) int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.calls[toolID]
}

func (m *Mock) Execute(toolID, version string, params map[string]any, permissions []string) domain.MockResponse {
	m.mu.Lock()
	defer m.mu.Unlock()

	response := domain.MockResponse{ToolID: toolID, ToolVersion: version}
	tool, ok := m.tools[toolID]
	if !ok {
		response.Status = domain.MockUnavailable
		response.Message = fmt.Sprintf("tool %s is unavailable", toolID)
		return response
	}
	m.calls[toolID]++

	if version != "" && tool.Version != version {
		response.Status = domain.MockVersionMismatch
		response.Message = fmt.Sprintf("requested %s version %s, active version is %s", toolID, version, tool.Version)
		return response
	}
	if tool.Mode == domain.ModeUnavailable {
		response.Status = domain.MockUnavailable
		response.Message = fmt.Sprintf("tool %s is offline", toolID)
		return response
	}

	response.PermissionChecks = checkPermissions(tool.Permissions, permissions)
	if missing := missingFromChecks(response.PermissionChecks); len(missing) > 0 {
		response.Status = domain.MockPermissionDenied
		response.Message = "mock rejected execution: missing permissions " + strings.Join(missing, ", ")
		return response
	}
	if tool.Mode == domain.ModeDegraded {
		response.Status = domain.MockCapabilityDegraded
		response.Message = "mock capability degraded; the tool cannot perform the requested capability"
		return response
	}

	response.Status = domain.MockOK
	response.EffectiveCapabilities = append([]string(nil), tool.Capabilities...)
	response.Output = map[string]any{
		"summary":    fmt.Sprintf("local mock executed %s %s", tool.ID, tool.Version),
		"capability": firstCapability(tool.Capabilities),
		"parameters": cloneMap(params),
		"source":     "local_mock",
	}
	return response
}

func (m *Mock) reload() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.reloadLocked()
}

func (m *Mock) reloadLocked() error {
	rawTools, err := os.ReadFile(filepath.Join(m.sourceDir, "tools.json"))
	if err != nil {
		return fmt.Errorf("read mock tools: %w", err)
	}
	var tools toolsFile
	if err := json.Unmarshal(rawTools, &tools); err != nil {
		return fmt.Errorf("decode mock tools: %w", err)
	}

	rawUsers, err := os.ReadFile(filepath.Join(m.sourceDir, "users.json"))
	if err != nil {
		return fmt.Errorf("read mock users: %w", err)
	}
	var users usersFile
	if err := json.Unmarshal(rawUsers, &users); err != nil {
		return fmt.Errorf("decode mock users: %w", err)
	}

	m.install(tools.Tools, users.Users)
	return nil
}

func (m *Mock) install(tools []domain.Tool, users []domain.User) {
	m.tools = make(map[string]domain.Tool, len(tools))
	for _, tool := range tools {
		if tool.Mode == "" {
			tool.Mode = domain.ModeNormal
		}
		m.tools[tool.ID] = cloneTool(tool)
	}
	m.users = make(map[string]domain.User, len(users))
	for _, user := range users {
		user.Permissions = uniqueSorted(user.Permissions)
		m.users[user.ID] = domain.User{ID: user.ID, Permissions: append([]string(nil), user.Permissions...)}
	}
	m.calls = make(map[string]int)
}

func cloneTool(tool domain.Tool) domain.Tool {
	tool.Capabilities = append([]string(nil), tool.Capabilities...)
	tool.Permissions = append([]string(nil), tool.Permissions...)
	tool.SideEffect.Targets = append([]string(nil), tool.SideEffect.Targets...)
	return tool
}

func checkPermissions(required, granted []string) []domain.PermissionCheck {
	now := time.Now().UTC()
	have := make(map[string]bool, len(granted))
	for _, permission := range granted {
		have[permission] = true
	}
	checks := make([]domain.PermissionCheck, 0, len(required))
	for _, permission := range uniqueSorted(required) {
		checks = append(checks, domain.PermissionCheck{
			Permission: permission,
			Granted:    have[permission],
			CheckedAt:  now,
		})
	}
	return checks
}

func missingFromChecks(checks []domain.PermissionCheck) []string {
	var missing []string
	for _, check := range checks {
		if !check.Granted {
			missing = append(missing, check.Permission)
		}
	}
	return missing
}

func uniqueSorted(values []string) []string {
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

func firstCapability(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

func cloneMap(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}
