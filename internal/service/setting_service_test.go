package service

import (
	"context"
	"errors"
	"testing"

	"panel/internal/domain"
)

type failingSettingRepo struct {
	mockSettingRepo
	setErr error
}

func (f *failingSettingRepo) Set(ctx context.Context, key, value string) error {
	if f.setErr != nil {
		return f.setErr
	}
	return f.mockSettingRepo.Set(ctx, key, value)
}

type mockSettingRepo struct {
	data map[string]string
}

func (m *mockSettingRepo) Get(ctx context.Context, key string) (string, error) {
	if v, ok := m.data[key]; ok {
		return v, nil
	}
	return "", domain.ErrNotFound
}

func (m *mockSettingRepo) Set(ctx context.Context, key, value string) error {
	m.data[key] = value
	return nil
}

func (m *mockSettingRepo) GetAll(ctx context.Context) (map[string]string, error) {
	cp := make(map[string]string)
	for k, v := range m.data {
		cp[k] = v
	}
	return cp, nil
}

type mockSettingReloader struct {
	configPath string
	binPath    string
}

func (m *mockSettingReloader) UpdateConfig(configPath, binPath string) {
	m.configPath = configPath
	m.binPath = binPath
}

type mockSupervisorReloader struct {
	serviceName string
	binPath     string
}

func (m *mockSupervisorReloader) UpdateConfig(serviceName, binPath string) {
	m.serviceName = serviceName
	m.binPath = binPath
}

type mockBotReloader struct {
	token   string
	chatID  int64
	sentMsg string
}

func (m *mockBotReloader) UpdateConfig(token string, adminChatID int64) error {
	m.token = token
	m.chatID = adminChatID
	return nil
}

func (m *mockBotReloader) SendMessage(ctx context.Context, text string) error {
	m.sentMsg = text
	return nil
}

type mockLogLevelSetter struct {
	level string
}

func (m *mockLogLevelSetter) SetLogLevel(lvl string) {
	m.level = lvl
}

func (m *mockLogLevelSetter) GetLogLevel() string {
	return m.level
}

type mockConfigRecompiler struct {
	recompiled bool
	remark     string
}

func (m *mockConfigRecompiler) RecompileAndApply(ctx context.Context, remark string) error {
	m.recompiled = true
	m.remark = remark
	return nil
}

func TestSettingService_GetAll_HidesJWTSecret(t *testing.T) {
	repo := &mockSettingRepo{data: map[string]string{
		"jwt_secret": "sensitive-jwt",
		"site_name":  "MyPanel",
	}}
	svc := NewSettingService(repo, nil, nil, nil)

	settings, err := svc.GetAllSettings(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, exists := settings["jwt_secret"]; exists {
		t.Errorf("expected jwt_secret to be stripped from settings")
	}
	if settings["site_name"] != "MyPanel" {
		t.Errorf("expected site_name to be MyPanel, got %s", settings["site_name"])
	}
}

func TestSettingService_UpdateSettings_ReloadsComponents(t *testing.T) {
	repo := &mockSettingRepo{data: make(map[string]string)}
	configMgr := &mockSettingReloader{}
	supervisor := &mockSupervisorReloader{}
	bot := &mockBotReloader{}

	svc := NewSettingService(repo, configMgr, supervisor, bot)

	body := map[string]interface{}{
		"site_name":         "NewPanel",
		"jwt_secret":        "new-secret-should-be-ignored",
		"xray_config_path":  "/etc/xray/config.json",
		"xray_bin_path":     "/usr/local/bin/xray",
		"xray_service_name": "xray.service",
		"tg_bot_token":      "123456:ABC-DEF",
		"tg_admin_chat_id":  "987654321",
	}

	if err := svc.UpdateSettings(context.Background(), body, "127.0.0.1"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if repo.data["site_name"] != "NewPanel" {
		t.Errorf("expected site_name updated, got %s", repo.data["site_name"])
	}
	if _, exists := repo.data["jwt_secret"]; exists {
		t.Errorf("expected jwt_secret not to be updated via general settings")
	}

	if configMgr.configPath != "" || configMgr.binPath != "" {
		t.Errorf("core paths must be read-only at runtime; configMgr must NOT be updated: %+v", configMgr)
	}
	if supervisor.serviceName != "" || supervisor.binPath != "" {
		t.Errorf("core paths must be read-only at runtime; supervisor must NOT be updated: %+v", supervisor)
	}
	for _, roKey := range []string{"xray_config_path", "xray_bin_path", "xray_service_name", "xray_geodata_dir"} {
		if _, exists := repo.data[roKey]; exists {
			t.Errorf("expected read-only key %s not to be persisted via UpdateSettings", roKey)
		}
	}
	if bot.token != "123456:ABC-DEF" || bot.chatID != 987654321 {
		t.Errorf("bot not reloaded properly: %+v", bot)
	}

	// Test Telegram
	if err := svc.TestTelegram(context.Background()); err != nil {
		t.Fatalf("TestTelegram failed: %v", err)
	}
	if bot.sentMsg == "" {
		t.Errorf("expected test message to be sent")
	}
}

func TestSettingService_GetAll_DefaultLogLevel(t *testing.T) {
	// Case 1: No log level in repo, no setter -> defaults to "warning"
	repo := &mockSettingRepo{data: map[string]string{}}
	svc := NewSettingService(repo, nil, nil, nil)

	settings, err := svc.GetAllSettings(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if settings["xray_log_level"] != "warning" {
		t.Errorf("expected default xray_log_level 'warning', got %s", settings["xray_log_level"])
	}

	// Case 2: Setter provides current level
	setter := &mockLogLevelSetter{level: "debug"}
	svc = NewSettingService(repo, nil, nil, nil).WithLogLevelSetter(setter)
	settings, err = svc.GetAllSettings(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if settings["xray_log_level"] != "debug" {
		t.Errorf("expected xray_log_level 'debug' from setter, got %s", settings["xray_log_level"])
	}

	// Case 3: Repo already has log level
	repo.data["xray_log_level"] = "error"
	settings, err = svc.GetAllSettings(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if settings["xray_log_level"] != "error" {
		t.Errorf("expected xray_log_level 'error' from repo, got %s", settings["xray_log_level"])
	}
}

func TestSettingService_UpdateSettings_LogLevel(t *testing.T) {
	repo := &mockSettingRepo{data: map[string]string{}}
	setter := &mockLogLevelSetter{level: "warning"}
	recompiler := &mockConfigRecompiler{}

	svc := NewSettingService(repo, nil, nil, nil).
		WithLogLevelSetter(setter).
		WithRecompiler(recompiler)

	body := map[string]interface{}{
		"xray_log_level": "info",
	}

	if err := svc.UpdateSettings(context.Background(), body, "127.0.0.1"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if repo.data["xray_log_level"] != "info" {
		t.Errorf("expected repo xray_log_level 'info', got %s", repo.data["xray_log_level"])
	}
	if setter.level != "info" {
		t.Errorf("expected setter level 'info', got %s", setter.level)
	}
	if !recompiler.recompiled {
		t.Errorf("expected recompiler to be triggered on log level change")
	}

	// Re-updating with the same level should not trigger recompile
	recompiler.recompiled = false
	if err := svc.UpdateSettings(context.Background(), body, "127.0.0.1"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if recompiler.recompiled {
		t.Errorf("expected recompiler NOT to be triggered when log level is unchanged")
	}

	// Updating with alias "warn" when setter is "warning" should normalize and not trigger recompile
	setter.level = "warning"
	recompiler.recompiled = false
	warnBody := map[string]interface{}{
		"xray_log_level": "warn",
	}
	if err := svc.UpdateSettings(context.Background(), warnBody, "127.0.0.1"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if repo.data["xray_log_level"] != "warning" {
		t.Errorf("expected repo xray_log_level normalized to 'warning', got %s", repo.data["xray_log_level"])
	}
	if recompiler.recompiled {
		t.Errorf("expected recompiler NOT to be triggered for alias 'warn' when already 'warning'")
	}
}

func TestSettingService_MasksBotTokenAndReturnsPersistErrors(t *testing.T) {
	repo := &mockSettingRepo{data: map[string]string{
		"tg_bot_token":     "123456:REAL-SECRET-TOKEN",
		"tg_admin_chat_id": "999888",
	}}
	bot := &mockBotReloader{}
	svc := NewSettingService(repo, nil, nil, bot)

	// 1. GetAllSettings must mask tg_bot_token
	got, err := svc.GetAllSettings(context.Background())
	if err != nil {
		t.Fatalf("GetAllSettings failed: %v", err)
	}
	if got["tg_bot_token"] != "********" {
		t.Fatalf("expected masked tg_bot_token '********', got %q", got["tg_bot_token"])
	}

	// 2. Updating with placeholder "********" must preserve original token in DB and bot
	if err := svc.UpdateSettings(context.Background(), map[string]interface{}{
		"tg_bot_token":     "********",
		"tg_admin_chat_id": "111222",
	}, "127.0.0.1"); err != nil {
		t.Fatalf("UpdateSettings with masked token failed: %v", err)
	}
	if repo.data["tg_bot_token"] != "123456:REAL-SECRET-TOKEN" {
		t.Fatalf("expected original tg_bot_token preserved, got %q", repo.data["tg_bot_token"])
	}
	if bot.token != "123456:REAL-SECRET-TOKEN" || bot.chatID != 111222 {
		t.Fatalf("expected bot reloaded with real token and new chatID, got token=%q chatID=%d", bot.token, bot.chatID)
	}

	// 3. Updating with empty string clears token
	if err := svc.UpdateSettings(context.Background(), map[string]interface{}{
		"tg_bot_token": "",
	}, "127.0.0.1"); err != nil {
		t.Fatalf("UpdateSettings clear token failed: %v", err)
	}
	if repo.data["tg_bot_token"] != "" {
		t.Fatalf("expected empty tg_bot_token, got %q", repo.data["tg_bot_token"])
	}

	// 4. Persist error must NOT be swallowed
	failRepo := &failingSettingRepo{
		mockSettingRepo: mockSettingRepo{data: map[string]string{}},
		setErr:          errors.New("sqlite read-only"),
	}
	failSvc := NewSettingService(failRepo, nil, nil, nil)
	if err := failSvc.UpdateSettings(context.Background(), map[string]interface{}{"site_name": "test"}, "127.0.0.1"); err == nil {
		t.Fatalf("expected UpdateSettings to return repo Set error")
	}

	// 5. WithCorePaths injects effective startup paths and legacy_path_keys, overriding stale DB entries
	repoWithStale := &mockSettingRepo{data: map[string]string{
		"xray_bin_path":    "/stale/xray",
		"xray_config_path": "/stale/config.json",
	}}
	coreSvc := NewSettingService(repoWithStale, nil, nil, nil).WithCorePaths(CorePathSettings{
		XrayBinPath:     "/active/xray",
		XrayConfigPath:  "/active/config.json",
		XrayServiceName: "xray.service",
		XrayGeoDataDir:  "/active/geodata",
		LegacyPathKeys:  []string{"xray_bin_path", "xray_geodata_dir"},
	})
	all, err := coreSvc.GetAllSettings(context.Background())
	if err != nil {
		t.Fatalf("GetAllSettings with core paths failed: %v", err)
	}
	if all["xray_bin_path"] != "/active/xray" || all["xray_config_path"] != "/active/config.json" ||
		all["xray_service_name"] != "xray.service" || all["xray_geodata_dir"] != "/active/geodata" {
		t.Fatalf("expected active core paths injected, got %+v", all)
	}
	if all["legacy_path_keys"] != "xray_bin_path,xray_geodata_dir" {
		t.Fatalf("expected legacy_path_keys 'xray_bin_path,xray_geodata_dir', got %q", all["legacy_path_keys"])
	}
}

func TestSettingService_BackupSettingsValidationAndReadOnlyKeys(t *testing.T) {
	repo := &mockSettingRepo{data: map[string]string{
		domain.SettingBackupLastSentAt: "2026-12-04T00:00:00Z",
		domain.SettingBackupLastError:  "",
		domain.SettingBackupLastSize:   "12345",
	}}
	svc := NewSettingService(repo, nil, nil, nil)

	// Defaults when unset
	all, err := svc.GetAllSettings(context.Background())
	if err != nil {
		t.Fatalf("GetAllSettings failed: %v", err)
	}
	if all[domain.SettingBackupTGEnabled] != "false" {
		t.Fatalf("expected default backup_tg_enabled='false', got %q", all[domain.SettingBackupTGEnabled])
	}
	if all[domain.SettingBackupTGIntervalHours] != "24" {
		t.Fatalf("expected default backup_tg_interval_hours='24', got %q", all[domain.SettingBackupTGIntervalHours])
	}

	// Valid updates + read-only backup status keys must be ignored
	err = svc.UpdateSettings(context.Background(), map[string]interface{}{
		domain.SettingBackupTGEnabled:       true,
		domain.SettingBackupTGIntervalHours: float64(12),
		domain.SettingBackupLastSentAt:      "tampered",
		domain.SettingBackupLastError:       "tampered",
		domain.SettingBackupLastSize:        "999999",
	}, "127.0.0.1")
	if err != nil {
		t.Fatalf("valid backup settings update failed: %v", err)
	}
	if repo.data[domain.SettingBackupTGEnabled] != "true" {
		t.Fatalf("expected backup_tg_enabled='true', got %q", repo.data[domain.SettingBackupTGEnabled])
	}
	if repo.data[domain.SettingBackupTGIntervalHours] != "12" {
		t.Fatalf("expected backup_tg_interval_hours='12', got %q", repo.data[domain.SettingBackupTGIntervalHours])
	}
	if repo.data[domain.SettingBackupLastSentAt] != "2026-12-04T00:00:00Z" ||
		repo.data[domain.SettingBackupLastError] != "" ||
		repo.data[domain.SettingBackupLastSize] != "12345" {
		t.Fatalf("expected read-only backup status keys to remain untouched, got %+v", repo.data)
	}

	// Boundary values: 1 and 720 must pass
	for _, validVal := range []interface{}{"1", "720", 1, 720} {
		if err := svc.UpdateSettings(context.Background(), map[string]interface{}{
			domain.SettingBackupTGIntervalHours: validVal,
		}, "127.0.0.1"); err != nil {
			t.Fatalf("expected interval %v to succeed, got %v", validVal, err)
		}
	}

	// Invalid interval values must return ErrInvalidInput without mutating other keys
	for _, invalidVal := range []interface{}{"0", "-1", "721", "abc", 0, 721, 12.5} {
		err := svc.UpdateSettings(context.Background(), map[string]interface{}{
			"site_name":                         "ShouldNotBeWritten",
			domain.SettingBackupTGIntervalHours: invalidVal,
		}, "127.0.0.1")
		if !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatalf("expected ErrInvalidInput for interval %v, got %v", invalidVal, err)
		}
		if repo.data["site_name"] == "ShouldNotBeWritten" {
			t.Fatalf("partial write occurred on invalid interval %v", invalidVal)
		}
	}

	// Invalid backup_tg_enabled must return ErrInvalidInput
	if err := svc.UpdateSettings(context.Background(), map[string]interface{}{
		domain.SettingBackupTGEnabled: "maybe",
	}, "127.0.0.1"); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for invalid backup_tg_enabled, got %v", err)
	}
}

func TestSettingService_IPLimitSettingsDefaultsAndValidation(t *testing.T) {
	repo := &mockSettingRepo{data: map[string]string{}}
	svc := NewSettingService(repo, nil, nil, nil)

	// Defaults when unset
	all, err := svc.GetAllSettings(context.Background())
	if err != nil {
		t.Fatalf("GetAllSettings failed: %v", err)
	}
	if all[domain.SettingIPLimitAutoSuspend] != "false" {
		t.Fatalf("expected default ip_limit_auto_suspend='false', got %q", all[domain.SettingIPLimitAutoSuspend])
	}
	if all[domain.SettingIPLimitSuspendMinutes] != "10" {
		t.Fatalf("expected default ip_limit_suspend_minutes='10', got %q", all[domain.SettingIPLimitSuspendMinutes])
	}
	if all[domain.SettingIPLimitAlertCooldownMinutes] != "30" {
		t.Fatalf("expected default ip_limit_alert_cooldown_minutes='30', got %q", all[domain.SettingIPLimitAlertCooldownMinutes])
	}

	// Valid updates
	if err := svc.UpdateSettings(context.Background(), map[string]interface{}{
		domain.SettingIPLimitAutoSuspend:          true,
		domain.SettingIPLimitSuspendMinutes:       float64(15),
		domain.SettingIPLimitAlertCooldownMinutes: "45",
	}, "127.0.0.1"); err != nil {
		t.Fatalf("valid ip_limit settings failed: %v", err)
	}
	if repo.data[domain.SettingIPLimitAutoSuspend] != "true" ||
		repo.data[domain.SettingIPLimitSuspendMinutes] != "15" ||
		repo.data[domain.SettingIPLimitAlertCooldownMinutes] != "45" {
		t.Fatalf("unexpected persisted ip_limit settings: %+v", repo.data)
	}

	// Invalid values rejected with ErrInvalidInput
	for _, tc := range []map[string]interface{}{
		{domain.SettingIPLimitAutoSuspend: "yes"},
		{domain.SettingIPLimitSuspendMinutes: "0"},
		{domain.SettingIPLimitSuspendMinutes: "1441"},
		{domain.SettingIPLimitSuspendMinutes: 5.5},
		{domain.SettingIPLimitAlertCooldownMinutes: "-1"},
		{domain.SettingIPLimitAlertCooldownMinutes: "2000"},
	} {
		if err := svc.UpdateSettings(context.Background(), tc, "127.0.0.1"); !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatalf("expected ErrInvalidInput for %+v, got %v", tc, err)
		}
	}
}

