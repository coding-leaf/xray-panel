package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"panel/internal/domain"
)

// SettingSecretMask 是敏感设置项返回给前端的脱敏占位符。
const SettingSecretMask = "********"

var readOnlySettingKeys = map[string]struct{}{
	"jwt_secret":                   {},
	"xray_bin_path":                {},
	"xray_config_path":             {},
	"xray_service_name":            {},
	"xray_geodata_dir":             {},
	domain.SettingBackupLastSentAt: {},
	domain.SettingBackupLastError:  {},
	domain.SettingBackupLastSize:   {},
}

// CorePathSettings 保存启动阶段解析生效的不可变核心路径元数据。
type CorePathSettings struct {
	XrayBinPath     string
	XrayConfigPath  string
	XrayServiceName string
	XrayGeoDataDir  string
	LegacyPathKeys  []string
}

type SettingReloader interface {
	UpdateConfig(configPath, binPath string)
}

type SupervisorReloader interface {
	UpdateConfig(serviceName, binPath string)
}

type BotReloader interface {
	UpdateConfig(token string, adminChatID int64) error
	SendMessage(ctx context.Context, text string) error
}

type LogLevelSetter interface {
	SetLogLevel(lvl string)
	GetLogLevel() string
}

type ConfigRecompiler interface {
	RecompileAndApply(ctx context.Context, remark string) error
}

type SettingService struct {
	settingRepo    domain.SettingRepository
	configMgr      SettingReloader
	supervisor     SupervisorReloader
	botAdapter     BotReloader
	auditSvc       *AuditLogService
	logLevelSetter LogLevelSetter
	recompiler     ConfigRecompiler
	corePaths      CorePathSettings
	hasCorePaths   bool
}

func NewSettingService(
	settingRepo domain.SettingRepository,
	configMgr SettingReloader,
	supervisor SupervisorReloader,
	botAdapter BotReloader,
	auditSvc ...*AuditLogService,
) *SettingService {
	s := &SettingService{
		settingRepo: settingRepo,
		configMgr:   configMgr,
		supervisor:  supervisor,
		botAdapter:  botAdapter,
	}
	if len(auditSvc) > 0 {
		s.auditSvc = auditSvc[0]
	}
	return s
}

func (s *SettingService) WithLogLevelSetter(setter LogLevelSetter) *SettingService {
	s.logLevelSetter = setter
	return s
}

func (s *SettingService) WithRecompiler(recompiler ConfigRecompiler) *SettingService {
	s.recompiler = recompiler
	return s
}

func (s *SettingService) WithCorePaths(paths CorePathSettings) *SettingService {
	cp := paths
	if len(paths.LegacyPathKeys) > 0 {
		cp.LegacyPathKeys = append([]string(nil), paths.LegacyPathKeys...)
	}
	s.corePaths = cp
	s.hasCorePaths = true
	return s
}

func (s *SettingService) GetAllSettings(ctx context.Context) (map[string]string, error) {
	settings, err := s.settingRepo.GetAll(ctx)
	if err != nil {
		return nil, err
	}
	delete(settings, "jwt_secret")
	if tok := strings.TrimSpace(settings["tg_bot_token"]); tok != "" {
		settings["tg_bot_token"] = SettingSecretMask
	}
	if s.hasCorePaths {
		settings["xray_bin_path"] = s.corePaths.XrayBinPath
		settings["xray_config_path"] = s.corePaths.XrayConfigPath
		settings["xray_service_name"] = s.corePaths.XrayServiceName
		settings["xray_geodata_dir"] = s.corePaths.XrayGeoDataDir
		if len(s.corePaths.LegacyPathKeys) > 0 {
			settings["legacy_path_keys"] = strings.Join(s.corePaths.LegacyPathKeys, ",")
		} else {
			delete(settings, "legacy_path_keys")
		}
	}
	if lvl, ok := settings["xray_log_level"]; !ok || lvl == "" {
		if s.logLevelSetter != nil && s.logLevelSetter.GetLogLevel() != "" {
			settings["xray_log_level"] = s.logLevelSetter.GetLogLevel()
		} else {
			settings["xray_log_level"] = "warning"
		}
	}
	if v, ok := settings[domain.SettingBackupTGEnabled]; !ok || strings.TrimSpace(v) == "" {
		settings[domain.SettingBackupTGEnabled] = "false"
	}
	if v, ok := settings[domain.SettingBackupTGIntervalHours]; !ok || strings.TrimSpace(v) == "" {
		settings[domain.SettingBackupTGIntervalHours] = strconv.Itoa(domain.BackupDefaultIntervalHours)
	}
	if v, ok := settings[domain.SettingIPLimitAutoSuspend]; !ok || strings.TrimSpace(v) == "" {
		settings[domain.SettingIPLimitAutoSuspend] = "false"
	}
	if v, ok := settings[domain.SettingIPLimitSuspendMinutes]; !ok || strings.TrimSpace(v) == "" {
		settings[domain.SettingIPLimitSuspendMinutes] = strconv.Itoa(domain.IPLimitDefaultSuspendMinutes)
	}
	if v, ok := settings[domain.SettingIPLimitAlertCooldownMinutes]; !ok || strings.TrimSpace(v) == "" {
		settings[domain.SettingIPLimitAlertCooldownMinutes] = strconv.Itoa(domain.IPLimitDefaultAlertCooldownMinutes)
	}
	return settings, nil
}

func normalizeBoolSetting(key string, raw interface{}) (string, error) {
	switch v := raw.(type) {
	case bool:
		if v {
			return "true", nil
		}
		return "false", nil
	case string:
		lower := strings.ToLower(strings.TrimSpace(v))
		if lower == "true" || lower == "false" {
			return lower, nil
		}
		return "", fmt.Errorf("%w: %s must be \"true\" or \"false\"", domain.ErrInvalidInput, key)
	default:
		lower := strings.ToLower(strings.TrimSpace(fmt.Sprintf("%v", raw)))
		if lower == "true" || lower == "false" {
			return lower, nil
		}
		return "", fmt.Errorf("%w: %s must be \"true\" or \"false\"", domain.ErrInvalidInput, key)
	}
}

func normalizeIntRangeSetting(key string, raw interface{}, minVal, maxVal int) (string, error) {
	var parsedVal int
	switch v := raw.(type) {
	case int:
		parsedVal = v
	case int64:
		parsedVal = int(v)
	case float64:
		if v != float64(int(v)) {
			return "", fmt.Errorf("%w: %s must be an integer between %d and %d", domain.ErrInvalidInput, key, minVal, maxVal)
		}
		parsedVal = int(v)
	case string:
		parsed, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			return "", fmt.Errorf("%w: %s must be an integer between %d and %d", domain.ErrInvalidInput, key, minVal, maxVal)
		}
		parsedVal = parsed
	default:
		parsed, err := strconv.Atoi(strings.TrimSpace(fmt.Sprintf("%v", raw)))
		if err != nil {
			return "", fmt.Errorf("%w: %s must be an integer between %d and %d", domain.ErrInvalidInput, key, minVal, maxVal)
		}
		parsedVal = parsed
	}
	if parsedVal < minVal || parsedVal > maxVal {
		return "", fmt.Errorf("%w: %s must be between %d and %d", domain.ErrInvalidInput, key, minVal, maxVal)
	}
	return strconv.Itoa(parsedVal), nil
}

func (s *SettingService) UpdateSettings(ctx context.Context, body map[string]interface{}, clientIP string) error {
	// 前置校验所有受约束设置项，避免部分写入后再失败
	normalized := make(map[string]string, len(body))
	for k, v := range body {
		if v == nil {
			continue
		}
		if _, readOnly := readOnlySettingKeys[k]; readOnly {
			// 核心路径、jwt_secret 与备份只读状态键运行期只读锁定；静默忽略以兼容提交全量表单的旧客户端。
			continue
		}
		switch k {
		case domain.SettingBackupTGEnabled:
			normVal, err := normalizeBoolSetting(k, v)
			if err != nil {
				return err
			}
			normalized[k] = normVal
		case domain.SettingBackupTGIntervalHours:
			normVal, err := normalizeIntRangeSetting(k, v, domain.BackupMinIntervalHours, domain.BackupMaxIntervalHours)
			if err != nil {
				return err
			}
			normalized[k] = normVal
		case domain.SettingIPLimitAutoSuspend:
			normVal, err := normalizeBoolSetting(k, v)
			if err != nil {
				return err
			}
			normalized[k] = normVal
		case domain.SettingIPLimitSuspendMinutes, domain.SettingIPLimitAlertCooldownMinutes:
			normVal, err := normalizeIntRangeSetting(k, v, domain.IPLimitMinMinutes, domain.IPLimitMaxMinutes)
			if err != nil {
				return err
			}
			normalized[k] = normVal
		default:
			strVal := fmt.Sprintf("%v", v)
			if k == "tg_bot_token" && strVal == SettingSecretMask {
				// 前端回传脱敏占位符时保留原有真实 Token，不覆盖数据库记录。
				continue
			}
			if k == "xray_log_level" {
				strVal = strings.ToLower(strings.TrimSpace(strVal))
				if strVal == "warn" {
					strVal = "warning"
				}
			}
			normalized[k] = strVal
		}
	}

	for k, strVal := range normalized {
		if err := s.settingRepo.Set(ctx, k, strVal); err != nil {
			return fmt.Errorf("persist setting %s failed: %w", k, err)
		}
	}

	// 动态更新 Telegram Bot（仅当请求包含 tg_bot_token 或 tg_admin_chat_id 时刷新）
	if s.botAdapter != nil {
		_, hasToken := body["tg_bot_token"]
		_, hasChatID := body["tg_admin_chat_id"]
		if hasToken || hasChatID {
			var chatID int64
			if hasChatID && body["tg_admin_chat_id"] != nil {
				chatIDStr := strings.TrimSpace(fmt.Sprintf("%v", body["tg_admin_chat_id"]))
				if chatIDStr != "" && chatIDStr != "<nil>" {
					parsed, err := strconv.ParseInt(chatIDStr, 10, 64)
					if err != nil {
						slog.Warn("invalid tg_admin_chat_id ignored during bot reload",
							slog.String("value", chatIDStr),
							slog.Any("error", err))
					} else {
						chatID = parsed
					}
				}
			} else if storedChatID, err := s.settingRepo.Get(ctx, "tg_admin_chat_id"); err == nil && strings.TrimSpace(storedChatID) != "" {
				if parsed, parseErr := strconv.ParseInt(strings.TrimSpace(storedChatID), 10, 64); parseErr == nil {
					chatID = parsed
				}
			}

			tgToken := ""
			if hasToken && body["tg_bot_token"] != nil {
				tgToken = fmt.Sprintf("%v", body["tg_bot_token"])
				if tgToken == "<nil>" {
					tgToken = ""
				}
				if tgToken == SettingSecretMask {
					storedToken, err := s.settingRepo.Get(ctx, "tg_bot_token")
					if err != nil && err != domain.ErrNotFound {
						slog.Warn("failed to read stored tg_bot_token for bot reload", slog.Any("error", err))
						tgToken = ""
					} else {
						tgToken = storedToken
					}
				}
			} else if storedToken, err := s.settingRepo.Get(ctx, "tg_bot_token"); err == nil {
				tgToken = storedToken
			}

			if err := s.botAdapter.UpdateConfig(tgToken, chatID); err != nil {
				slog.Warn("failed to hot-reload telegram bot configuration", slog.Any("error", err))
			}
		}
	}

	// 动态更新 Xray 核心运行日志等级并驱动重新编译与平滑重载
	if lvlVal, ok := body["xray_log_level"]; ok && lvlVal != nil {
		lvlStr := strings.ToLower(strings.TrimSpace(fmt.Sprintf("%v", lvlVal)))
		if lvlStr == "warn" {
			lvlStr = "warning"
		}
		switch lvlStr {
		case "debug", "info", "warning", "error", "none":
		default:
			lvlStr = "warning"
		}
		if lvlStr != "" && lvlStr != "<nil>" {
			changed := true
			if s.logLevelSetter != nil {
				if s.logLevelSetter.GetLogLevel() == lvlStr {
					changed = false
				}
				s.logLevelSetter.SetLogLevel(lvlStr)
			}
			if changed && s.recompiler != nil {
				if err := s.recompiler.RecompileAndApply(ctx, fmt.Sprintf("更新 Xray 日志等级为 %s", lvlStr)); err != nil {
					return fmt.Errorf("应用 Xray 日志等级失败: %w", err)
				}
			}
		}
	}

	if s.auditSvc != nil {
		if err := s.auditSvc.Record(ctx, "admin", clientIP, domain.ActionSettingUpdate, "settings", "更新系统全局配置", "SUCCESS"); err != nil {
			slog.Warn("failed to record setting update audit log", slog.Any("error", err))
		}
	}

	return nil
}

func (s *SettingService) TestTelegram(ctx context.Context) error {
	if s.botAdapter == nil {
		return fmt.Errorf("%w: Telegram Bot 未初始化", domain.ErrTelegramNotConfigured)
	}
	if s.settingRepo != nil {
		token, err := s.settingRepo.Get(ctx, "tg_bot_token")
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return fmt.Errorf("load telegram bot token failed: %w", err)
		}
		chatIDStr, err := s.settingRepo.Get(ctx, "tg_admin_chat_id")
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return fmt.Errorf("load telegram admin chat id failed: %w", err)
		}
		if strings.TrimSpace(token) == "" || strings.TrimSpace(chatIDStr) == "" {
			return fmt.Errorf("%w: 请先配置 Telegram Bot Token 与管理员 Chat ID", domain.ErrTelegramNotConfigured)
		}
	}
	return s.botAdapter.SendMessage(ctx, "🔔 <b>测试通知</b>\n恭喜！Xray 解耦面板与 Telegram 告警机器人连接成功！")
}
