package service

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"panel/internal/adapter/xray"
	"panel/internal/domain"
	"panel/internal/xrayrpc/proto"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type mockUserRepo struct {
	users []domain.User
}

func (m *mockUserRepo) Create(ctx context.Context, user *domain.User) error {
	if user.ID == 0 {
		var maxID uint = 0
		for _, u := range m.users {
			if u.ID > maxID {
				maxID = u.ID
			}
		}
		user.ID = maxID + 1
	}
	m.users = append(m.users, *user)
	return nil
}
func (m *mockUserRepo) Update(ctx context.Context, user *domain.User) error {
	for i := range m.users {
		if m.users[i].ID == user.ID {
			m.users[i] = *user
			return nil
		}
	}
	return nil
}
func (m *mockUserRepo) UpdateFields(ctx context.Context, id uint, values map[string]interface{}) error {
	for i := range m.users {
		if m.users[i].ID == id {
			if v, ok := values["flow"].(string); ok {
				m.users[i].Flow = v
			}
			if v, ok := values["total_bytes"].(int64); ok {
				m.users[i].TotalBytes = v
			}
			if v, ok := values["expire_time"].(int64); ok {
				m.users[i].ExpireTime = v
			}
			if v, ok := values["reset_day"].(int); ok {
				m.users[i].ResetDay = v
			}
			if v, ok := values["ip_limit"].(int); ok {
				m.users[i].IPLimit = v
			}
			if v, ok := values["enabled"].(bool); ok {
				m.users[i].Enabled = v
			}
			if v, ok := values["inbound_tag"].(string); ok {
				m.users[i].InboundTag = v
			}
			if v, ok := values["inbound_tags"].(string); ok {
				m.users[i].InboundTags = v
			}
			return nil
		}
	}
	return domain.ErrNotFound
}
func (m *mockUserRepo) Delete(ctx context.Context, id uint) error {
	for i := range m.users {
		if m.users[i].ID == id {
			m.users = append(m.users[:i], m.users[i+1:]...)
			return nil
		}
	}
	return nil
}
func (m *mockUserRepo) GetByID(ctx context.Context, id uint) (*domain.User, error) {
	for _, u := range m.users {
		if u.ID == id {
			cp := u
			return &cp, nil
		}
	}
	return nil, domain.ErrNotFound
}
func (m *mockUserRepo) GetByUUID(ctx context.Context, uuid string) (*domain.User, error) {
	for _, u := range m.users {
		if u.UUID == uuid {
			cp := u
			return &cp, nil
		}
	}
	return nil, nil
}
func (m *mockUserRepo) GetByEmail(ctx context.Context, email string) (*domain.User, error) {
	for _, u := range m.users {
		if u.Email == email {
			cp := u
			return &cp, nil
		}
	}
	return nil, nil
}
func (m *mockUserRepo) GetBySubToken(ctx context.Context, token string) (*domain.User, error) {
	for _, u := range m.users {
		if u.SubToken == token {
			cp := u
			return &cp, nil
		}
	}
	return nil, nil
}
func (m *mockUserRepo) ListByInboundTag(ctx context.Context, tag string) ([]domain.User, error) {
	return nil, nil
}
func (m *mockUserRepo) ListAll(ctx context.Context) ([]domain.User, error) { return m.users, nil }
func (m *mockUserRepo) AddTraffic(ctx context.Context, email string, up, down int64) error {
	return nil
}
func (m *mockUserRepo) ResetTraffic(ctx context.Context, id uint) error {
	for i := range m.users {
		if m.users[i].ID == id {
			m.users[i].UpBytes = 0
			m.users[i].DownBytes = 0
		}
	}
	return nil
}

func TestIsXrayIgnorableRemoveError(t *testing.T) {
	tests := []struct {
		name     string
		err      error
		expected bool
	}{
		{
			name:     "nil error",
			err:      nil,
			expected: false,
		},
		{
			name:     "standard handler not found",
			err:      errors.New("handler not found: vless-reality"),
			expected: true,
		},
		{
			name:     "wrapped gRPC failed to get handler",
			err:      errors.New("rpc error: code = Unknown desc = app/proxyman/command: failed to get handler: vless-reality"),
			expected: true,
		},
		{
			name:     "full xray proxyman error chain",
			err:      errors.New("rpc error: code = Unknown desc = app/proxyman/command: failed to get handler: vless-reality > app/proxyman/inbound: handler not found: vless-reality"),
			expected: true,
		},
		{
			name:     "user not exist",
			err:      errors.New("User not exist in inbound"),
			expected: true,
		},
		{
			name:     "case insensitive NOT FOUND",
			err:      errors.New("HANDLER NOT FOUND"),
			expected: true,
		},
		{
			name:     "unrelated fatal network error",
			err:      errors.New("connection refused"),
			expected: false,
		},
		{
			name:     "database lock error",
			err:      errors.New("sqlite: database is locked"),
			expected: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := IsXrayIgnorableRemoveError(tc.err)
			if got != tc.expected {
				t.Errorf("IsXrayIgnorableRemoveError(%v) = %v; want %v", tc.err, got, tc.expected)
			}
		})
	}
}

func TestCheckAndResetMonthlyTraffic(t *testing.T) {
	now := time.Now()
	today := now.Day()
	nowMonth := now.Year()*100 + int(now.Month())
	lastMonth := 202601
	lastDayOfMonth := time.Date(now.Year(), now.Month()+1, 0, 0, 0, 0, 0, now.Location()).Day()

	repo := &mockUserRepo{
		users: []domain.User{
			{ID: 1, Email: "user1@test.com", ResetDay: today, LastResetMonth: lastMonth, UpBytes: 1024, DownBytes: 2048},
			{ID: 2, Email: "user2@test.com", ResetDay: today, LastResetMonth: nowMonth, UpBytes: 5000, DownBytes: 5000}, // 本月已重置过，不能再重置
			{ID: 3, Email: "user3@test.com", ResetDay: 1, LastResetMonth: lastMonth, UpBytes: 3000, DownBytes: 3000},    // 停机补偿：重置日为 1 号但未重置，应补偿重置
		},
	}

	// 如果今天是月末最后一天，添加一个 ResetDay=31 的用户测试短月自适应
	if today == lastDayOfMonth {
		repo.users = append(repo.users, domain.User{
			ID:             4,
			Email:          "user4@test.com",
			ResetDay:       31,
			LastResetMonth: lastMonth,
			UpBytes:        8000,
			DownBytes:      8000,
		})
	}

	svc := NewUserService(repo, nil, nil, nil, nil)
	if err := svc.CheckAndResetMonthlyTraffic(context.Background()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	u1, _ := repo.GetByID(context.Background(), 1)
	if u1.UpBytes != 0 || u1.DownBytes != 0 || u1.LastResetMonth != nowMonth {
		t.Errorf("user1 should be reset and updated with current month, got %+v", u1)
	}

	u2, _ := repo.GetByID(context.Background(), 2)
	if u2.UpBytes != 5000 || u2.DownBytes != 5000 {
		t.Errorf("user2 should NOT be reset again, got %+v", u2)
	}

	u3, _ := repo.GetByID(context.Background(), 3)
	if u3.UpBytes != 0 || u3.DownBytes != 0 || u3.LastResetMonth != nowMonth {
		t.Errorf("user3 (catch-up) should be reset, got %+v", u3)
	}

	if today == lastDayOfMonth {
		u4, _ := repo.GetByID(context.Background(), 4)
		if u4.UpBytes != 0 || u4.DownBytes != 0 || u4.LastResetMonth != nowMonth {
			t.Errorf("user4 (short-month 31st clamped) should be reset on last day of month, got %+v", u4)
		}
	}
}

func TestUserService_UpdateUser_PreservesTrafficCounters(t *testing.T) {
	origTime := time.Now().Add(-24 * time.Hour).Truncate(time.Second)
	repo := &mockUserRepo{
		users: []domain.User{
			{
				ID:          1,
				Email:       "user@test.com",
				UUID:        "uuid-orig",
				SubToken:    "token-orig",
				InboundTag:  "vless-in",
				InboundTags: "vless-in",
				Flow:        "xtls-rprx-vision",
				TotalBytes:  10000000,
				UpBytes:     1234567,
				DownBytes:   7654321,
				ExpireTime:  1000,
				ResetDay:    1,
				IPLimit:     2,
				Enabled:     true,
				CreatedAt:   origTime,
			},
		},
	}

	svc := NewUserService(repo, nil, nil, nil, nil)
	enabled := false
	dto := domain.UpdateUserDTO{
		InboundTags: []string{"vless-in", "trojan-in"},
		InboundTag:  "vless-in",
		Flow:        "",
		TotalBytes:  50000000,
		ExpireTime:  2000,
		ResetDay:    15,
		IPLimit:     5,
		Enabled:     &enabled,
	}

	updated, err := svc.UpdateUser(context.Background(), 1, dto)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Verify editable fields were updated
	if updated.Flow != "" || updated.TotalBytes != 50000000 || updated.ExpireTime != 2000 ||
		updated.ResetDay != 15 || updated.IPLimit != 5 || updated.Enabled != false ||
		updated.InboundTags != "vless-in,trojan-in" {
		t.Errorf("editable fields not updated properly: %+v", updated)
	}

	// Verify non-editable/system fields and traffic counters are strictly preserved
	if updated.UpBytes != 1234567 || updated.DownBytes != 7654321 {
		t.Errorf("traffic counters overwritten! UpBytes: %d, DownBytes: %d", updated.UpBytes, updated.DownBytes)
	}
	if updated.UUID != "uuid-orig" || updated.SubToken != "token-orig" || updated.Email != "user@test.com" {
		t.Errorf("system identity fields overwritten! UUID: %s, SubToken: %s, Email: %s", updated.UUID, updated.SubToken, updated.Email)
	}
	if !updated.CreatedAt.Equal(origTime) {
		t.Errorf("CreatedAt was modified: %v != %v", updated.CreatedAt, origTime)
	}

	// Check DB persistence directly
	inRepo, _ := repo.GetByID(context.Background(), 1)
	if inRepo.UpBytes != 1234567 || inRepo.DownBytes != 7654321 {
		t.Errorf("traffic counters in repo overwritten! UpBytes: %d, DownBytes: %d", inRepo.UpBytes, inRepo.DownBytes)
	}
}

func TestUpdateUserDTO_UnmarshalJSON(t *testing.T) {
	// Case 1: inboundTags as JSON array
	jsonArray := []byte(`{"inboundTags":["tag1","tag2"],"flow":"flow1","enabled":false}`)
	var dto1 domain.UpdateUserDTO
	if err := json.Unmarshal(jsonArray, &dto1); err != nil {
		t.Fatalf("unmarshal array failed: %v", err)
	}
	if len(dto1.InboundTags) != 2 || dto1.InboundTags[0] != "tag1" || dto1.InboundTags[1] != "tag2" {
		t.Errorf("unexpected InboundTags: %v", dto1.InboundTags)
	}
	if dto1.Enabled == nil || *dto1.Enabled != false {
		t.Errorf("expected Enabled=false, got %v", dto1.Enabled)
	}

	// Case 2: inboundTags as comma-separated string (backward compatibility)
	jsonString := []byte(`{"inboundTags":"tag1, tag2 , tag3","enabled":true}`)
	var dto2 domain.UpdateUserDTO
	if err := json.Unmarshal(jsonString, &dto2); err != nil {
		t.Fatalf("unmarshal string failed: %v", err)
	}
	if len(dto2.InboundTags) != 3 || dto2.InboundTags[0] != "tag1" || dto2.InboundTags[1] != "tag2" || dto2.InboundTags[2] != "tag3" {
		t.Errorf("unexpected InboundTags from string: %v", dto2.InboundTags)
	}
	if dto2.Enabled == nil || *dto2.Enabled != true {
		t.Errorf("expected Enabled=true, got %v", dto2.Enabled)
	}

	// Case 3: enabled omitted
	jsonOmitted := []byte(`{"flow":"xtls"}`)
	var dto3 domain.UpdateUserDTO
	if err := json.Unmarshal(jsonOmitted, &dto3); err != nil {
		t.Fatalf("unmarshal omitted failed: %v", err)
	}
	if dto3.Enabled != nil {
		t.Errorf("expected Enabled=nil when omitted, got %v", *dto3.Enabled)
	}
}

func TestUserService_UpdateUser_NotFound(t *testing.T) {
	repo := &mockUserRepo{users: []domain.User{}}
	svc := NewUserService(repo, nil, nil, nil, nil)
	_, err := svc.UpdateUser(context.Background(), 999, domain.UpdateUserDTO{})
	if err == nil {
		t.Fatal("expected error for non-existent user, got nil")
	}
}

func TestUserService_BatchRenew_PreservesTrafficCounters(t *testing.T) {
	repo := &mockUserRepo{
		users: []domain.User{
			{
				ID:          10,
				Email:       "renew@test.com",
				UpBytes:     888888,
				DownBytes:   999999,
				ExpireTime:  1000,
				Enabled:     true,
				InboundTags: "vless-in",
			},
		},
	}
	svc := NewUserService(repo, nil, nil, nil, nil)
	if err := svc.BatchRenew(context.Background(), []uint{10}, 30); err != nil {
		t.Fatalf("BatchRenew failed: %v", err)
	}
	u, _ := repo.GetByID(context.Background(), 10)
	if u.UpBytes != 888888 || u.DownBytes != 999999 {
		t.Errorf("BatchRenew overwrote traffic! UpBytes: %d, DownBytes: %d", u.UpBytes, u.DownBytes)
	}
}

func TestUserService_BatchSetStatus_PreservesTrafficCounters(t *testing.T) {
	repo := &mockUserRepo{
		users: []domain.User{
			{
				ID:          20,
				Email:       "status@test.com",
				UpBytes:     111111,
				DownBytes:   222222,
				Enabled:     true,
				InboundTags: "vless-in",
			},
		},
	}
	svc := NewUserService(repo, nil, nil, nil, nil)
	if err := svc.BatchSetStatus(context.Background(), []uint{20}, false); err != nil {
		t.Fatalf("BatchSetStatus failed: %v", err)
	}
	u, _ := repo.GetByID(context.Background(), 20)
	if u.Enabled != false {
		t.Errorf("expected Enabled=false, got %v", u.Enabled)
	}
	if u.UpBytes != 111111 || u.DownBytes != 222222 {
		t.Errorf("BatchSetStatus overwrote traffic! UpBytes: %d, DownBytes: %d", u.UpBytes, u.DownBytes)
	}
}

type mockSupervisor struct {
	reloadCalls  int
	restartCalls int
	mu           sync.Mutex
}

func (m *mockSupervisor) Reload(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reloadCalls++
	return nil
}

func (m *mockSupervisor) Restart(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.restartCalls++
	return nil
}

func (m *mockSupervisor) GetStatus(ctx context.Context) (domain.ServiceStatus, error) {
	return domain.ServiceStatus{Active: true}, nil
}

type xrayCall struct {
	op    string // "add" or "remove"
	tag   string
	email string
}

type mockXrayManager struct {
	calls             []xrayCall
	failAddUserTag    string
	failAddUserErr    error
	failRemoveUserErr error
	mu                sync.Mutex
}

func (m *mockXrayManager) AddUser(ctx context.Context, inboundTag string, user *domain.User) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = append(m.calls, xrayCall{op: "add", tag: inboundTag, email: user.Email})
	if m.failAddUserTag == "" && m.failAddUserErr != nil {
		return m.failAddUserErr
	}
	if m.failAddUserTag != "" && m.failAddUserTag == inboundTag {
		if m.failAddUserErr != nil {
			return m.failAddUserErr
		}
		return errors.New("simulated xray add user error")
	}
	return nil
}

func (m *mockXrayManager) RemoveUser(ctx context.Context, inboundTag string, email string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = append(m.calls, xrayCall{op: "remove", tag: inboundTag, email: email})
	if m.failRemoveUserErr != nil {
		return m.failRemoveUserErr
	}
	return nil
}

type mockConfigSynchronizer struct {
	failSyncUserToFile error
	failSaveConfig     error
	syncCalls          int
	saveCalls          int
	mu                 sync.Mutex
}

func (m *mockConfigSynchronizer) SyncUserToFile(ctx context.Context, authorizedTags []string, user *domain.User, isDelete bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.syncCalls++
	if m.failSyncUserToFile != nil {
		return m.failSyncUserToFile
	}
	return nil
}

func (m *mockConfigSynchronizer) SaveConfigQuietly(ctx context.Context, remark string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.saveCalls++
	if m.failSaveConfig != nil {
		return m.failSaveConfig
	}
	return nil
}

func (m *mockXrayManager) GetCalls() []xrayCall {
	m.mu.Lock()
	defer m.mu.Unlock()
	res := make([]xrayCall, len(m.calls))
	copy(res, m.calls)
	return res
}

type mockInboundRepo struct {
	inbounds []domain.Inbound
}

func (m *mockInboundRepo) Create(ctx context.Context, in *domain.Inbound) error { return nil }
func (m *mockInboundRepo) Update(ctx context.Context, in *domain.Inbound) error {
	for i := range m.inbounds {
		if m.inbounds[i].ID == in.ID {
			m.inbounds[i] = *in
			return nil
		}
	}
	return nil
}
func (m *mockInboundRepo) Delete(ctx context.Context, id uint) error            { return nil }
func (m *mockInboundRepo) GetByID(ctx context.Context, id uint) (*domain.Inbound, error) {
	for _, in := range m.inbounds {
		if in.ID == id {
			return &in, nil
		}
	}
	return nil, domain.ErrNotFound
}
func (m *mockInboundRepo) GetByTag(ctx context.Context, tag string) (*domain.Inbound, error) {
	for _, in := range m.inbounds {
		if in.Tag == tag {
			return &in, nil
		}
	}
	return nil, domain.ErrNotFound
}
func (m *mockInboundRepo) ListAll(ctx context.Context) ([]domain.Inbound, error) {
	return m.inbounds, nil
}
func (m *mockInboundRepo) FindByNodeID(ctx context.Context, nodeID uint) ([]domain.Inbound, error) {
	var matched []domain.Inbound
	for _, in := range m.inbounds {
		if in.NodeID == nodeID {
			matched = append(matched, in)
		}
	}
	return matched, nil
}
func (m *mockInboundRepo) ListEnabled(ctx context.Context) ([]domain.Inbound, error) {
	return m.inbounds, nil
}
func (m *mockInboundRepo) AddTraffic(ctx context.Context, tag string, upBytes, downBytes int64) error {
	return nil
}

func TestUserService_ZeroDowntimeAndAutoRestore(t *testing.T) {
	t.Run("ResetTraffic restores over-quota user to Xray and syncs quietly", func(t *testing.T) {
		repo := &mockUserRepo{
			users: []domain.User{
				{
					ID:          1,
					Email:       "overquota@test.com",
					TotalBytes:  1000,
					UpBytes:     600,
					DownBytes:   500, // 1100 >= 1000 -> IsActive() is false
					Enabled:     true,
					InboundTag:  "vless-in",
					InboundTags: "vless-in,trojan-in",
				},
			},
		}
		mockXray := &mockXrayManager{}
		tmpDir := t.TempDir()
		cfgPath := filepath.Join(tmpDir, "config.json")
		_ = os.WriteFile(cfgPath, []byte("{}"), 0644)
		configMgr := xray.NewConfigManager(cfgPath, "")
		mockSup := &mockSupervisor{}
		configSvc := NewConfigService(configMgr, mockSup, nil, repo, nil, xray.NewXrayCompiler())

		svc := NewUserService(repo, nil, nil, mockXray, configSvc)

		// Before reset, user is inactive
		uBefore, _ := repo.GetByID(context.Background(), 1)
		if uBefore.IsActive() {
			t.Fatalf("expected user to be inactive before reset")
		}

		// Reset traffic
		if err := svc.ResetTraffic(context.Background(), 1); err != nil {
			t.Fatalf("ResetTraffic failed: %v", err)
		}

		uAfter, _ := repo.GetByID(context.Background(), 1)
		if !uAfter.IsActive() {
			t.Fatalf("expected user to be active after reset")
		}

		calls := mockXray.GetCalls()
		addedTags := make(map[string]bool)
		for _, c := range calls {
			if c.op == "add" && c.email == "overquota@test.com" {
				addedTags[c.tag] = true
			}
		}

		if !addedTags["vless-in"] || !addedTags["trojan-in"] {
			t.Fatalf("expected user to be added back to vless-in and trojan-in, got calls: %+v", calls)
		}

		if mockSup.reloadCalls != 0 {
			t.Fatalf("expected 0 supervisor reload calls, got %d", mockSup.reloadCalls)
		}
	})

	t.Run("BatchResetTraffic restores active users to Xray", func(t *testing.T) {
		repo := &mockUserRepo{
			users: []domain.User{
				{
					ID:          1,
					Email:       "u1@test.com",
					TotalBytes:  1000,
					UpBytes:     1000,
					Enabled:     true,
					InboundTag:  "vless-in",
					InboundTags: "vless-in",
				},
				{
					ID:          2,
					Email:       "u2@test.com",
					TotalBytes:  2000,
					DownBytes:   2500,
					Enabled:     true,
					InboundTag:  "trojan-in",
					InboundTags: "trojan-in",
				},
			},
		}
		mockXray := &mockXrayManager{}
		svc := NewUserService(repo, nil, nil, mockXray, nil)

		if err := svc.BatchResetTraffic(context.Background(), []uint{1, 2}); err != nil {
			t.Fatalf("BatchResetTraffic failed: %v", err)
		}

		calls := mockXray.GetCalls()
		addedUsers := make(map[string]bool)
		for _, c := range calls {
			if c.op == "add" {
				addedUsers[c.email] = true
			}
		}

		if !addedUsers["u1@test.com"] || !addedUsers["u2@test.com"] {
			t.Fatalf("expected u1 and u2 to be added to xray, got calls: %+v", calls)
		}
	})

	t.Run("BatchRenew restores expired users to Xray", func(t *testing.T) {
		repo := &mockUserRepo{
			users: []domain.User{
				{
					ID:          3,
					Email:       "expired@test.com",
					ExpireTime:  1000, // expired long ago
					Enabled:     true,
					InboundTag:  "vless-in",
					InboundTags: "vless-in",
				},
			},
		}
		mockXray := &mockXrayManager{}
		svc := NewUserService(repo, nil, nil, mockXray, nil)

		uBefore, _ := repo.GetByID(context.Background(), 3)
		if uBefore.IsActive() {
			t.Fatalf("expected user to be inactive before renew")
		}

		if err := svc.BatchRenew(context.Background(), []uint{3}, 30); err != nil {
			t.Fatalf("BatchRenew failed: %v", err)
		}

		uAfter, _ := repo.GetByID(context.Background(), 3)
		if !uAfter.IsActive() {
			t.Fatalf("expected user to be active after renew")
		}

		calls := mockXray.GetCalls()
		foundAdd := false
		for _, c := range calls {
			if c.op == "add" && c.email == "expired@test.com" && c.tag == "vless-in" {
				foundAdd = true
				break
			}
		}
		if !foundAdd {
			t.Fatalf("expected expired user to be added to xray after renew, got calls: %+v", calls)
		}
	})

	t.Run("UpdateUser removes existing user before adding on updated inbounds", func(t *testing.T) {
		repo := &mockUserRepo{
			users: []domain.User{
				{
					ID:          4,
					Email:       "refresh@test.com",
					Enabled:     true,
					InboundTag:  "vless-in",
					InboundTags: "vless-in",
				},
			},
		}
		mockXray := &mockXrayManager{}
		svc := NewUserService(repo, nil, nil, mockXray, nil)

		dto := domain.UpdateUserDTO{
			InboundTags: []string{"vless-in", "trojan-in"},
			InboundTag:  "vless-in",
		}

		_, err := svc.UpdateUser(context.Background(), 4, dto)
		if err != nil {
			t.Fatalf("UpdateUser failed: %v", err)
		}

		calls := mockXray.GetCalls()
		// For vless-in, RemoveUser must appear BEFORE AddUser
		removeIdx := -1
		addIdx := -1
		for i, c := range calls {
			if c.email == "refresh@test.com" && c.tag == "vless-in" {
				if c.op == "remove" && removeIdx == -1 {
					removeIdx = i
				} else if c.op == "add" && addIdx == -1 {
					addIdx = i
				}
			}
		}

		if removeIdx == -1 {
			t.Fatalf("expected RemoveUser to be called for existing inbound tag before AddUser, got calls: %+v", calls)
		}
		if addIdx == -1 {
			t.Fatalf("expected AddUser to be called for inbound tag, got calls: %+v", calls)
		}
		if removeIdx >= addIdx {
			t.Fatalf("expected RemoveUser (idx %d) BEFORE AddUser (idx %d) to avoid Xray conflict, got calls: %+v", removeIdx, addIdx, calls)
		}
	})

	t.Run("SyncUserToFile and SaveConfigQuietly do not reload supervisor", func(t *testing.T) {
		tmpDir := t.TempDir()
		cfgPath := filepath.Join(tmpDir, "config.json")
		_ = os.WriteFile(cfgPath, []byte("{}"), 0644)
		configMgr := xray.NewConfigManager(cfgPath, "")
		mockSup := &mockSupervisor{}
		repo := &mockUserRepo{
			users: []domain.User{
				{
					ID:          5,
					Email:       "quiet@test.com",
					Enabled:     true,
					InboundTag:  "vless-in",
					InboundTags: "vless-in",
				},
			},
		}
		inboundRepo := &mockInboundRepo{
			inbounds: []domain.Inbound{
				{ID: 1, Tag: "vless-in", Protocol: "vless", Port: 443, Enabled: true},
			},
		}

		configSvc := NewConfigService(configMgr, mockSup, inboundRepo, repo, nil, xray.NewXrayCompiler())

		user, _ := repo.GetByID(context.Background(), 5)
		if err := configSvc.SyncUserToFile(context.Background(), []string{"vless-in"}, user, false); err != nil {
			t.Fatalf("SyncUserToFile failed: %v", err)
		}

		if mockSup.reloadCalls != 0 {
			t.Fatalf("expected 0 supervisor reload calls during SyncUserToFile, got %d", mockSup.reloadCalls)
		}

		// Verify file was written by SaveConfigQuietly and contains valid JSON
		content, err := os.ReadFile(cfgPath)
		if err != nil {
			t.Fatalf("read config failed: %v", err)
		}
		if len(content) <= 2 { // more than just "{}"
			t.Fatalf("expected config to be written quietly to disk, got content: %s", string(content))
		}
	})

	t.Run("CheckAndResetMonthlyTraffic restores active users to Xray and syncs quietly", func(t *testing.T) {
		today := time.Now().Day()
		lastMonth := 202601
		repo := &mockUserRepo{
			users: []domain.User{
				{
					ID:             6,
					Email:          "monthly@test.com",
					ResetDay:       today,
					LastResetMonth: lastMonth,
					TotalBytes:     1000,
					UpBytes:        1200, // over quota, inactive
					DownBytes:      0,
					Enabled:        true,
					InboundTag:     "vless-in",
					InboundTags:    "vless-in",
				},
			},
		}
		mockXray := &mockXrayManager{}
		svc := NewUserService(repo, nil, nil, mockXray, nil)

		if err := svc.CheckAndResetMonthlyTraffic(context.Background()); err != nil {
			t.Fatalf("CheckAndResetMonthlyTraffic failed: %v", err)
		}

		calls := mockXray.GetCalls()
		foundAdd := false
		for _, c := range calls {
			if c.op == "add" && c.email == "monthly@test.com" && c.tag == "vless-in" {
				foundAdd = true
				break
			}
		}
		if !foundAdd {
			t.Fatalf("expected monthly reset user to be added to xray, got calls: %+v", calls)
		}
	})

	t.Run("ResetSubToken rotates UUID and SubToken, kicks old user from Xray and injects new", func(t *testing.T) {
		repo := &mockUserRepo{
			users: []domain.User{
				{
					ID:          5,
					Email:       "reset_secret@test.com",
					UUID:        "old-uuid-1111",
					SubToken:    "old-token-2222",
					Enabled:     true,
					InboundTag:  "vless-in",
					InboundTags: "vless-in",
				},
			},
		}
		mockXray := &mockXrayManager{}
		tmpDir := t.TempDir()
		cfgPath := filepath.Join(tmpDir, "config.json")
		_ = os.WriteFile(cfgPath, []byte("{}"), 0644)
		configMgr := xray.NewConfigManager(cfgPath, "")
		mockSup := &mockSupervisor{}
		configSvc := NewConfigService(configMgr, mockSup, nil, repo, nil, xray.NewXrayCompiler())

		svc := NewUserService(repo, nil, nil, mockXray, configSvc)

		user, err := svc.ResetSubToken(context.Background(), 5)
		if err != nil {
			t.Fatalf("ResetSubToken failed: %v", err)
		}

		if user.UUID == "old-uuid-1111" || user.UUID == "" {
			t.Fatalf("expected new UUID, got: %s", user.UUID)
		}
		if user.SubToken == "old-token-2222" || user.SubToken == "" {
			t.Fatalf("expected new SubToken, got: %s", user.SubToken)
		}

		calls := mockXray.GetCalls()
		foundRemove := false
		foundAdd := false
		for _, c := range calls {
			if c.op == "remove" && c.email == "reset_secret@test.com" && c.tag == "vless-in" {
				foundRemove = true
			}
			if c.op == "add" && c.email == "reset_secret@test.com" && c.tag == "vless-in" {
				foundAdd = true
			}
		}
		if !foundRemove || !foundAdd {
			t.Fatalf("expected remove followed by add on xray manager, got calls: %+v", calls)
		}
	})

	t.Run("CreateUser Saga rollback on Xray AddUser failure cleans DB and reverts inbounds", func(t *testing.T) {
		repo := &mockUserRepo{users: []domain.User{}}
		mockXray := &mockXrayManager{
			failAddUserTag: "trojan-in",
		}
		mockCfg := &mockConfigSynchronizer{}
		svc := NewUserService(repo, nil, nil, mockXray, mockCfg)

		dto := CreateUserDTO{
			Email:       "saga_create_fail@test.com",
			InboundTags: []string{"vless-in", "trojan-in"},
		}

		user, err := svc.CreateUser(context.Background(), dto)
		if err == nil {
			t.Fatalf("expected CreateUser to fail when trojan-in fails")
		}
		if user != nil {
			t.Fatalf("expected returned user to be nil on failure")
		}

		// 断言 SQLite 中创建的用户被干净回滚删除，不留孤儿数据
		existing, _ := repo.GetByEmail(context.Background(), "saga_create_fail@test.com")
		if existing != nil {
			t.Fatalf("expected user to be deleted from repo after Saga rollback, found: %+v", existing)
		}

		// 断言已成功添加的 vless-in 节点被逆向 RemoveUser
		calls := mockXray.GetCalls()
		foundRollbackRemove := false
		for _, c := range calls {
			if c.op == "remove" && c.tag == "vless-in" && c.email == "saga_create_fail@test.com" {
				foundRollbackRemove = true
			}
		}
		if !foundRollbackRemove {
			t.Fatalf("expected vless-in to be removed on Saga rollback, got calls: %+v", calls)
		}
		if mockCfg.syncCalls != 0 {
			t.Fatalf("expected config sync not to be called when Xray fails")
		}
	})

	t.Run("CreateUser Saga rollback on Config sync failure reverts all Xray nodes and cleans DB", func(t *testing.T) {
		repo := &mockUserRepo{users: []domain.User{}}
		mockXray := &mockXrayManager{}
		mockCfg := &mockConfigSynchronizer{
			failSyncUserToFile: errors.New("simulated disk write failure"),
		}
		svc := NewUserService(repo, nil, nil, mockXray, mockCfg)

		dto := CreateUserDTO{
			Email:       "saga_cfg_fail@test.com",
			InboundTags: []string{"vless-in", "trojan-in"},
		}

		user, err := svc.CreateUser(context.Background(), dto)
		if err == nil {
			t.Fatalf("expected CreateUser to fail on config sync failure")
		}
		if user != nil {
			t.Fatalf("expected user to be nil on failure")
		}

		// 断言 DB 中孤儿数据被清除
		existing, _ := repo.GetByEmail(context.Background(), "saga_cfg_fail@test.com")
		if existing != nil {
			t.Fatalf("expected user to be removed from DB after config sync failure")
		}

		// 断言所有 tags 均被 RemoveUser 撤销
		calls := mockXray.GetCalls()
		removedTags := make(map[string]bool)
		for _, c := range calls {
			if c.op == "remove" && c.email == "saga_cfg_fail@test.com" {
				removedTags[c.tag] = true
			}
		}
		if !removedTags["vless-in"] || !removedTags["trojan-in"] {
			t.Fatalf("expected both tags to be rolled back from Xray, got removedTags: %+v", removedTags)
		}
	})

	t.Run("UpdateUser Saga rollback restores DB and Xray to old snapshot on failure", func(t *testing.T) {
		origUser := domain.User{
			ID:          10,
			Email:       "update_rollback@test.com",
			UUID:        "uuid-orig",
			SubToken:    "token-orig",
			Flow:        "xtls-rprx-vision",
			TotalBytes:  1000,
			InboundTag:  "vless-in",
			InboundTags: "vless-in",
			Enabled:     true,
		}
		repo := &mockUserRepo{users: []domain.User{origUser}}
		mockXray := &mockXrayManager{
			failAddUserTag: "new-tag-in",
			failAddUserErr: errors.New("xray add node fail"),
		}
		mockCfg := &mockConfigSynchronizer{}
		svc := NewUserService(repo, nil, nil, mockXray, mockCfg)

		enabledTrue := true
		dto := domain.UpdateUserDTO{
			InboundTags: []string{"vless-in", "new-tag-in"},
			Flow:        "new-flow",
			TotalBytes:  2000,
			Enabled:     &enabledTrue,
		}

		_, err := svc.UpdateUser(context.Background(), 10, dto)
		if err == nil {
			t.Fatalf("expected UpdateUser to fail")
		}

		// 检查数据库记录已回滚恢复为原始数据
		dbUser, _ := repo.GetByID(context.Background(), 10)
		if dbUser.Flow != "xtls-rprx-vision" || dbUser.TotalBytes != 1000 || dbUser.InboundTags != "vless-in" {
			t.Fatalf("expected user in DB to be restored to snapshot, got: %+v", dbUser)
		}

		// 检查 Xray 节点：由于原用户是 active，回滚时应重新向 vless-in 恢复旧配置
		calls := mockXray.GetCalls()
		foundRestoreAdd := false
		for i := len(calls) - 1; i >= 0; i-- {
			c := calls[i]
			if c.op == "add" && c.tag == "vless-in" && c.email == "update_rollback@test.com" {
				foundRestoreAdd = true
				break
			}
		}
		if !foundRestoreAdd {
			t.Fatalf("expected old snapshot to be restored to Xray on rollback, got calls: %+v", calls)
		}
	})

	t.Run("ResetSubToken Saga rollback preserves original UUID and SubToken on failure", func(t *testing.T) {
		origUser := domain.User{
			ID:          20,
			Email:       "reset_rollback@test.com",
			UUID:        "preserved-uuid-999",
			SubToken:    "preserved-token-888",
			Enabled:     true,
			InboundTag:  "vless-in",
			InboundTags: "vless-in",
		}
		repo := &mockUserRepo{users: []domain.User{origUser}}
		mockXray := &mockXrayManager{
			failAddUserTag: "vless-in",
			failAddUserErr: errors.New("simulated xray failure during reset token add"),
		}
		mockCfg := &mockConfigSynchronizer{}
		svc := NewUserService(repo, nil, nil, mockXray, mockCfg)

		_, err := svc.ResetSubToken(context.Background(), 20)
		if err == nil {
			t.Fatalf("expected ResetSubToken to fail")
		}

		// 断言 DB 中的 UUID 与 SubToken 被完整还原，未被破坏
		dbUser, _ := repo.GetByID(context.Background(), 20)
		if dbUser.UUID != "preserved-uuid-999" {
			t.Fatalf("expected UUID to be restored to original, got: %s", dbUser.UUID)
		}
		if dbUser.SubToken != "preserved-token-888" {
			t.Fatalf("expected SubToken to be restored to original, got: %s", dbUser.SubToken)
		}
	})

	t.Run("DeleteUser removes from Xray and DB then syncs file with Saga rollback on config sync failure", func(t *testing.T) {
		repo := &mockUserRepo{
			users: []domain.User{
				{
					ID:          30,
					Email:       "delete_test@test.com",
					InboundTag:  "vless-in",
					InboundTags: "vless-in",
					Enabled:     true,
				},
			},
		}
		mockXray := &mockXrayManager{}
		mockCfg := &mockConfigSynchronizer{
			failSyncUserToFile: errors.New("config disk sync failed"),
		}
		svc := NewUserService(repo, nil, nil, mockXray, mockCfg)

		// 写盘失败时，删除操作应当被中断并触发 Saga 补偿恢复 DB 和 Xray 节点
		err := svc.DeleteUser(context.Background(), 30)
		if err == nil {
			t.Fatalf("expected DeleteUser to fail when config sync fails")
		}

		dbUser, _ := repo.GetByID(context.Background(), 30)
		if dbUser == nil {
			t.Fatalf("expected user to be restored in DB by Saga rollback when config file sync fails")
		}

		calls := mockXray.GetCalls()
		foundAdd := false
		for _, c := range calls {
			if c.op == "add" && c.tag == "vless-in" && c.email == "delete_test@test.com" {
				foundAdd = true
			}
		}
		if !foundAdd {
			t.Fatalf("expected user to be re-added to Xray on delete rollback, got calls: %+v", calls)
		}
	})

	t.Run("Batch operations collect and join all errors without silent continue", func(t *testing.T) {
		repo := &mockUserRepo{
			users: []domain.User{
				{ID: 101, Email: "u101@test.com", Enabled: true, InboundTag: "vless-in", InboundTags: "vless-in"},
				// ID 102 does not exist
				{ID: 103, Email: "u103@test.com", Enabled: true, InboundTag: "vless-in", InboundTags: "vless-in"},
			},
		}
		mockXray := &mockXrayManager{}
		svc := NewUserService(repo, nil, nil, mockXray, nil)

		// 102 缺失应返回聚合错误，不静默丢弃
		err := svc.BatchRenew(context.Background(), []uint{101, 102, 103}, 10)
		if err == nil {
			t.Fatalf("expected BatchRenew to return aggregated error for missing id 102")
		}

		err = svc.BatchSetStatus(context.Background(), []uint{101, 102, 103}, false)
		if err == nil {
			t.Fatalf("expected BatchSetStatus to return aggregated error for missing id 102")
		}
	})

	t.Run("ResetTraffic returns error for non-existent user", func(t *testing.T) {
		repo := &mockUserRepo{users: []domain.User{}}
		svc := NewUserService(repo, nil, nil, nil, nil)
		err := svc.ResetTraffic(context.Background(), 999)
		if err == nil || !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("expected ErrNotFound for non-existent user, got %v", err)
		}
	})

	t.Run("CreateUser returns ErrAlreadyExists when email exists", func(t *testing.T) {
		repo := &mockUserRepo{
			users: []domain.User{
				{ID: 1, Email: "dup@test.com"},
			},
		}
		svc := NewUserService(repo, nil, nil, nil, nil)
		_, err := svc.CreateUser(context.Background(), CreateUserDTO{
			Email:       "dup@test.com",
			InboundTags: []string{"vless-in"},
		})
		if err == nil || !errors.Is(err, domain.ErrAlreadyExists) {
			t.Fatalf("expected ErrAlreadyExists, got %v", err)
		}
	})

	t.Run("UpdateUser ignores handler not found or failed to get handler on RemoveUser", func(t *testing.T) {
		origUser := domain.User{
			ID:          50,
			Email:       "test-ignorable@example.com",
			UUID:        "uuid-orig-50",
			InboundTag:  "vless-reality,trojan-in",
			InboundTags: "vless-reality,trojan-in",
			Enabled:     true,
		}
		repo := &mockUserRepo{users: []domain.User{origUser}}
		mockXray := &mockXrayManager{
			failRemoveUserErr: errors.New("rpc error: code = Unknown desc = app/proxyman/command: failed to get handler: vless-reality > app/proxyman/inbound: handler not found: vless-reality"),
		}
		mockCfg := &mockConfigSynchronizer{}
		svc := NewUserService(repo, nil, nil, mockXray, mockCfg)

		enabledTrue := true
		dto := domain.UpdateUserDTO{
			InboundTags: []string{"trojan-in"}, // removing vless-reality
			Enabled:     &enabledTrue,
		}

		updated, err := svc.UpdateUser(context.Background(), 50, dto)
		if err != nil {
			t.Fatalf("expected UpdateUser to succeed when RemoveUser returns handler not found, but got error: %v", err)
		}
		if updated == nil {
			t.Fatalf("expected updated user to be non-nil")
		}
	})

	t.Run("UpdateUser with disabled user ignores handler not found on RemoveUser", func(t *testing.T) {
		origUser := domain.User{
			ID:          51,
			Email:       "test-inactive@example.com",
			UUID:        "uuid-orig-51",
			InboundTag:  "vless-reality",
			InboundTags: "vless-reality",
			Enabled:     true,
		}
		repo := &mockUserRepo{users: []domain.User{origUser}}
		mockXray := &mockXrayManager{
			failRemoveUserErr: errors.New("rpc error: code = Unknown desc = app/proxyman/command: failed to get handler: vless-reality > app/proxyman/inbound: handler not found: vless-reality"),
		}
		mockCfg := &mockConfigSynchronizer{}
		svc := NewUserService(repo, nil, nil, mockXray, mockCfg)

		enabledFalse := false
		dto := domain.UpdateUserDTO{
			InboundTags: []string{"vless-reality"},
			Enabled:     &enabledFalse,
		}

		updated, err := svc.UpdateUser(context.Background(), 51, dto)
		if err != nil {
			t.Fatalf("expected UpdateUser to succeed when disabling user with missing inbound handler, got error: %v", err)
		}
		if updated == nil {
			t.Fatalf("expected updated user to be non-nil")
		}
	})

	t.Run("DeleteUser ignores handler not found or failed to get handler on RemoveUser", func(t *testing.T) {
		origUser := domain.User{
			ID:          52,
			Email:       "test-del@example.com",
			UUID:        "uuid-orig-52",
			InboundTag:  "vless-reality",
			InboundTags: "vless-reality",
			Enabled:     true,
		}
		repo := &mockUserRepo{users: []domain.User{origUser}}
		mockXray := &mockXrayManager{
			failRemoveUserErr: errors.New("rpc error: code = Unknown desc = app/proxyman/command: failed to get handler: vless-reality"),
		}
		mockCfg := &mockConfigSynchronizer{}
		svc := NewUserService(repo, nil, nil, mockXray, mockCfg)

		err := svc.DeleteUser(context.Background(), 52)
		if err != nil {
			t.Fatalf("expected DeleteUser to succeed when RemoveUser returns failed to get handler, got error: %v", err)
		}
	})
}

func TestUserService_CustomCredentialsAndCascade(t *testing.T) {
	t.Run("CreateUser with custom UUID, SubToken, Flow, Remark, ExpireTime", func(t *testing.T) {
		repo := &mockUserRepo{}
		mockXray := &mockXrayManager{}
		mockCfg := &mockConfigSynchronizer{}
		svc := NewUserService(repo, nil, nil, mockXray, mockCfg)

		customUUID := "a1b2c3d4-e5f6-4a5b-8c9d-0e1f2a3b4c5d"
		customToken := "my-secret-token-123"
		targetExpireTime := time.Now().Add(48 * time.Hour).UnixMilli()

		dto := CreateUserDTO{
			Email:       "custom@example.com",
			UUID:        customUUID,
			SubToken:    customToken,
			Flow:        "xtls-rprx-vision",
			Remark:      "VIP Client",
			InboundTags: []string{"vless-reality"},
			ExpireTime:  targetExpireTime,
		}

		user, err := svc.CreateUser(context.Background(), dto)
		if err != nil {
			t.Fatalf("CreateUser failed: %v", err)
		}
		if user.UUID != customUUID {
			t.Errorf("expected UUID %s, got %s", customUUID, user.UUID)
		}
		if user.SubToken != customToken {
			t.Errorf("expected SubToken %s, got %s", customToken, user.SubToken)
		}
		if user.Flow != "xtls-rprx-vision" {
			t.Errorf("expected Flow xtls-rprx-vision, got %s", user.Flow)
		}
		if user.Remark != "VIP Client" {
			t.Errorf("expected Remark 'VIP Client', got %s", user.Remark)
		}
		if user.ExpireTime != targetExpireTime {
			t.Errorf("expected ExpireTime %d, got %d", targetExpireTime, user.ExpireTime)
		}
	})

	t.Run("CreateUser validates custom credentials and detects duplicates", func(t *testing.T) {
		existingUser := domain.User{
			ID:          1,
			Email:       "exist@example.com",
			UUID:        "11111111-1111-4111-8111-111111111111",
			SubToken:    "existingtoken123",
			InboundTags: "vless-reality",
		}
		repo := &mockUserRepo{users: []domain.User{existingUser}}
		mockXray := &mockXrayManager{}
		mockCfg := &mockConfigSynchronizer{}
		svc := NewUserService(repo, nil, nil, mockXray, mockCfg)

		// 1. Invalid UUID
		_, err := svc.CreateUser(context.Background(), CreateUserDTO{
			Email:       "u1@example.com",
			UUID:        "invalid-not-a-uuid",
			InboundTags: []string{"vless-reality"},
		})
		if err == nil {
			t.Errorf("expected error for invalid UUID, got nil")
		}

		// 2. Duplicate UUID
		_, err = svc.CreateUser(context.Background(), CreateUserDTO{
			Email:       "u2@example.com",
			UUID:        existingUser.UUID,
			InboundTags: []string{"vless-reality"},
		})
		if err == nil || !errors.Is(err, domain.ErrAlreadyExists) {
			t.Errorf("expected ErrAlreadyExists for duplicate UUID, got %v", err)
		}

		// 3. Short SubToken (<8 chars)
		_, err = svc.CreateUser(context.Background(), CreateUserDTO{
			Email:       "u3@example.com",
			SubToken:    "short",
			InboundTags: []string{"vless-reality"},
		})
		if err == nil {
			t.Errorf("expected error for short subToken, got nil")
		}

		// 4. Duplicate SubToken
		_, err = svc.CreateUser(context.Background(), CreateUserDTO{
			Email:       "u4@example.com",
			SubToken:    existingUser.SubToken,
			InboundTags: []string{"vless-reality"},
		})
		if err == nil || !errors.Is(err, domain.ErrAlreadyExists) {
			t.Errorf("expected ErrAlreadyExists for duplicate subToken, got %v", err)
		}
	})

	t.Run("UpdateUser modifies credentials, cascades SubRoute allowedUsers, and cleans old Xray identity", func(t *testing.T) {
		origUser := domain.User{
			ID:          10,
			Email:       "old-user@example.com",
			UUID:        "10101010-1010-4010-8010-101010101010",
			SubToken:    "oldtoken123456",
			Flow:        "",
			Remark:      "old remark",
			InboundTags: "vless-reality",
			Enabled:     true,
		}
		repo := &mockUserRepo{users: []domain.User{origUser}}

		subRoutesJSON := `[{"id":"sr1","name":"Route 1","routeId":1,"outboundTag":"direct","enabled":true,"allowedUsers":["old-user@example.com","other@example.com"]}]`
		inbRepo := &mockInboundRepo{
			inbounds: []domain.Inbound{
				{
					ID:            1,
					Tag:           "vless-reality",
					Protocol:      "vless",
					SubRoutesJson: subRoutesJSON,
					Enabled:       true,
				},
			},
		}

		mockXray := &mockXrayManager{}
		mockCfg := &mockConfigSynchronizer{}
		svc := NewUserService(repo, inbRepo, nil, mockXray, mockCfg)

		newUUID := "20202020-2020-4020-8020-202020202020"
		newToken := "newtoken654321"
		dto := domain.UpdateUserDTO{
			Email:       "new-user@example.com",
			UUID:        newUUID,
			SubToken:    newToken,
			Flow:        "none",
			Remark:      "new updated remark",
			InboundTags: []string{"vless-reality"},
			ExpireTime:  0, // Set to never expire
		}

		updated, err := svc.UpdateUser(context.Background(), 10, dto)
		if err != nil {
			t.Fatalf("UpdateUser failed: %v", err)
		}
		if updated.Email != "new-user@example.com" {
			t.Errorf("expected updated email new-user@example.com, got %s", updated.Email)
		}
		if updated.UUID != newUUID {
			t.Errorf("expected updated UUID %s, got %s", newUUID, updated.UUID)
		}
		if updated.SubToken != newToken {
			t.Errorf("expected updated SubToken %s, got %s", newToken, updated.SubToken)
		}
		if updated.Flow != "none" {
			t.Errorf("expected Flow 'none', got %s", updated.Flow)
		}
		if updated.Remark != "new updated remark" {
			t.Errorf("expected Remark 'new updated remark', got %s", updated.Remark)
		}

		// Verify XrayManager calls: must have called RemoveUser with old-user@example.com
		var foundRemoveOld, foundAddNew bool
		for _, c := range mockXray.calls {
			if c.op == "remove" && c.email == "old-user@example.com" && c.tag == "vless-reality" {
				foundRemoveOld = true
			}
			if c.op == "add" && c.email == "new-user@example.com" && c.tag == "vless-reality" {
				foundAddNew = true
			}
		}
		if !foundRemoveOld {
			t.Errorf("expected XrayManager.RemoveUser with old-user@example.com, got calls: %+v", mockXray.calls)
		}
		if !foundAddNew {
			t.Errorf("expected XrayManager.AddUser with new-user@example.com, got calls: %+v", mockXray.calls)
		}

		// Verify Inbounds SubRoute.AllowedUsers cascaded old-user -> new-user
		inb, _ := inbRepo.GetByID(context.Background(), 1)
		var routes []domain.SubRoute
		_ = json.Unmarshal([]byte(inb.SubRoutesJson), &routes)
		if len(routes) == 0 || len(routes[0].AllowedUsers) != 2 {
			t.Fatalf("unexpected routes in inbound: %+v", routes)
		}
		if routes[0].AllowedUsers[0] != "new-user@example.com" {
			t.Errorf("expected AllowedUsers[0] to be new-user@example.com, got %s", routes[0].AllowedUsers[0])
		}
	})

	t.Run("UpdateUser triggers Saga compensation when Xray AddUser fails after Email change", func(t *testing.T) {
		origUser := domain.User{
			ID:          20,
			Email:       "orig@example.com",
			UUID:        "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
			SubToken:    "origtoken123",
			InboundTags: "vless-reality",
			Enabled:     true,
		}
		repo := &mockUserRepo{users: []domain.User{origUser}}
		subRoutesJSON := `[{"id":"sr1","name":"Route 1","routeId":1,"outboundTag":"direct","enabled":true,"allowedUsers":["orig@example.com"]}]`
		inbRepo := &mockInboundRepo{
			inbounds: []domain.Inbound{
				{
					ID:            1,
					Tag:           "vless-reality",
					Protocol:      "vless",
					SubRoutesJson: subRoutesJSON,
					Enabled:       true,
				},
			},
		}

		mockXray := &mockXrayManager{
			failAddUserTag: "vless-reality",
			failAddUserErr: errors.New("simulated xray add error"),
		}
		mockCfg := &mockConfigSynchronizer{}
		svc := NewUserService(repo, inbRepo, nil, mockXray, mockCfg)

		dto := domain.UpdateUserDTO{
			Email:       "mutated@example.com",
			InboundTags: []string{"vless-reality"},
		}

		_, err := svc.UpdateUser(context.Background(), 20, dto)
		if err == nil {
			t.Fatalf("expected error from UpdateUser, got nil")
		}

		// 1. Verify User in repo was restored to orig@example.com
		restored, err := repo.GetByID(context.Background(), 20)
		if err != nil {
			t.Fatalf("get restored user failed: %v", err)
		}
		if restored.Email != "orig@example.com" {
			t.Errorf("expected user email rolled back to orig@example.com, got %s", restored.Email)
		}

		// 2. Verify SubRoute.AllowedUsers rolled back to orig@example.com
		inb, _ := inbRepo.GetByID(context.Background(), 1)
		var routes []domain.SubRoute
		_ = json.Unmarshal([]byte(inb.SubRoutesJson), &routes)
		if len(routes) == 0 || len(routes[0].AllowedUsers) == 0 || routes[0].AllowedUsers[0] != "orig@example.com" {
			t.Errorf("expected SubRoute AllowedUsers rolled back to orig@example.com, got: %+v", routes)
		}
	})
}

func TestUserService_IgnorableDynamicUserManagerErrors(t *testing.T) {
	t.Run("CreateUser ignores not a UserManager and does not support dynamic account operations", func(t *testing.T) {
		repo := &mockUserRepo{users: []domain.User{}}
		mockXray := &mockXrayManager{
			failAddUserTag: "socks-local",
			failAddUserErr: errors.New("handler error: proxy is not a UserManager"),
		}
		mockCfg := &mockConfigSynchronizer{}
		svc := NewUserService(repo, nil, nil, mockXray, mockCfg)

		dto := CreateUserDTO{
			Email:       "socks_user@example.com",
			InboundTags: []string{"vless-in", "socks-local"},
		}

		user, err := svc.CreateUser(context.Background(), dto)
		if err != nil {
			t.Fatalf("expected CreateUser to succeed ignoring not a UserManager error, got: %v", err)
		}
		if user == nil {
			t.Fatalf("expected created user not to be nil")
		}
	})

	t.Run("UpdateUser and DeleteUser ignore not a UserManager error on remove", func(t *testing.T) {
		origUser := domain.User{
			ID:          30,
			Email:       "socks_orig@example.com",
			UUID:        "33333333-3333-3333-3333-333333333333",
			InboundTags: "socks-local",
			Enabled:     true,
		}
		repo := &mockUserRepo{users: []domain.User{origUser}}
		mockXray := &mockXrayManager{
			failRemoveUserErr: errors.New("xray error: handler is not a usermanager"),
		}
		mockCfg := &mockConfigSynchronizer{}
		svc := NewUserService(repo, nil, nil, mockXray, mockCfg)

		// DeleteUser should succeed ignoring the remove error
		err := svc.DeleteUser(context.Background(), 30)
		if err != nil {
			t.Fatalf("expected DeleteUser to succeed ignoring not a usermanager error, got: %v", err)
		}
	})
}

type mockTicketRepoForUserTest struct {
	deletedUserIDs []uint
	deleteErr      error
}

func (m *mockTicketRepoForUserTest) Create(ctx context.Context, ticket *domain.Ticket) error {
	return nil
}
func (m *mockTicketRepoForUserTest) GetByCode(ctx context.Context, code string) (*domain.Ticket, error) {
	return nil, nil
}
func (m *mockTicketRepoForUserTest) ConsumeAtomic(ctx context.Context, code string) (*domain.Ticket, error) {
	return nil, nil
}
func (m *mockTicketRepoForUserTest) Delete(ctx context.Context, id uint) error { return nil }
func (m *mockTicketRepoForUserTest) DeleteByUserID(ctx context.Context, userID uint) error {
	if m.deleteErr != nil {
		return m.deleteErr
	}
	m.deletedUserIDs = append(m.deletedUserIDs, userID)
	return nil
}
func (m *mockTicketRepoForUserTest) CleanExpired(ctx context.Context) error { return nil }

type mockTrafficLogRepoForUserTest struct {
	logs       []domain.TrafficLog
	deleteErr  error
	deleteCall int
}

func (m *mockTrafficLogRepoForUserTest) RecordTraffic(ctx context.Context, userID uint, email string, upBytes, downBytes int64, date string) error {
	m.logs = append(m.logs, domain.TrafficLog{
		UserID:    userID,
		UserEmail: email,
		UpBytes:   upBytes,
		DownBytes: downBytes,
		Date:      date,
	})
	return nil
}
func (m *mockTrafficLogRepoForUserTest) GetHistoryByUserID(ctx context.Context, userID uint, days int) ([]domain.TrafficLog, error) {
	var out []domain.TrafficLog
	for _, l := range m.logs {
		if l.UserID == userID {
			out = append(out, l)
		}
	}
	return out, nil
}
func (m *mockTrafficLogRepoForUserTest) GetHistoryByEmail(ctx context.Context, email string, days int) ([]domain.TrafficLog, error) {
	var out []domain.TrafficLog
	for _, l := range m.logs {
		if l.UserEmail == email {
			out = append(out, l)
		}
	}
	return out, nil
}
func (m *mockTrafficLogRepoForUserTest) DeleteByUser(ctx context.Context, userID uint, email string) error {
	m.deleteCall++
	if m.deleteErr != nil {
		return m.deleteErr
	}
	filtered := m.logs[:0]
	for _, l := range m.logs {
		if l.UserID != userID && l.UserEmail != email {
			filtered = append(filtered, l)
		}
	}
	m.logs = filtered
	return nil
}
func (m *mockTrafficLogRepoForUserTest) PruneBefore(ctx context.Context, beforeDate string) error {
	return nil
}

func TestUserService_BatchOperationsSingleSaveConfigQuietly(t *testing.T) {
	ctx := context.Background()

	t.Run("BatchRenew calls SaveConfigQuietly exactly once", func(t *testing.T) {
		repo := &mockUserRepo{
			users: []domain.User{
				{ID: 1, Email: "u1@test.com", Remark: "vip1", Enabled: true, InboundTags: "vless-in"},
				{ID: 2, Email: "u2@test.com", Remark: "vip2", Enabled: true, InboundTags: "vless-in"},
				{ID: 3, Email: "u3@test.com", Remark: "vip3", Enabled: true, InboundTags: "vless-in"},
			},
		}
		mockCfg := &mockConfigSynchronizer{}
		svc := NewUserService(repo, nil, nil, &mockXrayManager{}, mockCfg)

		if err := svc.BatchRenew(ctx, []uint{1, 2, 3}, 15); err != nil {
			t.Fatalf("BatchRenew failed: %v", err)
		}
		if mockCfg.saveCalls != 1 {
			t.Fatalf("expected 1 SaveConfigQuietly call, got %d", mockCfg.saveCalls)
		}
		if mockCfg.syncCalls != 0 {
			t.Fatalf("expected 0 SyncUserToFile calls, got %d", mockCfg.syncCalls)
		}
		u1, _ := repo.GetByID(ctx, 1)
		if u1.Remark != "vip1" {
			t.Fatalf("expected Remark preserved on BatchRenew, got %q", u1.Remark)
		}
	})

	t.Run("BatchResetTraffic calls SaveConfigQuietly exactly once", func(t *testing.T) {
		repo := &mockUserRepo{
			users: []domain.User{
				{ID: 1, Email: "u1@test.com", UpBytes: 100, DownBytes: 200, Enabled: true, InboundTags: "vless-in"},
				{ID: 2, Email: "u2@test.com", UpBytes: 300, DownBytes: 400, Enabled: true, InboundTags: "vless-in"},
			},
		}
		mockCfg := &mockConfigSynchronizer{}
		svc := NewUserService(repo, nil, nil, &mockXrayManager{}, mockCfg)

		if err := svc.BatchResetTraffic(ctx, []uint{1, 2}); err != nil {
			t.Fatalf("BatchResetTraffic failed: %v", err)
		}
		if mockCfg.saveCalls != 1 {
			t.Fatalf("expected 1 SaveConfigQuietly call, got %d", mockCfg.saveCalls)
		}
		if mockCfg.syncCalls != 0 {
			t.Fatalf("expected 0 SyncUserToFile calls, got %d", mockCfg.syncCalls)
		}
		u2, _ := repo.GetByID(ctx, 2)
		if u2.UpBytes != 0 || u2.DownBytes != 0 {
			t.Fatalf("expected u2 traffic reset to 0, got up=%d down=%d", u2.UpBytes, u2.DownBytes)
		}
	})

	t.Run("BatchSetStatus calls SaveConfigQuietly exactly once", func(t *testing.T) {
		repo := &mockUserRepo{
			users: []domain.User{
				{ID: 1, Email: "u1@test.com", Enabled: true, InboundTags: "vless-in"},
				{ID: 2, Email: "u2@test.com", Enabled: true, InboundTags: "vless-in"},
			},
		}
		mockCfg := &mockConfigSynchronizer{}
		svc := NewUserService(repo, nil, nil, &mockXrayManager{}, mockCfg)

		if err := svc.BatchSetStatus(ctx, []uint{1, 2}, false); err != nil {
			t.Fatalf("BatchSetStatus failed: %v", err)
		}
		if mockCfg.saveCalls != 1 {
			t.Fatalf("expected 1 SaveConfigQuietly call, got %d", mockCfg.saveCalls)
		}
		if mockCfg.syncCalls != 0 {
			t.Fatalf("expected 0 SyncUserToFile calls, got %d", mockCfg.syncCalls)
		}
	})

	t.Run("BatchDelete removes users, cleans orphans, and calls SaveConfigQuietly once", func(t *testing.T) {
		repo := &mockUserRepo{
			users: []domain.User{
				{ID: 1, Email: "u1@test.com", Enabled: true, InboundTags: "vless-in"},
				{ID: 2, Email: "u2@test.com", Enabled: true, InboundTags: "vless-in"},
				{ID: 3, Email: "u3@test.com", Enabled: true, InboundTags: "vless-in"},
			},
		}
		ticketRepo := &mockTicketRepoForUserTest{}
		trafficRepo := &mockTrafficLogRepoForUserTest{
			logs: []domain.TrafficLog{
				{UserID: 1, UserEmail: "u1@test.com", UpBytes: 100, Date: "2026-11-12"},
				{UserID: 2, UserEmail: "u2@test.com", UpBytes: 200, Date: "2026-11-12"},
				{UserID: 3, UserEmail: "u3@test.com", UpBytes: 300, Date: "2026-11-12"},
			},
		}
		mockCfg := &mockConfigSynchronizer{}
		mockXray := &mockXrayManager{}
		svc := NewUserService(repo, nil, trafficRepo, mockXray, mockCfg).WithTicketRepo(ticketRepo)

		if err := svc.BatchDelete(ctx, []uint{1, 2}); err != nil {
			t.Fatalf("BatchDelete failed: %v", err)
		}
		if mockCfg.saveCalls != 1 {
			t.Fatalf("expected 1 SaveConfigQuietly call, got %d", mockCfg.saveCalls)
		}
		if mockCfg.syncCalls != 0 {
			t.Fatalf("expected 0 SyncUserToFile calls, got %d", mockCfg.syncCalls)
		}
		if len(repo.users) != 1 || repo.users[0].ID != 3 {
			t.Fatalf("expected only user 3 to remain, got %+v", repo.users)
		}
		if len(ticketRepo.deletedUserIDs) != 2 {
			t.Fatalf("expected ticketRepo.DeleteByUserID called for 2 users, got %+v", ticketRepo.deletedUserIDs)
		}
		if len(trafficRepo.logs) != 1 || trafficRepo.logs[0].UserEmail != "u3@test.com" {
			t.Fatalf("expected only u3 traffic log to remain, got %+v", trafficRepo.logs)
		}
	})

	t.Run("BatchDelete rolls back DB and Xray without cleaning orphans when SaveConfigQuietly fails", func(t *testing.T) {
		repo := &mockUserRepo{
			users: []domain.User{
				{ID: 1, Email: "u1@test.com", Enabled: true, InboundTags: "vless-in"},
				{ID: 2, Email: "u2@test.com", Enabled: true, InboundTags: "vless-in"},
			},
		}
		ticketRepo := &mockTicketRepoForUserTest{}
		trafficRepo := &mockTrafficLogRepoForUserTest{
			logs: []domain.TrafficLog{
				{UserID: 1, UserEmail: "u1@test.com", UpBytes: 100, Date: "2026-11-12"},
			},
		}
		mockCfg := &mockConfigSynchronizer{failSaveConfig: errors.New("disk full")}
		mockXray := &mockXrayManager{}
		svc := NewUserService(repo, nil, trafficRepo, mockXray, mockCfg).WithTicketRepo(ticketRepo)

		if err := svc.BatchDelete(ctx, []uint{1, 2}); err == nil {
			t.Fatal("expected BatchDelete to fail when SaveConfigQuietly fails")
		}
		if len(repo.users) != 2 {
			t.Fatalf("expected both users restored in DB after rollback, got %d", len(repo.users))
		}
		if len(ticketRepo.deletedUserIDs) != 0 || trafficRepo.deleteCall != 0 {
			t.Fatalf("expected orphans NOT cleaned when BatchDelete rolls back")
		}
	})
}

func TestUserService_DeleteUser_OrphanCleanupTolerance(t *testing.T) {
	ctx := context.Background()
	repo := &mockUserRepo{
		users: []domain.User{
			{ID: 7, Email: "orphan-warn@test.com", Enabled: true, InboundTags: "vless-in"},
		},
	}
	ticketRepo := &mockTicketRepoForUserTest{deleteErr: errors.New("ticket delete error")}
	trafficRepo := &mockTrafficLogRepoForUserTest{deleteErr: errors.New("traffic delete error")}
	mockCfg := &mockConfigSynchronizer{}

	svc := NewUserService(repo, nil, trafficRepo, &mockXrayManager{}, mockCfg).WithTicketRepo(ticketRepo)
	if err := svc.DeleteUser(ctx, 7); err != nil {
		t.Fatalf("expected DeleteUser to succeed even when orphan cleanup warns, got: %v", err)
	}
	if len(repo.users) != 0 {
		t.Fatalf("expected user 7 to remain deleted, got %+v", repo.users)
	}
}

func TestUserService_PureRemoteVsMixedSkipsMasterRecompile(t *testing.T) {
	ctx := context.Background()

	inbRepo := &mockInboundRepo{
		inbounds: []domain.Inbound{
			{ID: 1, NodeID: 0, Tag: "local-vless", Protocol: "vless", Port: 443, Enabled: true},
			{ID: 2, NodeID: 1, Tag: "remote-jp", Protocol: "vless", Port: 8443, Enabled: true},
			{ID: 3, NodeID: 2, Tag: "remote-sg", Protocol: "vless", Port: 9443, Enabled: true},
		},
	}
	userRepo := &mockUserRepo{}
	mockXray := &mockXrayManager{}
	mockCfg := &mockConfigSynchronizer{}
	svc := NewUserService(userRepo, inbRepo, nil, mockXray, mockCfg)

	// 1. Pure remote user: Create / Update (remote->remote) / ResetTraffic / ResetSubToken / Batch* / Delete must skip Master sync.
	remoteUser, err := svc.CreateUser(ctx, CreateUserDTO{
		Email:       "pure-remote@test.com",
		InboundTags: []string{"remote-jp"},
		TotalBytes:  1000,
	})
	if err != nil {
		t.Fatalf("CreateUser pure remote failed: %v", err)
	}
	if _, err := svc.UpdateUser(ctx, remoteUser.ID, domain.UpdateUserDTO{
		Email:       "pure-remote@test.com",
		InboundTags: []string{"remote-jp", "remote-sg"},
		Remark:      "remote-only",
		TotalBytes:  1000,
	}); err != nil {
		t.Fatalf("UpdateUser remote->remote failed: %v", err)
	}
	if err := svc.ResetTraffic(ctx, remoteUser.ID); err != nil {
		t.Fatalf("ResetTraffic pure remote failed: %v", err)
	}
	if _, err := svc.ResetSubToken(ctx, remoteUser.ID); err != nil {
		t.Fatalf("ResetSubToken pure remote failed: %v", err)
	}
	if err := svc.BatchRenew(ctx, []uint{remoteUser.ID}, 7); err != nil {
		t.Fatalf("BatchRenew pure remote failed: %v", err)
	}
	if err := svc.BatchSetStatus(ctx, []uint{remoteUser.ID}, false); err != nil {
		t.Fatalf("BatchSetStatus pure remote failed: %v", err)
	}
	if err := svc.BatchSetStatus(ctx, []uint{remoteUser.ID}, true); err != nil {
		t.Fatalf("BatchSetStatus re-enable pure remote failed: %v", err)
	}
	if err := svc.BatchResetTraffic(ctx, []uint{remoteUser.ID}); err != nil {
		t.Fatalf("BatchResetTraffic pure remote failed: %v", err)
	}
	mockCfg.mu.Lock()
	syncAfterRemote := mockCfg.syncCalls
	saveAfterRemote := mockCfg.saveCalls
	mockCfg.mu.Unlock()
	if syncAfterRemote != 0 || saveAfterRemote != 0 {
		t.Fatalf("expected 0 Master config sync/save calls for pure remote user, got sync=%d save=%d", syncAfterRemote, saveAfterRemote)
	}

	// 2. Migrating remote -> local must trigger Master sync.
	if _, err := svc.UpdateUser(ctx, remoteUser.ID, domain.UpdateUserDTO{
		Email:       "pure-remote@test.com",
		InboundTags: []string{"remote-jp", "local-vless"},
	}); err != nil {
		t.Fatalf("UpdateUser remote->mixed failed: %v", err)
	}
	mockCfg.mu.Lock()
	syncAfterMix := mockCfg.syncCalls
	mockCfg.mu.Unlock()
	if syncAfterMix != 1 {
		t.Fatalf("expected 1 Master sync when adding local inbound, got %d", syncAfterMix)
	}

	// 3. Migrating mixed -> pure remote must STILL trigger Master sync to remove user from Master config.
	if _, err := svc.UpdateUser(ctx, remoteUser.ID, domain.UpdateUserDTO{
		Email:       "pure-remote@test.com",
		InboundTags: []string{"remote-sg"},
	}); err != nil {
		t.Fatalf("UpdateUser mixed->remote failed: %v", err)
	}
	mockCfg.mu.Lock()
	syncAfterEvict := mockCfg.syncCalls
	mockCfg.mu.Unlock()
	if syncAfterEvict != 2 {
		t.Fatalf("expected 2 Master syncs when removing local inbound, got %d", syncAfterEvict)
	}

	// 4. Deleting now pure-remote user must skip Master sync.
	if err := svc.DeleteUser(ctx, remoteUser.ID); err != nil {
		t.Fatalf("DeleteUser pure remote failed: %v", err)
	}
	mockCfg.mu.Lock()
	syncAfterDeleteRemote := mockCfg.syncCalls
	mockCfg.mu.Unlock()
	if syncAfterDeleteRemote != 2 {
		t.Fatalf("expected syncCalls to remain 2 on pure-remote DeleteUser, got %d", syncAfterDeleteRemote)
	}

	// 5. Mixed user creation and BatchDelete must trigger Master sync.
	mixedUser, err := svc.CreateUser(ctx, CreateUserDTO{
		Email:       "mixed@test.com",
		InboundTags: []string{"local-vless", "remote-jp"},
	})
	if err != nil {
		t.Fatalf("CreateUser mixed failed: %v", err)
	}
	if err := svc.BatchDelete(ctx, []uint{mixedUser.ID}); err != nil {
		t.Fatalf("BatchDelete mixed failed: %v", err)
	}
	mockCfg.mu.Lock()
	finalSync := mockCfg.syncCalls
	finalSave := mockCfg.saveCalls
	mockCfg.mu.Unlock()
	if finalSync != 3 || finalSave != 1 {
		t.Fatalf("expected syncCalls=3 saveCalls=1 after mixed create & batch delete, got sync=%d save=%d", finalSync, finalSave)
	}
}

func TestCheckAndResetMonthlyTrafficAt_ShortMonthAndLeapYearClamping(t *testing.T) {
	ctx := context.Background()

	t.Run("non_leap_year_feb_28_clamps_29_and_31", func(t *testing.T) {
		repo := &mockUserRepo{
			users: []domain.User{
				{ID: 1, Email: "d29@test.com", ResetDay: 29, LastResetMonth: 202501, UpBytes: 100, DownBytes: 200, Enabled: true},
				{ID: 2, Email: "d31@test.com", ResetDay: 31, LastResetMonth: 202501, UpBytes: 300, DownBytes: 400, Enabled: true},
				{ID: 3, Email: "done@test.com", ResetDay: 31, LastResetMonth: 202502, UpBytes: 500, DownBytes: 600, Enabled: true},
			},
		}
		svc := NewUserService(repo, nil, nil, nil, nil)
		now := time.Date(2025, time.February, 28, 10, 0, 0, 0, time.UTC)
		if err := svc.CheckAndResetMonthlyTrafficAt(ctx, now); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		u1, _ := repo.GetByID(ctx, 1)
		if u1.UpBytes != 0 || u1.DownBytes != 0 || u1.LastResetMonth != 202502 {
			t.Fatalf("ResetDay=29 should reset on non-leap Feb 28, got %+v", u1)
		}
		u2, _ := repo.GetByID(ctx, 2)
		if u2.UpBytes != 0 || u2.DownBytes != 0 || u2.LastResetMonth != 202502 {
			t.Fatalf("ResetDay=31 should reset on non-leap Feb 28, got %+v", u2)
		}
		u3, _ := repo.GetByID(ctx, 3)
		if u3.UpBytes != 500 || u3.DownBytes != 600 {
			t.Fatalf("already reset user should remain untouched, got %+v", u3)
		}
	})

	t.Run("leap_year_feb_28_does_not_trigger_29_or_31_until_feb_29", func(t *testing.T) {
		repo := &mockUserRepo{
			users: []domain.User{
				{ID: 1, Email: "d28@test.com", ResetDay: 28, LastResetMonth: 202401, UpBytes: 100, DownBytes: 100, Enabled: true},
				{ID: 2, Email: "d29@test.com", ResetDay: 29, LastResetMonth: 202401, UpBytes: 200, DownBytes: 200, Enabled: true},
				{ID: 3, Email: "d31@test.com", ResetDay: 31, LastResetMonth: 202401, UpBytes: 300, DownBytes: 300, Enabled: true},
			},
		}
		svc := NewUserService(repo, nil, nil, nil, nil)

		feb28 := time.Date(2024, time.February, 28, 12, 0, 0, 0, time.UTC)
		if err := svc.CheckAndResetMonthlyTrafficAt(ctx, feb28); err != nil {
			t.Fatalf("unexpected error on feb28: %v", err)
		}
		if u1, _ := repo.GetByID(ctx, 1); u1.UpBytes != 0 || u1.LastResetMonth != 202402 {
			t.Fatalf("ResetDay=28 should reset on leap Feb 28, got %+v", u1)
		}
		if u2, _ := repo.GetByID(ctx, 2); u2.UpBytes != 200 || u2.LastResetMonth != 202401 {
			t.Fatalf("ResetDay=29 must NOT reset on leap Feb 28, got %+v", u2)
		}
		if u3, _ := repo.GetByID(ctx, 3); u3.UpBytes != 300 || u3.LastResetMonth != 202401 {
			t.Fatalf("ResetDay=31 must NOT reset on leap Feb 28, got %+v", u3)
		}

		feb29 := time.Date(2024, time.February, 29, 0, 5, 0, 0, time.UTC)
		if err := svc.CheckAndResetMonthlyTrafficAt(ctx, feb29); err != nil {
			t.Fatalf("unexpected error on feb29: %v", err)
		}
		if u2, _ := repo.GetByID(ctx, 2); u2.UpBytes != 0 || u2.DownBytes != 0 || u2.LastResetMonth != 202402 {
			t.Fatalf("ResetDay=29 should reset on leap Feb 29, got %+v", u2)
		}
		if u3, _ := repo.GetByID(ctx, 3); u3.UpBytes != 0 || u3.DownBytes != 0 || u3.LastResetMonth != 202402 {
			t.Fatalf("ResetDay=31 should reset on leap Feb 29, got %+v", u3)
		}
	})

	t.Run("thirty_day_month_clamps_31_to_30", func(t *testing.T) {
		repo := &mockUserRepo{
			users: []domain.User{
				{ID: 1, Email: "d31@test.com", ResetDay: 31, LastResetMonth: 202503, UpBytes: 700, DownBytes: 800, Enabled: true},
			},
		}
		svc := NewUserService(repo, nil, nil, nil, nil)
		apr29 := time.Date(2025, time.April, 29, 23, 59, 0, 0, time.UTC)
		if err := svc.CheckAndResetMonthlyTrafficAt(ctx, apr29); err != nil {
			t.Fatalf("unexpected error on apr29: %v", err)
		}
		if u1, _ := repo.GetByID(ctx, 1); u1.UpBytes != 700 || u1.LastResetMonth != 202503 {
			t.Fatalf("ResetDay=31 must NOT reset on Apr 29, got %+v", u1)
		}

		apr30 := time.Date(2025, time.April, 30, 0, 0, 0, 0, time.UTC)
		if err := svc.CheckAndResetMonthlyTrafficAt(ctx, apr30); err != nil {
			t.Fatalf("unexpected error on apr30: %v", err)
		}
		if u1, _ := repo.GetByID(ctx, 1); u1.UpBytes != 0 || u1.DownBytes != 0 || u1.LastResetMonth != 202504 {
			t.Fatalf("ResetDay=31 should reset on Apr 30, got %+v", u1)
		}
	})
}

type fakeUserSvcHandlerServer struct {
	proto.UnimplementedHandlerServiceServer
	mu        sync.Mutex
	localTags map[string]bool
	calls     []grpcAlterInboundCall
}

type grpcAlterInboundCall struct {
	tag    string
	opType string
}

func (s *fakeUserSvcHandlerServer) AlterInbound(ctx context.Context, req *proto.AlterInboundRequest) (*proto.AlterInboundResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, grpcAlterInboundCall{
		tag:    req.GetTag(),
		opType: req.GetOperation().GetType(),
	})
	if !s.localTags[req.GetTag()] {
		return nil, status.Errorf(codes.Unknown, "app/proxyman/command: failed to get handler: handler not found: %s", req.GetTag())
	}
	return &proto.AlterInboundResponse{}, nil
}

func (s *fakeUserSvcHandlerServer) resetCalls() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = nil
}

func (s *fakeUserSvcHandlerServer) snapshotCalls() []grpcAlterInboundCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]grpcAlterInboundCall, len(s.calls))
	copy(out, s.calls)
	return out
}

func startFakeUserSvcHandler(t *testing.T, localTags map[string]bool) (*xray.GRPCClient, *fakeUserSvcHandlerServer) {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen failed: %v", err)
	}
	srv := grpc.NewServer()
	fake := &fakeUserSvcHandlerServer{localTags: localTags}
	proto.RegisterHandlerServiceServer(srv, fake)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)

	grpcClient := xray.NewGRPCClient(lis.Addr().String())
	t.Cleanup(func() { _ = grpcClient.Close() })
	return grpcClient, fake
}

type errOverrideInboundRepo struct {
	*mockInboundRepo
	errs map[string]error
}

func (r *errOverrideInboundRepo) GetByTag(ctx context.Context, tag string) (*domain.Inbound, error) {
	if err, ok := r.errs[tag]; ok {
		return nil, err
	}
	return r.mockInboundRepo.GetByTag(ctx, tag)
}

func TestUserService_CreateUser_ValidatesInboundExistence(t *testing.T) {
	ctx := context.Background()
	inbRepo := &mockInboundRepo{
		inbounds: []domain.Inbound{
			{ID: 1, NodeID: 0, Tag: "local-vless", Protocol: "vless", Port: 443, Enabled: true},
		},
	}

	t.Run("nonexistent tag returns ErrNotFound and does not persist user", func(t *testing.T) {
		grpcClient, fake := startFakeUserSvcHandler(t, map[string]bool{"local-vless": true})
		mgr := xray.NewManager(grpcClient, nil, nil, inbRepo)
		userRepo := &mockUserRepo{}
		svc := NewUserService(userRepo, inbRepo, nil, mgr, nil)

		_, err := svc.CreateUser(ctx, CreateUserDTO{
			Email:       "ghost@test.com",
			InboundTags: []string{"local-vless", "missing-tag"},
		})
		if !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("expected domain.ErrNotFound, got: %v", err)
		}
		if len(userRepo.users) != 0 {
			t.Fatalf("expected user not persisted in DB, got %+v", userRepo.users)
		}
		if calls := fake.snapshotCalls(); len(calls) != 0 {
			t.Fatalf("expected 0 gRPC calls when validation fails, got %+v", calls)
		}
	})

	t.Run("repo error fails closed and does not persist user", func(t *testing.T) {
		dbErr := errors.New("sqlite busy")
		errInbRepo := &errOverrideInboundRepo{
			mockInboundRepo: inbRepo,
			errs:            map[string]error{"local-vless": dbErr},
		}
		userRepo := &mockUserRepo{}
		svc := NewUserService(userRepo, errInbRepo, nil, nil, nil)

		_, err := svc.CreateUser(ctx, CreateUserDTO{
			Email:       "dberr@test.com",
			InboundTags: []string{"local-vless"},
		})
		if !errors.Is(err, dbErr) {
			t.Fatalf("expected repo error %v, got: %v", dbErr, err)
		}
		if len(userRepo.users) != 0 {
			t.Fatalf("expected user not persisted in DB, got %+v", userRepo.users)
		}
	})
}

func TestUserService_BatchSetStatus_OrphanAndDisabledInbounds(t *testing.T) {
	ctx := context.Background()

	t.Run("mixed orphan and valid local inbound prunes orphan on disable and adds only valid on enable", func(t *testing.T) {
		inbRepo := &mockInboundRepo{
			inbounds: []domain.Inbound{
				{ID: 1, NodeID: 0, Tag: "local-vless", Protocol: "vless", Port: 443, Enabled: true},
			},
		}
		grpcClient, fake := startFakeUserSvcHandler(t, map[string]bool{"local-vless": true})
		mgr := xray.NewManager(grpcClient, nil, nil, inbRepo)
		userRepo := &mockUserRepo{
			users: []domain.User{
				{
					ID:          1,
					UUID:        "11111111-2222-3333-4444-555555555551",
					Email:       "mixed-orphan@test.com",
					InboundTag:  "tr-direct",
					InboundTags: "tr-direct,local-vless",
					Enabled:     true,
				},
			},
		}
		svc := NewUserService(userRepo, inbRepo, nil, mgr, nil)

		if err := svc.BatchSetStatus(ctx, []uint{1}, false); err != nil {
			t.Fatalf("BatchSetStatus(false) failed: %v", err)
		}
		fake.resetCalls()
		if err := svc.BatchSetStatus(ctx, []uint{1}, true); err != nil {
			t.Fatalf("BatchSetStatus(true) failed: %v", err)
		}

		u, _ := userRepo.GetByID(ctx, 1)
		if !u.Enabled || u.InboundTags != "local-vless" || u.InboundTag != "local-vless" {
			t.Fatalf("expected Enabled=true InboundTags=local-vless InboundTag=local-vless, got %+v", u)
		}

		var addTags []string
		for _, c := range fake.snapshotCalls() {
			if c.tag != "local-vless" {
				t.Fatalf("unexpected gRPC call for non-valid tag: %+v", c)
			}
			if c.opType == proto.TypeAddUserOperation {
				addTags = append(addTags, c.tag)
			}
		}
		if len(addTags) != 1 || addTags[0] != "local-vless" {
			t.Fatalf("expected AddUser gRPC call ONLY for local-vless, got %v (all=%+v)", addTags, fake.snapshotCalls())
		}
	})

	t.Run("disabled local inbound plus valid local inbound skips disabled gRPC calls", func(t *testing.T) {
		inbRepo := &mockInboundRepo{
			inbounds: []domain.Inbound{
				{ID: 1, NodeID: 0, Tag: "disabled-local", Protocol: "vless", Port: 444, Enabled: false},
				{ID: 2, NodeID: 0, Tag: "local-vless", Protocol: "vless", Port: 443, Enabled: true},
			},
		}
		grpcClient, fake := startFakeUserSvcHandler(t, map[string]bool{"local-vless": true})
		mgr := xray.NewManager(grpcClient, nil, nil, inbRepo)
		userRepo := &mockUserRepo{
			users: []domain.User{
				{
					ID:          1,
					UUID:        "11111111-2222-3333-4444-555555555555",
					Email:       "disabled-inb@test.com",
					InboundTag:  "disabled-local",
					InboundTags: "disabled-local,local-vless",
					Enabled:     true,
				},
			},
		}
		svc := NewUserService(userRepo, inbRepo, nil, mgr, nil)

		if err := svc.BatchSetStatus(ctx, []uint{1}, false); err != nil {
			t.Fatalf("BatchSetStatus(false) failed: %v", err)
		}
		if err := svc.BatchSetStatus(ctx, []uint{1}, true); err != nil {
			t.Fatalf("BatchSetStatus(true) failed: %v", err)
		}

		u, _ := userRepo.GetByID(ctx, 1)
		if !u.Enabled || u.InboundTags != "disabled-local,local-vless" {
			t.Fatalf("expected disabled inbound retained and user enabled, got %+v", u)
		}

		var addTags []string
		for _, c := range fake.snapshotCalls() {
			if c.tag == "disabled-local" {
				t.Fatalf("expected 0 gRPC calls for disabled-local, got %+v", fake.snapshotCalls())
			}
			if c.tag != "local-vless" {
				t.Fatalf("unexpected gRPC tag %s, all=%+v", c.tag, fake.snapshotCalls())
			}
			if c.opType == proto.TypeAddUserOperation {
				addTags = append(addTags, c.tag)
			}
		}
		if len(addTags) != 1 || addTags[0] != "local-vless" {
			t.Fatalf("expected AddUser gRPC call ONLY for local-vless, got %v (all=%+v)", addTags, fake.snapshotCalls())
		}
	})
}

func TestUserService_SetUserEnabled_OrphanedTagsClearedAndHealed(t *testing.T) {
	ctx := context.Background()
	inbRepo := &mockInboundRepo{
		inbounds: []domain.Inbound{
			{ID: 1, NodeID: 0, Tag: "local-vless", Protocol: "vless", Port: 443, Enabled: true},
		},
	}

	t.Run("only orphan tag is pruned to empty strings and not restored by preserveUserUpdateDTO", func(t *testing.T) {
		grpcClient, fake := startFakeUserSvcHandler(t, map[string]bool{"local-vless": true})
		mgr := xray.NewManager(grpcClient, nil, nil, inbRepo)
		userRepo := &mockUserRepo{
			users: []domain.User{
				{
					ID:          1,
					UUID:        "11111111-2222-3333-4444-555555555552",
					Email:       "only-orphan@test.com",
					InboundTag:  "tr-direct",
					InboundTags: "tr-direct",
					Enabled:     true,
				},
			},
		}
		svc := NewUserService(userRepo, inbRepo, nil, mgr, nil)

		if err := svc.BatchSetStatus(ctx, []uint{1}, false); err != nil {
			t.Fatalf("BatchSetStatus(false) failed: %v", err)
		}
		uAfterDisable, _ := userRepo.GetByID(ctx, 1)
		if uAfterDisable.Enabled || uAfterDisable.InboundTags != "" || uAfterDisable.InboundTag != "" {
			t.Fatalf("expected orphan cleared on disable, got %+v", uAfterDisable)
		}

		updated, err := svc.SetUserEnabled(ctx, 1, true)
		if err != nil {
			t.Fatalf("SetUserEnabled(true) failed: %v", err)
		}
		if !updated.Enabled || updated.InboundTags != "" || updated.InboundTag != "" {
			t.Fatalf("expected Enabled=true and empty tags, got %+v", updated)
		}
		uAfterEnable, _ := userRepo.GetByID(ctx, 1)
		if !uAfterEnable.Enabled || uAfterEnable.InboundTags != "" || uAfterEnable.InboundTag != "" {
			t.Fatalf("expected DB Enabled=true and empty tags, got %+v", uAfterEnable)
		}
		if calls := fake.snapshotCalls(); len(calls) != 0 {
			t.Fatalf("expected 0 gRPC calls for orphan-only user, got %+v", calls)
		}
	})

	t.Run("hidden stale legacy InboundTag is healed to valid tag", func(t *testing.T) {
		grpcClient, fake := startFakeUserSvcHandler(t, map[string]bool{"local-vless": true})
		mgr := xray.NewManager(grpcClient, nil, nil, inbRepo)
		userRepo := &mockUserRepo{
			users: []domain.User{
				{
					ID:          1,
					UUID:        "11111111-2222-3333-4444-555555555553",
					Email:       "legacy-stale@test.com",
					InboundTag:  "tr-direct",
					InboundTags: "local-vless",
					Enabled:     false,
				},
			},
		}
		svc := NewUserService(userRepo, inbRepo, nil, mgr, nil)

		updated, err := svc.SetUserEnabled(ctx, 1, true)
		if err != nil {
			t.Fatalf("SetUserEnabled(true) failed: %v", err)
		}
		if !updated.Enabled || updated.InboundTags != "local-vless" || updated.InboundTag != "local-vless" {
			t.Fatalf("expected healed InboundTag=local-vless, got %+v", updated)
		}
		uDB, _ := userRepo.GetByID(ctx, 1)
		if !uDB.Enabled || uDB.InboundTags != "local-vless" || uDB.InboundTag != "local-vless" {
			t.Fatalf("expected DB healed InboundTag=local-vless, got %+v", uDB)
		}
		for _, c := range fake.snapshotCalls() {
			if c.tag != "local-vless" {
				t.Fatalf("unexpected gRPC call for stale legacy tag: %+v", c)
			}
		}
	})
}

func TestUserService_UpdateUser_RejectsNewNonexistentTagAndRepoErrors(t *testing.T) {
	ctx := context.Background()
	inbRepo := &mockInboundRepo{
		inbounds: []domain.Inbound{
			{ID: 1, NodeID: 0, Tag: "local-vless", Protocol: "vless", Port: 443, Enabled: true},
		},
	}

	t.Run("brand-new nonexistent tag returns ErrNotFound and leaves DB unchanged", func(t *testing.T) {
		grpcClient, fake := startFakeUserSvcHandler(t, map[string]bool{"local-vless": true})
		mgr := xray.NewManager(grpcClient, nil, nil, inbRepo)
		userRepo := &mockUserRepo{
			users: []domain.User{
				{
					ID:          1,
					UUID:        "11111111-2222-3333-4444-555555555554",
					Email:       "typo@test.com",
					InboundTag:  "local-vless",
					InboundTags: "local-vless",
					Remark:      "orig",
					Enabled:     true,
				},
			},
		}
		svc := NewUserService(userRepo, inbRepo, nil, mgr, nil)

		_, err := svc.UpdateUser(ctx, 1, domain.UpdateUserDTO{
			Remark:      "should-not-persist",
			InboundTags: []string{"local-vless", "typo-tag"},
			InboundTag:  "local-vless",
		})
		if !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("expected domain.ErrNotFound for new typo-tag, got: %v", err)
		}
		uDB, _ := userRepo.GetByID(ctx, 1)
		if uDB.Remark != "orig" || uDB.InboundTags != "local-vless" || uDB.InboundTag != "local-vless" {
			t.Fatalf("expected DB unchanged after rejected update, got %+v", uDB)
		}
		if calls := fake.snapshotCalls(); len(calls) != 0 {
			t.Fatalf("expected 0 gRPC calls when update rejected, got %+v", calls)
		}
	})

	t.Run("repo error fails closed and does not prune existing tag", func(t *testing.T) {
		dbErr := errors.New("sqlite timeout")
		errInbRepo := &errOverrideInboundRepo{
			mockInboundRepo: inbRepo,
			errs:            map[string]error{"old-tag": dbErr},
		}
		userRepo := &mockUserRepo{
			users: []domain.User{
				{
					ID:          1,
					Email:       "failclosed@test.com",
					InboundTag:  "old-tag",
					InboundTags: "old-tag,local-vless",
					Enabled:     true,
				},
			},
		}
		svc := NewUserService(userRepo, errInbRepo, nil, nil, nil)

		_, err := svc.SetUserEnabled(ctx, 1, false)
		if !errors.Is(err, dbErr) {
			t.Fatalf("expected repo error %v, got: %v", dbErr, err)
		}
		uDB, _ := userRepo.GetByID(ctx, 1)
		if !uDB.Enabled || uDB.InboundTags != "old-tag,local-vless" || uDB.InboundTag != "old-tag" {
			t.Fatalf("expected DB untouched on repo error, got %+v", uDB)
		}
	})
}



