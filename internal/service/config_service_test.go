package service_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"panel/internal/adapter/repository"
	"panel/internal/adapter/xray"
	"panel/internal/domain"
	"panel/internal/service"
)

type mockUserRepoForConfig struct {
	domain.UserRepository
	users map[string]*domain.User
}

func (m *mockUserRepoForConfig) GetByEmail(ctx context.Context, email string) (*domain.User, error) {
	if u, ok := m.users[email]; ok {
		return u, nil
	}
	return nil, domain.ErrNotFound
}

func (m *mockUserRepoForConfig) ListAll(ctx context.Context) ([]domain.User, error) {
	var list []domain.User
	for _, u := range m.users {
		list = append(list, *u)
	}
	return list, nil
}

type mockInboundRepoForConfig struct {
	domain.InboundRepository
	created []*domain.Inbound
	updated []*domain.Inbound
}

func (m *mockInboundRepoForConfig) Create(ctx context.Context, inbound *domain.Inbound) error {
	m.created = append(m.created, inbound)
	return nil
}

func (m *mockInboundRepoForConfig) Update(ctx context.Context, inbound *domain.Inbound) error {
	m.updated = append(m.updated, inbound)
	return nil
}

func (m *mockInboundRepoForConfig) ListAll(ctx context.Context) ([]domain.Inbound, error) {
	return nil, nil
}

func (m *mockInboundRepoForConfig) GetByTag(ctx context.Context, tag string) (*domain.Inbound, error) {
	for _, inb := range m.created {
		if inb.Tag == tag {
			return inb, nil
		}
	}
	return nil, domain.ErrNotFound
}

type mockConfigStorage struct {
	service.ConfigStorage
}

func (m *mockConfigStorage) ReadRawConfig() ([]byte, error) {
	return []byte(`{"inbounds":[],"outbounds":[]}`), nil
}

func (m *mockConfigStorage) ValidateConfig(ctx context.Context, raw []byte) error {
	return nil
}

func (m *mockConfigStorage) WriteConfig(ctx context.Context, raw []byte) error {
	return nil
}

type mockCompiler struct {
	service.ConfigCompiler
}

func (m *mockCompiler) CompileToJSON(inbounds []domain.Inbound, outbounds []domain.Outbound, routing *domain.RoutingConfig, dns *domain.DNSConfig, users []domain.User) ([]byte, error) {
	return []byte(`{}`), nil
}

func (m *mockCompiler) CompileRemoteNodeFullToJSON(inbounds []domain.Inbound, outbounds []domain.Outbound, routing *domain.RoutingConfig, dns *domain.DNSConfig, users []domain.User, staticClients []domain.StaticInboundClient) ([]byte, error) {
	return []byte(`{}`), nil
}

func TestConfigService_LegacyBoundUser_DoesNotBlockEditOrCreation(t *testing.T) {
	userRepo := &mockUserRepoForConfig{
		users: map[string]*domain.User{
			"valid@example.com": {ID: 1, Email: "valid@example.com"},
		},
	}
	inboundRepo := &mockInboundRepoForConfig{}
	cfgStorage := &mockConfigStorage{}
	compiler := &mockCompiler{}
	svc := service.NewConfigService(cfgStorage, nil, inboundRepo, userRepo, nil, compiler)

	ctx := context.Background()

	// 1. Create with empty BoundUserEmail should succeed
	err := svc.CreateInbound(ctx, &domain.Inbound{Tag: "socks-noauth"})
	if err != nil {
		t.Fatalf("expected nil error for empty bound user, got %v", err)
	}

	// 2. Create with existing BoundUserEmail should succeed
	err = svc.CreateInbound(ctx, &domain.Inbound{Tag: "socks-bound", BoundUserEmail: "valid@example.com"})
	if err != nil {
		t.Fatalf("expected nil error for valid bound user, got %v", err)
	}

	// 3. Create with deleted/non-existing legacy BoundUserEmail should ALSO succeed (does not block creation)
	err = svc.CreateInbound(ctx, &domain.Inbound{Tag: "socks-legacy", BoundUserEmail: "deleted-user@example.com"})
	if err != nil {
		t.Fatalf("expected nil error for legacy nonexistent bound user on create, got %v", err)
	}

	// 4. Update with deleted/nonexistent BoundUserEmail should ALSO succeed (does not block edit)
	err = svc.UpdateInbound(ctx, &domain.Inbound{Tag: "socks-legacy", BoundUserEmail: "deleted-user@example.com"})
	if err != nil {
		t.Fatalf("expected nil error for legacy nonexistent bound user on update, got %v", err)
	}
}

func TestConfigService_SaveConfigQuietly_GuardsAgainstSilentWipe(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "xray_cfg_test_*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	corruptedConfigPath := filepath.Join(tmpDir, "corrupted_config.json")
	corruptedContent := []byte(`{ "outbounds": [ { "tag": "proxy", "protocol": invalid_json }`)
	if err := os.WriteFile(corruptedConfigPath, corruptedContent, 0644); err != nil {
		t.Fatalf("failed to write corrupted config: %v", err)
	}

	configMgr := xray.NewConfigManager(corruptedConfigPath, "")
	compiler := xray.NewXrayCompiler(8080)
	svc := service.NewConfigService(configMgr, nil, nil, nil, nil, compiler)

	err = svc.SaveConfigQuietly(context.Background(), "test guard")
	if err == nil {
		t.Fatalf("expected SaveConfigQuietly to fail on corrupted config to protect file, but returned nil!")
	}

	// Verify the original file content was preserved and NOT wiped
	preservedContent, err := os.ReadFile(corruptedConfigPath)
	if err != nil {
		t.Fatalf("failed to read config file: %v", err)
	}
	if string(preservedContent) != string(corruptedContent) {
		t.Fatalf("config file was overwritten despite read error! Got:\n%s", string(preservedContent))
	}
}

type mockInboundRepoWithList struct {
	domain.InboundRepository
	inbounds []domain.Inbound
}

func (m *mockInboundRepoWithList) ListAll(ctx context.Context) ([]domain.Inbound, error) {
	out := make([]domain.Inbound, len(m.inbounds))
	copy(out, m.inbounds)
	return out, nil
}

type mockConfigStorageWithContent struct {
	service.ConfigStorage
	content []byte
}

func (m *mockConfigStorageWithContent) ReadRawConfig() ([]byte, error) {
	return m.content, nil
}

func (m *mockConfigStorageWithContent) WriteConfig(ctx context.Context, raw []byte) error {
	m.content = raw
	return nil
}

func TestConfigService_GetRoutingConfig_DeduplicationAndApiFiltering(t *testing.T) {
	rawJSON := []byte(`{
		"routing": {
			"domainStrategy": "IPIfNonMatch",
			"rules": [
				{"type": "field", "inboundTag": ["api"], "outboundTag": "api"},
				{"type": "field", "domain": ["geosite:cn"], "outboundTag": "direct"},
				{"type": "field", "domain": ["geosite:cn"], "outboundTag": "direct"},
				{"type": "field", "domain": ["geosite:category-ads-all"], "outboundTag": "block"}
			]
		}
	}`)
	cfgStorage := &mockConfigStorageWithContent{content: rawJSON}
	svc := service.NewConfigService(cfgStorage, nil, nil, nil, nil, nil)

	routing, err := svc.GetRoutingConfig(context.Background())
	if err != nil {
		t.Fatalf("GetRoutingConfig failed: %v", err)
	}

	// api 规则被过滤，重复的 geosite:cn 被去重，最终只剩 2 条：geosite:cn 与 ads
	if len(routing.Rules) != 2 {
		t.Fatalf("Expected 2 rules, got %d", len(routing.Rules))
	}
	if routing.Rules[0].Domain[0] != "geosite:cn" {
		t.Errorf("Rule 0 expected geosite:cn, got %+v", routing.Rules[0])
	}
	if routing.Rules[1].Domain[0] != "geosite:category-ads-all" {
		t.Errorf("Rule 1 expected ads, got %+v", routing.Rules[1])
	}
}

func TestConfigService_EnsureSubRoutes_AppendsToTailWithoutDuplicate(t *testing.T) {
	rawJSON := []byte(`{
		"routing": {
			"domainStrategy": "IPIfNonMatch",
			"rules": [
				{"type": "field", "domain": ["geosite:google"], "outboundTag": "proxy"}
			]
		}
	}`)
	cfgStorage := &mockConfigStorageWithContent{content: rawJSON}
	inboundRepo := &mockInboundRepoWithList{
		inbounds: []domain.Inbound{
			{
				Tag:     "vless-in",
				Enabled: true,
				SubRoutesJson: `[
					{"routeId": 1, "outboundTag": "us-exit", "enabled": true},
					{"routeId": 2, "outboundTag": "jp-exit", "enabled": true}
				]`,
			},
		},
	}
	svc := service.NewConfigService(cfgStorage, nil, inboundRepo, nil, nil, nil)

	// 第一次调用 GetRoutingConfig：SubRoute 1 和 2 应该被自动追加在尾部
	routing, err := svc.GetRoutingConfig(context.Background())
	if err != nil {
		t.Fatalf("GetRoutingConfig failed: %v", err)
	}

	// 总规则数：1 (google) + 2 (SubRoutes 追加至尾部) = 3
	if len(routing.Rules) != 3 {
		t.Fatalf("Expected 3 rules, got %d", len(routing.Rules))
	}
	if routing.Rules[0].Domain[0] != "geosite:google" {
		t.Errorf("Rule 0 should be google")
	}
	if routing.Rules[1].VlessRoute != "1" || routing.Rules[1].OutboundTag != "us-exit" {
		t.Errorf("Rule 1 should be vlessRoute 1 -> us-exit, got %+v", routing.Rules[1])
	}
	if routing.Rules[2].VlessRoute != "2" || routing.Rules[2].OutboundTag != "jp-exit" {
		t.Errorf("Rule 2 should be vlessRoute 2 -> jp-exit, got %+v", routing.Rules[2])
	}

	// 模拟将已追加的规则写回存储，再次获取，验证不重复追加
	cleanJSON, _ := json.Marshal(map[string]interface{}{
		"routing": routing,
	})
	cfgStorage.content = cleanJSON

	routing2, err := svc.GetRoutingConfig(context.Background())
	if err != nil {
		t.Fatalf("GetRoutingConfig second call failed: %v", err)
	}
	if len(routing2.Rules) != 3 {
		t.Fatalf("Expected strictly 3 rules on second call (no duplicate explosion), got %d", len(routing2.Rules))
	}
}

func TestConfigService_EnsureSubRoutes_CleansOrphanedAndSyncsUpdatedSubRoutes(t *testing.T) {
	// 模拟 config.json 中残留了旧的 vlessRoute: "6" 和 "999" 僵尸规则，以及旧出站的 vlessRoute: "2" -> "old-out"
	rawJSON := []byte(`{
		"routing": {
			"domainStrategy": "IPIfNonMatch",
			"rules": [
				{"type": "field", "inboundTag": ["ipv4入口"], "vlessRoute": "1", "outboundTag": "direct"},
				{"type": "field", "inboundTag": ["ipv4入口"], "vlessRoute": "2", "outboundTag": "old-out"},
				{"type": "field", "inboundTag": ["ipv4入口"], "vlessRoute": "999", "outboundTag": "direct"},
				{"type": "field", "inboundTag": ["ipv4入口"], "vlessRoute": "6", "outboundTag": "out-us2"}
			]
		}
	}`)
	cfgStorage := &mockConfigStorageWithContent{content: rawJSON}
	inboundRepo := &mockInboundRepoWithList{
		inbounds: []domain.Inbound{
			{
				Tag:     "ipv4入口",
				Enabled: true,
				SubRoutesJson: `[
					{"routeId": 1, "name": "日本直连", "outboundTag": "direct", "enabled": true},
					{"routeId": 2, "name": "休斯顿解锁", "outboundTag": "out-us2", "enabled": true},
					{"routeId": 3, "name": "洛杉矶速度", "outboundTag": "out-us", "enabled": true},
					{"routeId": 4, "name": "土耳其特殊", "outboundTag": "Out-TR", "enabled": true}
				]`,
			},
		},
	}
	svc := service.NewConfigService(cfgStorage, nil, inboundRepo, nil, nil, nil)

	routing, err := svc.GetRoutingConfig(context.Background())
	if err != nil {
		t.Fatalf("GetRoutingConfig failed: %v", err)
	}

	// 僵尸规则 999 和 6 应被清除，只剩 1, 2, 3, 4 共 4 条规则，且 vlessRoute 2 的出站更新为 out-us2
	if len(routing.Rules) != 4 {
		t.Fatalf("Expected 4 rules (1,2,3,4 without zombie 6/999), got %d: %+v", len(routing.Rules), routing.Rules)
	}
	expected := map[string]string{
		"1": "direct",
		"2": "out-us2",
		"3": "out-us",
		"4": "Out-TR",
	}
	for _, r := range routing.Rules {
		wantOut, ok := expected[r.VlessRoute]
		if !ok {
			t.Errorf("Unexpected vlessRoute %q still present in rules: %+v", r.VlessRoute, r)
			continue
		}
		if r.OutboundTag != wantOut {
			t.Errorf("vlessRoute %s expected outboundTag %q, got %q", r.VlessRoute, wantOut, r.OutboundTag)
		}
	}
}

type mockStatefulInboundRepo struct {
	domain.InboundRepository
	byTag map[string]*domain.Inbound
}

func (m *mockStatefulInboundRepo) GetByTag(ctx context.Context, tag string) (*domain.Inbound, error) {
	if in, ok := m.byTag[tag]; ok {
		cp := *in
		return &cp, nil
	}
	return nil, domain.ErrNotFound
}

func (m *mockStatefulInboundRepo) Create(ctx context.Context, inbound *domain.Inbound) error {
	cp := *inbound
	m.byTag[inbound.Tag] = &cp
	return nil
}

func (m *mockStatefulInboundRepo) Update(ctx context.Context, inbound *domain.Inbound) error {
	cp := *inbound
	m.byTag[inbound.Tag] = &cp
	return nil
}

func (m *mockStatefulInboundRepo) ListAll(ctx context.Context) ([]domain.Inbound, error) {
	var list []domain.Inbound
	for _, in := range m.byTag {
		list = append(list, *in)
	}
	return list, nil
}

type mockStatefulUserRepo struct {
	domain.UserRepository
	byEmail map[string]*domain.User
}

func (m *mockStatefulUserRepo) GetByEmail(ctx context.Context, email string) (*domain.User, error) {
	if u, ok := m.byEmail[email]; ok {
		cp := *u
		return &cp, nil
	}
	return nil, domain.ErrNotFound
}

func (m *mockStatefulUserRepo) Create(ctx context.Context, user *domain.User) error {
	cp := *user
	m.byEmail[user.Email] = &cp
	return nil
}

func (m *mockStatefulUserRepo) Update(ctx context.Context, user *domain.User) error {
	cp := *user
	m.byEmail[user.Email] = &cp
	return nil
}

func (m *mockStatefulUserRepo) ListAll(ctx context.Context) ([]domain.User, error) {
	var list []domain.User
	for _, u := range m.byEmail {
		list = append(list, *u)
	}
	return list, nil
}

func TestConfigService_SyncFromFile_PreservesEmptyFlowAcrossRestart(t *testing.T) {
	ctx := context.Background()

	// 1. 初始状态：VLESS + TCP + Reality 入站在面板被显式设为无流控 ("flow": "none")，
	//    同时有用户 user-none@test.com 显式设置 Flow: "none"，user-follow@test.com 设置 Flow: "" (跟随节点)。
	inboundRepo := &mockStatefulInboundRepo{
		byTag: map[string]*domain.Inbound{
			"vless-reality-noflow": {
				ID:             1,
				Tag:            "vless-reality-noflow",
				Port:           443,
				Listen:         "0.0.0.0",
				Protocol:       "vless",
				Enabled:        true,
				SettingsJSON:   `{"decryption":"none","flow":"none"}`,
				StreamSettings: `{"network":"tcp","security":"reality","realitySettings":{"dest":"www.microsoft.com:443","serverNames":["www.microsoft.com"],"privateKey":"priv","shortIds":[""]}}`,
			},
		},
	}
	userRepo := &mockStatefulUserRepo{
		byEmail: map[string]*domain.User{
			"user-follow@test.com": {
				ID:          1,
				Email:       "user-follow@test.com",
				UUID:        "11111111-1111-4111-8111-111111111111",
				InboundTags: "vless-reality-noflow",
				Flow:        "",
				Enabled:     true,
			},
			"user-none@test.com": {
				ID:          2,
				Email:       "user-none@test.com",
				UUID:        "22222222-2222-4222-8222-222222222222",
				InboundTags: "vless-reality-noflow",
				Flow:        "none",
				Enabled:     true,
			},
		},
	}

	cfgStorage := &mockConfigStorageWithContent{
		content: []byte(`{"inbounds":[],"outbounds":[{"tag":"direct","protocol":"freedom"}]}`),
	}
	compiler := xray.NewXrayCompiler(10085)
	svc := service.NewConfigService(cfgStorage, nil, inboundRepo, userRepo, nil, compiler)

	// 2. 首次编译落盘 (模拟用户在面板保存无流控配置)
	if err := svc.RecompileAndApply(ctx, "保存无流控入站"); err != nil {
		t.Fatalf("First RecompileAndApply failed: %v", err)
	}

	// 3. 模拟面板重启：main.go 依次调用 SyncFromFile -> RecompileAndApply
	if err := svc.SyncFromFile(ctx); err != nil {
		t.Fatalf("SyncFromFile failed: %v", err)
	}
	if err := svc.RecompileAndApply(ctx, "面板启动自动同步与编译配置"); err != nil {
		t.Fatalf("Restart RecompileAndApply failed: %v", err)
	}

	// 4. 断言重启后 DB 中的 Inbound SettingsJSON 仍然保持 flow="none"，绝不能丢失
	afterInbound, _ := inboundRepo.GetByTag(ctx, "vless-reality-noflow")
	var settingsMap map[string]interface{}
	_ = json.Unmarshal([]byte(afterInbound.SettingsJSON), &settingsMap)
	if settingsMap["flow"] != "none" {
		t.Errorf("Expected inbound SettingsJSON flow to remain 'none' after restart, got %v (SettingsJSON=%s)", settingsMap["flow"], afterInbound.SettingsJSON)
	}

	// 5. 断言重启后 DB 中的 User Flow 策略未被篡改
	uNone, _ := userRepo.GetByEmail(ctx, "user-none@test.com")
	if uNone.Flow != "none" {
		t.Errorf("Expected user-none Flow to remain 'none' after restart, got %q", uNone.Flow)
	}

	// 6. 断言重启后重新编译出的 config.json 中，clients 的 flow 依然为空，绝不能自动复活为 xtls-rprx-vision
	var compiledRoot struct {
		Inbounds []struct {
			Tag      string `json:"tag"`
			Settings struct {
				Clients []struct {
					Email string `json:"email"`
					Flow  string `json:"flow"`
				} `json:"clients"`
			} `json:"settings"`
		} `json:"inbounds"`
	}
	if err := json.Unmarshal(cfgStorage.content, &compiledRoot); err != nil {
		t.Fatalf("Failed to unmarshal compiled config: %v", err)
	}
	for _, ib := range compiledRoot.Inbounds {
		if ib.Tag != "vless-reality-noflow" {
			continue
		}
		for _, c := range ib.Settings.Clients {
			if c.Flow != "" {
				t.Errorf("Client %s flow resurrected to %q after restart! Expected empty flow", c.Email, c.Flow)
			}
		}
	}
}

func TestConfigService_OutboundMuxAndSchemaAlignment_RoundTrip(t *testing.T) {
	ctx := context.Background()

	rawInitialConfig := `{
		"outbounds": [
			{
				"tag": "proxy-us",
				"protocol": "trojan",
				"sendThrough": "192.168.1.50",
				"targetStrategy": "UseIPv4",
				"settings": {"servers":[{"address":"us.node.com","port":443,"password":"secret"}]},
				"streamSettings": {
					"network": "tcp",
					"security": "tls",
					"sockopt": {
						"dialerProxy": "warp-out",
						"acceptProxyProtocol": true
					},
					"tcpSettings": {
						"header": {
							"type": "http"
						}
					}
				},
				"mux": {
					"enabled": true,
					"concurrency": 8,
					"xudpConcurrency": 16,
					"xudpProxyUDP443": "reject"
				}
			},
			{
				"tag": "direct",
				"protocol": "freedom"
			}
		],
		"routing": {
			"domainStrategy": "IPIfNonMatch",
			"rules": [
				{
					"type": "field",
					"domain": ["geosite:google"],
					"source": ["192.168.1.0/24"],
					"sourcePort": "1000-2000",
					"domainMatcher": "mph",
					"outboundTag": "proxy-us"
				},
				{
					"type": "field",
					"domain": ["geosite:netflix"],
					"balancerTag": "balancer-pool"
				}
			]
		}
	}`

	cfgStorage := &mockConfigStorageWithContent{
		content: []byte(rawInitialConfig),
	}
	compiler := xray.NewXrayCompiler(10085)
	svc := service.NewConfigService(cfgStorage, nil, nil, nil, nil, compiler)

	// 1. 测试 ListOutbounds 正确反序列化 mux、sendThrough、targetStrategy
	outbounds, err := svc.ListOutbounds(ctx)
	if err != nil {
		t.Fatalf("ListOutbounds failed: %v", err)
	}
	if len(outbounds) != 2 {
		t.Fatalf("Expected 2 outbounds, got %d", len(outbounds))
	}
	proxyUs := outbounds[0]
	if proxyUs.Tag != "proxy-us" {
		t.Errorf("Expected tag proxy-us, got %q", proxyUs.Tag)
	}
	if proxyUs.SendThrough != "192.168.1.50" {
		t.Errorf("Expected sendThrough 192.168.1.50, got %q", proxyUs.SendThrough)
	}
	if proxyUs.TargetStrategy != "UseIPv4" {
		t.Errorf("Expected targetStrategy UseIPv4, got %q", proxyUs.TargetStrategy)
	}
	var muxObj struct {
		Enabled     bool  `json:"enabled"`
		Concurrency int16 `json:"concurrency"`
	}
	if err := json.Unmarshal([]byte(proxyUs.Mux), &muxObj); err != nil || !muxObj.Enabled || muxObj.Concurrency != 8 {
		t.Errorf("Expected mux to be read correctly with enabled=true, concurrency=8, got %q (err: %v)", proxyUs.Mux, err)
	}

	// 2. 测试 SaveOutbound 更新节点但不传 mux（空字符串）时，继承保留原有 Mux 配置
	updateWithoutMux := domain.Outbound{
		Tag:            "proxy-us",
		Protocol:       "trojan",
		SendThrough:    "192.168.1.50",
		TargetStrategy: "UseIPv4",
		SettingsJSON:   `{"servers":[{"address":"us-new.node.com","port":443,"password":"secret"}]}`,
		StreamSettings: proxyUs.StreamSettings,
		Mux:            "", // 旧版/缺省 caller 传递空字符串
	}
	if err := svc.SaveOutbound(ctx, updateWithoutMux); err != nil {
		t.Fatalf("SaveOutbound with empty mux failed: %v", err)
	}

	outboundsAfterEmptySave, _ := svc.ListOutbounds(ctx)
	if outboundsAfterEmptySave[0].Mux == "" {
		t.Errorf("SaveOutbound with empty mux should have preserved existing Mux, but Mux was cleared")
	}

	// 3. 测试 SaveOutbound 传入 "{}" 或 `{"enabled":false}` 时，显式清空 Mux
	updateWithDisabledMux := updateWithoutMux
	updateWithDisabledMux.Mux = `{"enabled":false}`
	if err := svc.SaveOutbound(ctx, updateWithDisabledMux); err != nil {
		t.Fatalf("SaveOutbound with disabled mux failed: %v", err)
	}

	outboundsAfterDisable, _ := svc.ListOutbounds(ctx)
	if outboundsAfterDisable[0].Mux != "" {
		t.Errorf("SaveOutbound with enabled:false should have cleared Mux, got %q", outboundsAfterDisable[0].Mux)
	}

	// 4. 测试 SaveOutbound 传入 "{}" 清空 Mux
	updateWithoutMux.Mux = `{"enabled":true,"concurrency":16}`
	_ = svc.SaveOutbound(ctx, updateWithoutMux)
	updateWithEmptyObjMux := updateWithoutMux
	updateWithEmptyObjMux.Mux = "{}"
	if err := svc.SaveOutbound(ctx, updateWithEmptyObjMux); err != nil {
		t.Fatalf("SaveOutbound with {} failed: %v", err)
	}
	outboundsAfterEmptyObj, _ := svc.ListOutbounds(ctx)
	if outboundsAfterEmptyObj[0].Mux != "" {
		t.Errorf("SaveOutbound with {} should have cleared Mux, got %q", outboundsAfterEmptyObj[0].Mux)
	}

	// 5. 测试 GetRoutingConfig 与 SaveRoutingConfig 对 Source, SourcePort, BalancerTag, DomainMatcher 的完整保留
	routing, err := svc.GetRoutingConfig(ctx)
	if err != nil {
		t.Fatalf("GetRoutingConfig failed: %v", err)
	}
	if len(routing.Rules) != 2 {
		t.Fatalf("Expected 2 routing rules, got %d", len(routing.Rules))
	}
	rule1 := routing.Rules[0]
	if len(rule1.Source) != 1 || rule1.Source[0] != "192.168.1.0/24" {
		t.Errorf("Expected rule 1 source 192.168.1.0/24, got %+v", rule1.Source)
	}
	if rule1.SourcePort != "1000-2000" {
		t.Errorf("Expected rule 1 sourcePort 1000-2000, got %q", rule1.SourcePort)
	}
	if rule1.DomainMatcher != "mph" {
		t.Errorf("Expected rule 1 domainMatcher mph, got %q", rule1.DomainMatcher)
	}
	rule2 := routing.Rules[1]
	if rule2.BalancerTag != "balancer-pool" {
		t.Errorf("Expected rule 2 balancerTag balancer-pool, got %q", rule2.BalancerTag)
	}

	// 保存路由配置并验证重编译后仍完好
	if err := svc.SaveRoutingConfig(ctx, routing); err != nil {
		t.Fatalf("SaveRoutingConfig failed: %v", err)
	}
	reloadedRouting, _ := svc.GetRoutingConfig(ctx)
	if len(reloadedRouting.Rules) != 2 || reloadedRouting.Rules[0].SourcePort != "1000-2000" {
		t.Errorf("SaveRoutingConfig round trip failed: %+v", reloadedRouting.Rules)
	}

	// 6. 测试 ListOutbounds 从包含 disabled Mux 的原始配置中读取时，自动规范化为 ""
	rawConfigWithDisabledMux := `{
		"outbounds": [
			{
				"tag": "disabled-node",
				"protocol": "trojan",
				"mux": {"enabled": false, "concurrency": 8}
			},
			{
				"tag": "empty-mux-node",
				"protocol": "freedom",
				"mux": {}
			}
		]
	}`
	svcDisabled := service.NewConfigService(&mockConfigStorageWithContent{content: []byte(rawConfigWithDisabledMux)}, nil, nil, nil, nil, compiler)
	outboundsDisabled, err := svcDisabled.ListOutbounds(ctx)
	if err != nil {
		t.Fatalf("ListOutbounds with disabled mux failed: %v", err)
	}
	for _, ob := range outboundsDisabled {
		if ob.Mux != "" {
			t.Errorf("Expected Mux to be normalized to empty for %s, got %q", ob.Tag, ob.Mux)
		}
	}
}

type syncConfigStorage struct {
	mu      sync.Mutex
	content []byte
}

func (m *syncConfigStorage) ReadRawConfig() ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := make([]byte, len(m.content))
	copy(cp, m.content)
	return cp, nil
}

func (m *syncConfigStorage) ValidateConfig(ctx context.Context, raw []byte) error {
	return nil
}

func (m *syncConfigStorage) WriteConfig(ctx context.Context, raw []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := make([]byte, len(raw))
	copy(cp, raw)
	m.content = cp
	return nil
}

type mockNoopSupervisor struct{}

func (m *mockNoopSupervisor) Reload(ctx context.Context) error  { return nil }
func (m *mockNoopSupervisor) Restart(ctx context.Context) error { return nil }
func (m *mockNoopSupervisor) GetStatus(ctx context.Context) (domain.ServiceStatus, error) {
	return domain.ServiceStatus{Active: true}, nil
}

func TestConfigService_ConcurrentSaveOutbound_NoLostUpdate(t *testing.T) {
	ctx := context.Background()
	cfgStorage := &syncConfigStorage{
		content: []byte(`{"inbounds":[],"outbounds":[]}`),
	}
	compiler := xray.NewXrayCompiler(10085)
	svc := service.NewConfigService(cfgStorage, &mockNoopSupervisor{}, nil, nil, nil, compiler)

	const workers = 8
	var wg sync.WaitGroup
	errs := make(chan error, workers)

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			ob := domain.Outbound{
				Tag:      fmt.Sprintf("ob-%d", idx),
				Protocol: "freedom",
			}
			if err := svc.SaveOutbound(ctx, ob); err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)

	for err := range errs {
		t.Fatalf("concurrent SaveOutbound failed: %v", err)
	}

	outbounds, err := svc.ListOutbounds(ctx)
	if err != nil {
		t.Fatalf("ListOutbounds failed: %v", err)
	}
	foundTags := make(map[string]bool, len(outbounds))
	for _, ob := range outbounds {
		foundTags[ob.Tag] = true
	}
	for i := 0; i < workers; i++ {
		tag := fmt.Sprintf("ob-%d", i)
		if !foundTags[tag] {
			t.Fatalf("lost update detected: missing outbound tag %q (got %d outbounds)", tag, len(outbounds))
		}
	}
}

type failingInboundRepo struct {
	domain.InboundRepository
	listErr   error
	getTagErr error
	createErr error
}

func (m *failingInboundRepo) ListAll(ctx context.Context) ([]domain.Inbound, error) {
	if m.listErr != nil {
		return nil, m.listErr
	}
	return nil, nil
}

func (m *failingInboundRepo) GetByTag(ctx context.Context, tag string) (*domain.Inbound, error) {
	if m.getTagErr != nil {
		return nil, m.getTagErr
	}
	return nil, domain.ErrNotFound
}

func (m *failingInboundRepo) Create(ctx context.Context, inbound *domain.Inbound) error {
	return m.createErr
}

type failingUserRepo struct {
	domain.UserRepository
	listErr     error
	getEmailErr error
}

func (m *failingUserRepo) ListAll(ctx context.Context) ([]domain.User, error) {
	if m.listErr != nil {
		return nil, m.listErr
	}
	return nil, nil
}

func (m *failingUserRepo) GetByEmail(ctx context.Context, email string) (*domain.User, error) {
	if m.getEmailErr != nil {
		return nil, m.getEmailErr
	}
	return nil, domain.ErrNotFound
}

func TestConfigService_ErrorPropagation_NoSilentSwallow(t *testing.T) {
	ctx := context.Background()
	dbErr := errors.New("sqlite db locked")
	initialRaw := []byte(`{"outbounds":[{"tag":"direct","protocol":"freedom"}],"routing":{"domainStrategy":"IPIfNonMatch","rules":[]},"dns":{"servers":["1.1.1.1"]}}`)

	t.Run("SaveOutbound aborts on inboundRepo ListAll failure", func(t *testing.T) {
		cfgStorage := &syncConfigStorage{content: initialRaw}
		svc := service.NewConfigService(cfgStorage, &mockNoopSupervisor{}, &failingInboundRepo{listErr: dbErr}, &failingUserRepo{}, nil, xray.NewXrayCompiler(10085))
		err := svc.SaveOutbound(ctx, domain.Outbound{Tag: "proxy", Protocol: "freedom"})
		if !errors.Is(err, dbErr) {
			t.Fatalf("expected wrapped dbErr, got %v", err)
		}
	})

	t.Run("SaveOutbound aborts on userRepo ListAll failure", func(t *testing.T) {
		cfgStorage := &syncConfigStorage{content: initialRaw}
		svc := service.NewConfigService(cfgStorage, &mockNoopSupervisor{}, &failingInboundRepo{}, &failingUserRepo{listErr: dbErr}, nil, xray.NewXrayCompiler(10085))
		err := svc.SaveOutbound(ctx, domain.Outbound{Tag: "proxy", Protocol: "freedom"})
		if !errors.Is(err, dbErr) {
			t.Fatalf("expected wrapped dbErr, got %v", err)
		}
	})

	t.Run("SaveRoutingConfig aborts on inboundRepo ListAll failure", func(t *testing.T) {
		cfgStorage := &syncConfigStorage{content: initialRaw}
		svc := service.NewConfigService(cfgStorage, &mockNoopSupervisor{}, &failingInboundRepo{listErr: dbErr}, &failingUserRepo{}, nil, xray.NewXrayCompiler(10085))
		err := svc.SaveRoutingConfig(ctx, &domain.RoutingConfig{DomainStrategy: "IPIfNonMatch"})
		if !errors.Is(err, dbErr) {
			t.Fatalf("expected wrapped dbErr, got %v", err)
		}
	})

	t.Run("SaveDNSConfig aborts on userRepo ListAll failure", func(t *testing.T) {
		cfgStorage := &syncConfigStorage{content: initialRaw}
		svc := service.NewConfigService(cfgStorage, &mockNoopSupervisor{}, &failingInboundRepo{}, &failingUserRepo{listErr: dbErr}, nil, xray.NewXrayCompiler(10085))
		err := svc.SaveDNSConfig(ctx, &domain.DNSConfig{QueryStrategy: "UseIP"})
		if !errors.Is(err, dbErr) {
			t.Fatalf("expected wrapped dbErr, got %v", err)
		}
	})

	t.Run("SaveAndApplyRawConfig propagates syncFromRawJSON DB error", func(t *testing.T) {
		cfgStorage := &syncConfigStorage{content: initialRaw}
		svc := service.NewConfigService(cfgStorage, &mockNoopSupervisor{}, &failingInboundRepo{getTagErr: dbErr}, &failingUserRepo{}, nil, xray.NewXrayCompiler(10085))
		rawWithInbound := []byte(`{"inbounds":[{"tag":"vless-in","port":443,"protocol":"vless","settings":{}}],"outbounds":[{"tag":"direct","protocol":"freedom"}]}`)
		err := svc.SaveAndApplyRawConfig(ctx, rawWithInbound)
		if !errors.Is(err, dbErr) {
			t.Fatalf("expected wrapped dbErr from syncFromRawJSON, got %v", err)
		}
	})

	t.Run("GetRoutingConfig propagates inboundRepo ListAll failure", func(t *testing.T) {
		cfgStorage := &syncConfigStorage{content: initialRaw}
		svc := service.NewConfigService(cfgStorage, &mockNoopSupervisor{}, &failingInboundRepo{listErr: dbErr}, &failingUserRepo{}, nil, xray.NewXrayCompiler(10085))
		_, err := svc.GetRoutingConfig(ctx)
		if !errors.Is(err, dbErr) {
			t.Fatalf("expected wrapped dbErr, got %v", err)
		}
	})
}

func TestConfigService_ConcurrentMixedOperations_NoDeadlockOrRace(t *testing.T) {
	ctx := context.Background()
	cfgStorage := &syncConfigStorage{
		content: []byte(`{"inbounds":[],"outbounds":[{"tag":"direct","protocol":"freedom"}],"routing":{"domainStrategy":"IPIfNonMatch","rules":[]},"dns":{"servers":["1.1.1.1"]}}`),
	}
	inboundRepo := &mockStatefulInboundRepo{byTag: map[string]*domain.Inbound{}}
	userRepo := &mockStatefulUserRepo{byEmail: map[string]*domain.User{}}
	svc := service.NewConfigService(cfgStorage, &mockNoopSupervisor{}, inboundRepo, userRepo, nil, xray.NewXrayCompiler(10085))

	const workers = 6
	const iters = 10
	var wg sync.WaitGroup
	errs := make(chan error, workers*iters)

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < iters; i++ {
				var err error
				switch (id + i) % 5 {
				case 0:
					err = svc.RecompileAndApply(ctx, "recompile")
				case 1:
					err = svc.SaveOutbound(ctx, domain.Outbound{Tag: fmt.Sprintf("out-%d", id), Protocol: "freedom"})
				case 2:
					err = svc.SaveRoutingConfig(ctx, &domain.RoutingConfig{DomainStrategy: "IPIfNonMatch"})
				case 3:
					err = svc.SaveDNSConfig(ctx, &domain.DNSConfig{QueryStrategy: "UseIP"})
				case 4:
					_, err = svc.GetRoutingConfig(ctx)
				}
				if err != nil {
					errs <- err
					return
				}
			}
		}(w)
	}

	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent mixed operation failed: %v", err)
	}
}

type mockStatusSupervisor struct {
	mockNoopSupervisor
	active     bool
	err        error
	statusCall atomic.Int32
}

func (m *mockStatusSupervisor) GetStatus(ctx context.Context) (domain.ServiceStatus, error) {
	m.statusCall.Add(1)
	if m.err != nil {
		return domain.ServiceStatus{}, m.err
	}
	return domain.ServiceStatus{Active: m.active}, nil
}

func getUnusedTCPPort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to allocate port: %v", err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	_ = l.Close()
	return port
}

func TestConfigService_ListInbounds_ConcurrentAndUDPHandling(t *testing.T) {
	ctx := context.Background()

	// 1. Open one real TCP listener on 127.0.0.1
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to listen on 127.0.0.1: %v", err)
	}
	defer ln.Close()
	openPort := ln.Addr().(*net.TCPAddr).Port

	// Open a listener specifically for disabled inbound to prove disabled inbounds are skipped
	disabledLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to listen for disabled inbound: %v", err)
	}
	defer disabledLn.Close()
	disabledPort := disabledLn.Addr().(*net.TCPAddr).Port

	// Unused ports for UDP / closed TCP checks
	hy2Port := getUnusedTCPPort(t)
	dokoUDPPort := getUnusedTCPPort(t)
	dokoStreamUDPPort := getUnusedTCPPort(t)
	dokoTCPUDPPort := getUnusedTCPPort(t)

	inbounds := []domain.Inbound{
		{Tag: "tcp-open-empty-listen", Listen: "", Port: openPort, Protocol: "vless", Enabled: true},
		{Tag: "tcp-open-all-listen", Listen: "0.0.0.0", Port: openPort, Protocol: "trojan", Enabled: true},
		{Tag: "tcp-disabled", Listen: "127.0.0.1", Port: disabledPort, Protocol: "vless", Enabled: false},
		{Tag: "hy2-enabled", Listen: "0.0.0.0", Port: hy2Port, Protocol: "hysteria2", Enabled: true},
		{Tag: "hy2-disabled", Listen: "0.0.0.0", Port: hy2Port, Protocol: "hysteria2", Enabled: false},
		{Tag: "doko-settings-udp", Listen: "0.0.0.0", Port: dokoUDPPort, Protocol: "dokodemo-door", SettingsJSON: `{"network":"udp"}`, Enabled: true},
		{Tag: "doko-stream-udp", Listen: "0.0.0.0", Port: dokoStreamUDPPort, Protocol: "dokodemo-door", StreamSettings: `{"network":"udp"}`, Enabled: true},
		{Tag: "doko-tcp-udp", Listen: "127.0.0.1", Port: dokoTCPUDPPort, Protocol: "dokodemo-door", SettingsJSON: `{"network":"tcp,udp"}`, Enabled: true},
	}

	// Optional IPv6 loopback check for "::" -> "::1" mapping
	hasIPv6Loopback := false
	if ln6, err6 := net.Listen("tcp", "[::1]:0"); err6 == nil {
		defer ln6.Close()
		hasIPv6Loopback = true
		port6 := ln6.Addr().(*net.TCPAddr).Port
		inbounds = append(inbounds, domain.Inbound{
			Tag:      "tcp-ipv6-any",
			Listen:   "::",
			Port:     port6,
			Protocol: "vless",
			Enabled:  true,
		})
	}

	t.Run("supervisor active marks pure UDP alive with single GetStatus call", func(t *testing.T) {
		sup := &mockStatusSupervisor{active: true}
		svc := service.NewConfigService(&mockConfigStorage{}, sup, &mockInboundRepoWithList{inbounds: inbounds}, nil, nil, nil)

		got, err := svc.ListInbounds(ctx)
		if err != nil {
			t.Fatalf("ListInbounds failed: %v", err)
		}
		if calls := sup.statusCall.Load(); calls != 1 {
			t.Fatalf("expected GetStatus to be called exactly once, got %d", calls)
		}

		byTag := make(map[string]domain.Inbound, len(got))
		for _, ib := range got {
			byTag[ib.Tag] = ib
		}

		if !byTag["tcp-open-empty-listen"].IsAlive || byTag["tcp-open-empty-listen"].LatencyMs < 1 {
			t.Errorf("expected tcp-open-empty-listen alive with latency >= 1, got %+v", byTag["tcp-open-empty-listen"])
		}
		if !byTag["tcp-open-all-listen"].IsAlive || byTag["tcp-open-all-listen"].LatencyMs < 1 {
			t.Errorf("expected tcp-open-all-listen alive with latency >= 1, got %+v", byTag["tcp-open-all-listen"])
		}
		if byTag["tcp-disabled"].IsAlive || byTag["tcp-disabled"].LatencyMs != 0 {
			t.Errorf("expected disabled tcp inbound to be skipped (IsAlive=false, LatencyMs=0), got %+v", byTag["tcp-disabled"])
		}
		if !byTag["hy2-enabled"].IsAlive {
			t.Errorf("expected enabled hysteria2 to be alive when core is running, got %+v", byTag["hy2-enabled"])
		}
		if byTag["hy2-disabled"].IsAlive {
			t.Errorf("expected disabled hysteria2 to be offline, got %+v", byTag["hy2-disabled"])
		}
		if !byTag["doko-settings-udp"].IsAlive {
			t.Errorf("expected dokodemo-door network=udp (settings) to be alive when core is running, got %+v", byTag["doko-settings-udp"])
		}
		if !byTag["doko-stream-udp"].IsAlive {
			t.Errorf("expected dokodemo-door network=udp (stream) to be alive when core is running, got %+v", byTag["doko-stream-udp"])
		}
		if byTag["doko-tcp-udp"].IsAlive {
			t.Errorf("expected dokodemo-door network=tcp,udp on closed port to be offline, got %+v", byTag["doko-tcp-udp"])
		}
		if hasIPv6Loopback && !byTag["tcp-ipv6-any"].IsAlive {
			t.Errorf("expected '::' inbound to probe '::1' and be alive, got %+v", byTag["tcp-ipv6-any"])
		}
	})

	t.Run("supervisor inactive marks pure UDP offline", func(t *testing.T) {
		sup := &mockStatusSupervisor{active: false}
		svc := service.NewConfigService(&mockConfigStorage{}, sup, &mockInboundRepoWithList{inbounds: inbounds}, nil, nil, nil)

		got, err := svc.ListInbounds(ctx)
		if err != nil {
			t.Fatalf("ListInbounds failed: %v", err)
		}
		for _, ib := range got {
			if ib.Tag == "hy2-enabled" || ib.Tag == "doko-settings-udp" || ib.Tag == "doko-stream-udp" {
				if ib.IsAlive {
					t.Errorf("expected %s to be offline when core is stopped, got alive", ib.Tag)
				}
			}
		}
	})

	t.Run("nil supervisor defaults pure UDP alive", func(t *testing.T) {
		svc := service.NewConfigService(&mockConfigStorage{}, nil, &mockInboundRepoWithList{inbounds: []domain.Inbound{
			{Tag: "hy2-only", Listen: "0.0.0.0", Port: hy2Port, Protocol: "hysteria2", Enabled: true},
		}}, nil, nil, nil)

		got, err := svc.ListInbounds(ctx)
		if err != nil {
			t.Fatalf("ListInbounds failed: %v", err)
		}
		if len(got) != 1 || !got[0].IsAlive {
			t.Errorf("expected enabled hysteria2 with nil supervisor to default alive, got %+v", got)
		}
	})

	t.Run("concurrent TCP probes complete within single-hop timeout bound", func(t *testing.T) {
		var closedInbounds []domain.Inbound
		for i := 0; i < 6; i++ {
			closedInbounds = append(closedInbounds, domain.Inbound{
				Tag:      fmt.Sprintf("closed-%d", i),
				Listen:   "127.0.0.1",
				Port:     getUnusedTCPPort(t),
				Protocol: "vless",
				Enabled:  true,
			})
		}
		svc := service.NewConfigService(&mockConfigStorage{}, nil, &mockInboundRepoWithList{inbounds: closedInbounds}, nil, nil, nil)

		start := time.Now()
		got, err := svc.ListInbounds(ctx)
		elapsed := time.Since(start)
		if err != nil {
			t.Fatalf("ListInbounds failed: %v", err)
		}
		if len(got) != 6 {
			t.Fatalf("expected 6 inbounds, got %d", len(got))
		}
		for _, ib := range got {
			if ib.IsAlive {
				t.Errorf("expected closed inbound %s to be offline", ib.Tag)
			}
		}
		// Sequential 6 * 200ms = 1200ms on Windows timeout; concurrent must finish well under 800ms
		if elapsed > 800*time.Millisecond {
			t.Fatalf("expected concurrent probing to finish within 800ms, took %v", elapsed)
		}
	})
}

type countingConfigStorage struct {
	raw        []byte
	err        error
	readCalls  atomic.Int32
	writeCalls atomic.Int32
}

func (m *countingConfigStorage) ReadRawConfig() ([]byte, error) {
	m.readCalls.Add(1)
	if m.err != nil {
		return nil, m.err
	}
	return m.raw, nil
}

func (m *countingConfigStorage) ValidateConfig(ctx context.Context, raw []byte) error {
	return nil
}

func (m *countingConfigStorage) WriteConfig(ctx context.Context, raw []byte) error {
	m.writeCalls.Add(1)
	return nil
}

type countingInboundRepo struct {
	domain.InboundRepository
	inbounds  []domain.Inbound
	listCalls atomic.Int32
}

func (m *countingInboundRepo) ListAll(ctx context.Context) ([]domain.Inbound, error) {
	m.listCalls.Add(1)
	return m.inbounds, nil
}

type recordingSnapshotRepo struct {
	domain.ConfigSnapshotRepository
	saved []*domain.ConfigSnapshot
}

func (m *recordingSnapshotRepo) Save(ctx context.Context, s *domain.ConfigSnapshot) error {
	m.saved = append(m.saved, s)
	return nil
}

type capturingCompiler struct {
	outbounds []domain.Outbound
	routing   *domain.RoutingConfig
	dns       *domain.DNSConfig
	inbounds  []domain.Inbound
	users     []domain.User
}

func (m *capturingCompiler) CompileToJSON(inbounds []domain.Inbound, outbounds []domain.Outbound, routing *domain.RoutingConfig, dns *domain.DNSConfig, users []domain.User) ([]byte, error) {
	m.inbounds = inbounds
	m.outbounds = outbounds
	m.routing = routing
	m.dns = dns
	m.users = users
	return []byte(`{"inbounds":[],"outbounds":[]}`), nil
}

func (m *capturingCompiler) CompileRemoteNodeFullToJSON(inbounds []domain.Inbound, outbounds []domain.Outbound, routing *domain.RoutingConfig, dns *domain.DNSConfig, users []domain.User, staticClients []domain.StaticInboundClient) ([]byte, error) {
	return m.CompileToJSON(inbounds, outbounds, routing, dns, users)
}

func TestConfigService_SaveConfigQuietly_SingleReadAndListAll(t *testing.T) {
	ctx := context.Background()
	rawConfig := []byte(`{
		// JSONC comment should be stripped once
		"outbounds": [
			{"tag": "direct", "protocol": "freedom", "targetStrategy": "UseIPv4v6"}
		],
		"routing": {
			"domainStrategy": "AsIs",
			"rules": [
				{"type": "field", "inboundTag": ["api"], "outboundTag": "api"},
				{"type": "field", "domain": ["geosite:cn"], "outboundTag": "direct"}
			]
		},
		"dns": {
			"servers": ["1.1.1.1"],
			"queryStrategy": "UseIPv4"
		}
	}`)

	storage := &countingConfigStorage{raw: rawConfig}
	inboundRepo := &countingInboundRepo{
		inbounds: []domain.Inbound{
			{
				Tag:      "vless-in",
				Port:     443,
				Protocol: "vless",
				Enabled:  true,
			},
		},
	}
	userRepo := &mockUserRepoForConfig{
		users: map[string]*domain.User{
			"alice@example.com": {ID: 1, Email: "alice@example.com", Enabled: true},
		},
	}
	snapRepo := &recordingSnapshotRepo{}
	compiler := &capturingCompiler{}

	svc := service.NewConfigService(storage, nil, inboundRepo, userRepo, snapRepo, compiler)
	if err := svc.SaveConfigQuietly(ctx, "single-read-check"); err != nil {
		t.Fatalf("SaveConfigQuietly failed: %v", err)
	}

	if got := storage.readCalls.Load(); got != 1 {
		t.Fatalf("expected ReadRawConfig to be called exactly 1 time, got %d", got)
	}
	if got := inboundRepo.listCalls.Load(); got != 1 {
		t.Fatalf("expected inboundRepo.ListAll to be called exactly 1 time, got %d", got)
	}
	if got := storage.writeCalls.Load(); got != 1 {
		t.Fatalf("expected WriteConfig to be called 1 time, got %d", got)
	}
	if len(snapRepo.saved) != 1 || snapRepo.saved[0].RawConfig != string(rawConfig) {
		t.Fatalf("expected snapshot to reuse exact oldRaw bytes, got %+v", snapRepo.saved)
	}
	if len(compiler.outbounds) != 1 || compiler.outbounds[0].Tag != "direct" || compiler.outbounds[0].TargetStrategy != "UseIPv4v6" {
		t.Fatalf("unexpected compiled outbounds: %+v", compiler.outbounds)
	}
	if compiler.routing == nil || compiler.routing.DomainStrategy != "AsIs" || len(compiler.routing.Rules) != 1 {
		t.Fatalf("unexpected compiled routing: %+v", compiler.routing)
	}
	if compiler.dns == nil || compiler.dns.QueryStrategy != "UseIPv4" {
		t.Fatalf("unexpected compiled dns: %+v", compiler.dns)
	}
	if len(compiler.inbounds) != 1 || len(compiler.users) != 1 {
		t.Fatalf("unexpected compiled inbounds=%d users=%d", len(compiler.inbounds), len(compiler.users))
	}

	t.Run("missing raw config falls back gracefully without snapshot", func(t *testing.T) {
		missingStorage := &countingConfigStorage{err: domain.ErrNotFound}
		missingSnap := &recordingSnapshotRepo{}
		missingCompiler := &capturingCompiler{}
		missingInbounds := &countingInboundRepo{inbounds: inboundRepo.inbounds}

		svc2 := service.NewConfigService(missingStorage, nil, missingInbounds, userRepo, missingSnap, missingCompiler)
		if err := svc2.SaveConfigQuietly(ctx, "missing-raw"); err != nil {
			t.Fatalf("SaveConfigQuietly with ErrNotFound failed: %v", err)
		}
		if got := missingStorage.readCalls.Load(); got != 1 {
			t.Fatalf("expected 1 ReadRawConfig call, got %d", got)
		}
		if len(missingSnap.saved) != 0 {
			t.Fatalf("expected 0 snapshots when config does not exist, got %d", len(missingSnap.saved))
		}
		if missingCompiler.routing == nil || missingCompiler.routing.DomainStrategy != "IPIfNonMatch" {
			t.Fatalf("expected default routing fallback, got %+v", missingCompiler.routing)
		}
	})
}

func TestConfigService_SyncFromFile_PreservesMixedUsersAndInboundFlowAndStreamSettings(t *testing.T) {
	ctx := context.Background()

	t.Run("mixed users under inbound flow=none preserve DB settings.flow=none", func(t *testing.T) {
		inboundRepo := &mockStatefulInboundRepo{
			byTag: map[string]*domain.Inbound{
				"vless-none": {
					ID:             1,
					Tag:            "vless-none",
					Port:           443,
					Listen:         "0.0.0.0",
					Protocol:       "vless",
					Enabled:        true,
					SettingsJSON:   `{"decryption":"none","flow":"none"}`,
					StreamSettings: `{"network":"tcp","security":"reality","realitySettings":{"dest":"www.microsoft.com:443","serverNames":["www.microsoft.com"],"privateKey":"priv-1","publicKey":"pub-1","fingerprint":"firefox","spiderX":"/custom","shortIds":["0123"]}}`,
				},
			},
		}
		userRepo := &mockStatefulUserRepo{
			byEmail: map[string]*domain.User{
				"follow@test.com": {
					ID:          1,
					Email:       "follow@test.com",
					UUID:        "11111111-1111-4111-8111-111111111111",
					InboundTags: "vless-none",
					Flow:        "",
					Enabled:     true,
				},
				"vision@test.com": {
					ID:          2,
					Email:       "vision@test.com",
					UUID:        "22222222-2222-4222-8222-222222222222",
					InboundTags: "vless-none",
					Flow:        "xtls-rprx-vision",
					Enabled:     true,
				},
			},
		}
		cfgStorage := &mockConfigStorageWithContent{
			content: []byte(`{"inbounds":[],"outbounds":[{"tag":"direct","protocol":"freedom"}]}`),
		}
		compiler := xray.NewXrayCompiler(10085)
		svc := service.NewConfigService(cfgStorage, nil, inboundRepo, userRepo, nil, compiler)

		if err := svc.RecompileAndApply(ctx, "initial compile"); err != nil {
			t.Fatalf("RecompileAndApply failed: %v", err)
		}
		if err := svc.SyncFromFile(ctx); err != nil {
			t.Fatalf("SyncFromFile failed: %v", err)
		}
		if err := svc.RecompileAndApply(ctx, "restart compile"); err != nil {
			t.Fatalf("Restart RecompileAndApply failed: %v", err)
		}

		afterInb, err := inboundRepo.GetByTag(ctx, "vless-none")
		if err != nil {
			t.Fatalf("GetByTag failed: %v", err)
		}
		var sm map[string]interface{}
		if err := json.Unmarshal([]byte(afterInb.SettingsJSON), &sm); err != nil {
			t.Fatalf("Unmarshal SettingsJSON failed: %v", err)
		}
		if sm["flow"] != "none" {
			t.Errorf("expected DB inbound settings.flow to stay 'none' with mixed users, got %v (SettingsJSON=%s)", sm["flow"], afterInb.SettingsJSON)
		}

		var compiledRoot map[string]interface{}
		if err := json.Unmarshal(cfgStorage.content, &compiledRoot); err != nil {
			t.Fatalf("Unmarshal compiled config failed: %v", err)
		}
		for _, item := range compiledRoot["inbounds"].([]interface{}) {
			ib := item.(map[string]interface{})
			if ib["tag"] != "vless-none" {
				continue
			}
			csm := ib["settings"].(map[string]interface{})
			if _, exists := csm["flow"]; exists {
				t.Errorf("expected compiled settings.flow to be absent, got %v", csm["flow"])
			}
			for _, c := range csm["clients"].([]interface{}) {
				cm := c.(map[string]interface{})
				switch cm["email"] {
				case "follow@test.com":
					if cm["flow"] != nil {
						t.Errorf("expected follow@test.com compiled flow to stay nil, got %v", cm["flow"])
					}
				case "vision@test.com":
					if cm["flow"] != "xtls-rprx-vision" {
						t.Errorf("expected vision@test.com compiled flow xtls-rprx-vision, got %v", cm["flow"])
					}
				}
			}
		}
	})

	t.Run("all none users under inbound flow=xtls-rprx-vision preserve DB settings.flow=xtls-rprx-vision", func(t *testing.T) {
		inboundRepo := &mockStatefulInboundRepo{
			byTag: map[string]*domain.Inbound{
				"vless-vision": {
					ID:             1,
					Tag:            "vless-vision",
					Port:           444,
					Listen:         "0.0.0.0",
					Protocol:       "vless",
					Enabled:        true,
					SettingsJSON:   `{"decryption":"none","flow":"xtls-rprx-vision"}`,
					StreamSettings: `{"network":"tcp","security":"reality","realitySettings":{"dest":"www.microsoft.com:443","serverNames":["www.microsoft.com"],"privateKey":"priv-2","shortIds":["0123"]}}`,
				},
			},
		}
		userRepo := &mockStatefulUserRepo{
			byEmail: map[string]*domain.User{
				"only-none@test.com": {
					ID:          1,
					Email:       "only-none@test.com",
					UUID:        "33333333-3333-4333-8333-333333333333",
					InboundTags: "vless-vision",
					Flow:        "none",
					Enabled:     true,
				},
			},
		}
		cfgStorage := &mockConfigStorageWithContent{
			content: []byte(`{"inbounds":[],"outbounds":[{"tag":"direct","protocol":"freedom"}]}`),
		}
		compiler := xray.NewXrayCompiler(10085)
		svc := service.NewConfigService(cfgStorage, nil, inboundRepo, userRepo, nil, compiler)

		if err := svc.RecompileAndApply(ctx, "initial compile"); err != nil {
			t.Fatalf("RecompileAndApply failed: %v", err)
		}
		if err := svc.SyncFromFile(ctx); err != nil {
			t.Fatalf("SyncFromFile failed: %v", err)
		}

		afterInb, err := inboundRepo.GetByTag(ctx, "vless-vision")
		if err != nil {
			t.Fatalf("GetByTag failed: %v", err)
		}
		var sm map[string]interface{}
		if err := json.Unmarshal([]byte(afterInb.SettingsJSON), &sm); err != nil {
			t.Fatalf("Unmarshal SettingsJSON failed: %v", err)
		}
		if sm["flow"] != "xtls-rprx-vision" {
			t.Errorf("expected DB inbound settings.flow to stay 'xtls-rprx-vision' even when all users are none, got %v (SettingsJSON=%s)", sm["flow"], afterInb.SettingsJSON)
		}
	})

	t.Run("panel-only StreamSettings fields survive RecompileAndApply -> SyncFromFile", func(t *testing.T) {
		inboundRepo := &mockStatefulInboundRepo{
			byTag: map[string]*domain.Inbound{
				"vless-reality-fields": {
					ID:             1,
					Tag:            "vless-reality-fields",
					Port:           445,
					Listen:         "0.0.0.0",
					Protocol:       "vless",
					Enabled:        true,
					SettingsJSON:   `{"decryption":"none","flow":"xtls-rprx-vision"}`,
					StreamSettings: `{"network":"tcp","security":"reality","realitySettings":{"dest":"www.microsoft.com:443","serverNames":["www.microsoft.com"],"privateKey":"priv-keep","publicKey":"pub-keep","fingerprint":"safari","spiderX":"/spx","shortIds":["abcd"]}}`,
				},
				"vless-tls-fields": {
					ID:             2,
					Tag:            "vless-tls-fields",
					Port:           446,
					Listen:         "0.0.0.0",
					Protocol:       "vless",
					Enabled:        true,
					SettingsJSON:   `{"decryption":"none","flow":"xtls-rprx-vision"}`,
					StreamSettings: `{"network":"tcp","security":"tls","tlsSettings":{"serverName":"tls.example.com","fingerprint":"firefox"}}`,
				},
			},
		}
		userRepo := &mockStatefulUserRepo{byEmail: map[string]*domain.User{}}
		cfgStorage := &mockConfigStorageWithContent{
			content: []byte(`{"inbounds":[],"outbounds":[{"tag":"direct","protocol":"freedom"}]}`),
		}
		compiler := xray.NewXrayCompiler(10085)
		svc := service.NewConfigService(cfgStorage, nil, inboundRepo, userRepo, nil, compiler)

		if err := svc.RecompileAndApply(ctx, "compile strips client hints"); err != nil {
			t.Fatalf("RecompileAndApply failed: %v", err)
		}
		if err := svc.SyncFromFile(ctx); err != nil {
			t.Fatalf("SyncFromFile failed: %v", err)
		}

		rInb, _ := inboundRepo.GetByTag(ctx, "vless-reality-fields")
		var rStream map[string]interface{}
		if err := json.Unmarshal([]byte(rInb.StreamSettings), &rStream); err != nil {
			t.Fatalf("Unmarshal reality StreamSettings failed: %v", err)
		}
		rs := rStream["realitySettings"].(map[string]interface{})
		if rs["publicKey"] != "pub-keep" {
			t.Errorf("expected realitySettings.publicKey 'pub-keep' preserved, got %v", rs["publicKey"])
		}
		if rs["fingerprint"] != "safari" {
			t.Errorf("expected realitySettings.fingerprint 'safari' preserved, got %v", rs["fingerprint"])
		}
		if rs["spiderX"] != "/spx" {
			t.Errorf("expected realitySettings.spiderX '/spx' preserved, got %v", rs["spiderX"])
		}

		tInb, _ := inboundRepo.GetByTag(ctx, "vless-tls-fields")
		var tStream map[string]interface{}
		if err := json.Unmarshal([]byte(tInb.StreamSettings), &tStream); err != nil {
			t.Fatalf("Unmarshal tls StreamSettings failed: %v", err)
		}
		ts := tStream["tlsSettings"].(map[string]interface{})
		if ts["fingerprint"] != "firefox" {
			t.Errorf("expected tlsSettings.fingerprint 'firefox' preserved, got %v", ts["fingerprint"])
		}
	})

	t.Run("SaveAndApplyRawConfig honors explicit rawFlow, brand-new inbound import, and key rotation", func(t *testing.T) {
		inboundRepo := &mockStatefulInboundRepo{
			byTag: map[string]*domain.Inbound{
				"existing-rotated": {
					ID:             1,
					Tag:            "existing-rotated",
					Port:           447,
					Listen:         "127.0.0.1",
					Protocol:       "vless",
					Enabled:        true,
					SettingsJSON:   `{"decryption":"none","flow":"none"}`,
					StreamSettings: `{"network":"tcp","security":"reality","realitySettings":{"dest":"www.microsoft.com:443","serverNames":["www.microsoft.com"],"privateKey":"old-priv","publicKey":"old-pub","fingerprint":"safari","shortIds":["01"]}}`,
				},
			},
		}
		userRepo := &mockStatefulUserRepo{byEmail: map[string]*domain.User{}}
		cfgStorage := &mockConfigStorageWithContent{
			content: []byte(`{"inbounds":[],"outbounds":[{"tag":"direct","protocol":"freedom"}]}`),
		}
		compiler := xray.NewXrayCompiler(10085)
		svc := service.NewConfigService(cfgStorage, nil, inboundRepo, userRepo, nil, compiler)

		rawCfg := []byte(`{
			"inbounds": [
				{
					"tag": "existing-rotated",
					"port": 447,
					"listen": "127.0.0.1",
					"protocol": "vless",
					"settings": {
						"decryption": "none",
						"flow": "xtls-rprx-vision",
						"clients": []
					},
					"streamSettings": {
						"network": "tcp",
						"security": "reality",
						"realitySettings": {
							"dest": "www.microsoft.com:443",
							"serverNames": ["www.microsoft.com"],
							"privateKey": "new-priv",
							"shortIds": ["01"]
						}
					}
				},
				{
					"tag": "brand-new-noflow",
					"port": 448,
					"listen": "127.0.0.1",
					"protocol": "vless",
					"settings": {
						"decryption": "none",
						"clients": [
							{"id": "44444444-4444-4444-8444-444444444444", "email": "new-import@test.com"}
						]
					},
					"streamSettings": {
						"network": "tcp",
						"security": "tls"
					}
				}
			],
			"outbounds": [{"tag": "direct", "protocol": "freedom"}]
		}`)

		if err := svc.SaveAndApplyRawConfig(ctx, rawCfg); err != nil {
			t.Fatalf("SaveAndApplyRawConfig failed: %v", err)
		}

		rotInb, err := inboundRepo.GetByTag(ctx, "existing-rotated")
		if err != nil {
			t.Fatalf("GetByTag existing-rotated failed: %v", err)
		}
		var rotSettings map[string]interface{}
		_ = json.Unmarshal([]byte(rotInb.SettingsJSON), &rotSettings)
		if rotSettings["flow"] != "xtls-rprx-vision" {
			t.Errorf("expected explicit rawFlow xtls-rprx-vision to update DB, got %v", rotSettings["flow"])
		}
		var rotStream map[string]interface{}
		_ = json.Unmarshal([]byte(rotInb.StreamSettings), &rotStream)
		rotRS := rotStream["realitySettings"].(map[string]interface{})
		if rotRS["publicKey"] != nil && rotRS["publicKey"] != "" {
			t.Errorf("expected old publicKey NOT copied when privateKey rotated, got %v", rotRS["publicKey"])
		}

		newInb, err := inboundRepo.GetByTag(ctx, "brand-new-noflow")
		if err != nil {
			t.Fatalf("GetByTag brand-new-noflow failed: %v", err)
		}
		var newSettings map[string]interface{}
		_ = json.Unmarshal([]byte(newInb.SettingsJSON), &newSettings)
		if newSettings["flow"] != "none" {
			t.Errorf("expected brand-new inbound import with flowless client to infer flow=none, got %v", newSettings["flow"])
		}
	})
}

type spyNodeCacheInvalidator struct {
	invalidatedNodes   []uint
	invalidateAllCnt   int
	invalidateUsersCnt int
}

func (s *spyNodeCacheInvalidator) InvalidateNode(nodeID uint) {
	s.invalidatedNodes = append(s.invalidatedNodes, nodeID)
}

func (s *spyNodeCacheInvalidator) InvalidateAll() {
	s.invalidateAllCnt++
}

func (s *spyNodeCacheInvalidator) InvalidateUsers() {
	s.invalidateUsersCnt++
}

func TestConfigService_PerNodeConfigAndCacheInvalidation(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "per_node_cfg_test.db")
	db, err := repository.InitSQLite(dbPath)
	if err != nil {
		t.Fatalf("InitSQLite failed: %v", err)
	}
	if sqlDB, err := db.DB(); err == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}

	nodeRepo := repository.NewNodeRepository(db)
	inboundRepo := repository.NewInboundRepository(db)
	userRepo := repository.NewUserRepository(db)
	snapshotRepo := repository.NewGormConfigSnapshotRepository(db)

	configPath := filepath.Join(t.TempDir(), "xray_config.json")
	configMgr := xray.NewConfigManager(configPath, "")
	compiler := xray.NewXrayCompiler(8080)
	inv := &spyNodeCacheInvalidator{}

	svc := service.NewConfigService(configMgr, nil, inboundRepo, userRepo, snapshotRepo, compiler).
		WithNodeRepo(nodeRepo).
		WithNodeCacheInvalidator(inv)

	ctx := context.Background()

	// Seed local config so nodeId=0 operations succeed cleanly
	if err := svc.SaveConfigQuietly(ctx, "init local"); err != nil {
		t.Fatalf("SaveConfigQuietly failed: %v", err)
	}

	node := &domain.Node{
		Name:         "US Node",
		Host:         "127.0.0.1",
		TokenHash:    "6666666666666666666666666666666666666666666666666666666666666666",
		Enabled:      true,
		DesiredState: domain.NodeStateActive,
	}
	if err := nodeRepo.Create(ctx, node); err != nil {
		t.Fatalf("create node failed: %v", err)
	}
	if err := svc.CreateInbound(ctx, &domain.Inbound{
		NodeID:   node.ID,
		Tag:      "us-vless",
		Port:     443,
		Protocol: "vless",
		Enabled:  true,
	}); err != nil {
		t.Fatalf("create remote inbound failed: %v", err)
	}
	inv.invalidatedNodes = nil

	// 1. Default outbounds for remote node returns direct + block
	obs, err := svc.ListOutboundsByNode(ctx, node.ID)
	if err != nil || len(obs) != 2 {
		t.Fatalf("expected 2 default outbounds (direct, block), got %+v err=%v", obs, err)
	}

	// 2. Invalid outbound mux must fail validation before persisting
	err = svc.SaveOutboundByNode(ctx, node.ID, domain.Outbound{
		Tag:          "bad-ob",
		Protocol:     "freedom",
		SettingsJSON: "{}",
		Mux:          "{invalid-json",
	})
	if err == nil {
		t.Fatalf("expected error for invalid outbound mux")
	}

	// 3. Save custom warp-out on remote node -> persisted & all node caches invalidated (cross-node relay refresh), local config untouched
	beforeRemoteSaveAll := inv.invalidateAllCnt
	if err := svc.SaveOutboundByNode(ctx, node.ID, domain.Outbound{
		Tag:          "warp-out",
		Protocol:     "wireguard",
		SettingsJSON: `{"secretKey":"k","address":["172.16.0.2/32"],"peers":[{"publicKey":"p","endpoint":"127.0.0.1:2408"}]}`,
	}); err != nil {
		t.Fatalf("SaveOutboundByNode failed: %v", err)
	}
	if inv.invalidateAllCnt != beforeRemoteSaveAll+1 {
		t.Fatalf("expected InvalidateAll on remote outbound save, got %d -> %d", beforeRemoteSaveAll, inv.invalidateAllCnt)
	}
	localObs, err := svc.ListOutboundsByNode(ctx, 0)
	if err != nil {
		t.Fatalf("ListOutboundsByNode(0) failed: %v", err)
	}
	for _, ob := range localObs {
		if ob.Tag == "warp-out" {
			t.Fatalf("remote outbound leaked into local config.json")
		}
	}

	// 4. Save remote routing & DNS
	if err := svc.SaveRoutingConfigByNode(ctx, node.ID, &domain.RoutingConfig{
		DomainStrategy: "IPIfNonMatch",
		Rules: []domain.RoutingRule{
			{Type: "field", Domain: []string{"geosite:openai"}, OutboundTag: "warp-out"},
		},
	}); err != nil {
		t.Fatalf("SaveRoutingConfigByNode failed: %v", err)
	}
	if err := svc.SaveDNSConfigByNode(ctx, node.ID, &domain.DNSConfig{
		Servers:       []interface{}{"1.1.1.1"},
		QueryStrategy: "UseIPv4",
	}); err != nil {
		t.Fatalf("SaveDNSConfigByNode failed: %v", err)
	}

	gotRouting, err := svc.GetRoutingConfigByNode(ctx, node.ID)
	if err != nil || len(gotRouting.Rules) != 1 || gotRouting.Rules[0].OutboundTag != "warp-out" {
		t.Fatalf("unexpected remote routing: %+v err=%v", gotRouting, err)
	}
	gotDNS, err := svc.GetDNSConfigByNode(ctx, node.ID)
	if err != nil || gotDNS.QueryStrategy != "UseIPv4" {
		t.Fatalf("unexpected remote dns: %+v err=%v", gotDNS, err)
	}

	// 5. Local outbound save/delete must trigger InvalidateAll for auto-relay recomputation
	beforeAll := inv.invalidateAllCnt
	if err := svc.SaveOutboundByNode(ctx, 0, domain.Outbound{
		Tag:          "relay-to-us",
		Protocol:     "vless",
		SettingsJSON: `{"vnext":[{"address":"127.0.0.1","port":443,"users":[{"id":"aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa","encryption":"none"}]}]}`,
	}); err != nil {
		t.Fatalf("SaveOutboundByNode(0) failed: %v", err)
	}
	if inv.invalidateAllCnt != beforeAll+1 {
		t.Fatalf("expected InvalidateAll on local outbound save, got %d -> %d", beforeAll, inv.invalidateAllCnt)
	}

	// 6. GetNodeCompiledConfigRaw includes warp-out, routing, dns, api inbound, and static relay client
	rawCompiled, err := svc.GetNodeCompiledConfigRaw(ctx, node.ID)
	if err != nil {
		t.Fatalf("GetNodeCompiledConfigRaw failed: %v", err)
	}
	rawStr := string(rawCompiled)
	if !strings.Contains(rawStr, "warp-out") || !strings.Contains(rawStr, "UseIPv4") || !strings.Contains(rawStr, "relay-auto:relay-to-us@internal") {
		t.Fatalf("compiled remote preview missing expected fields: %s", rawStr)
	}

	// 7. Delete remote & local outbounds (both trigger InvalidateAll for cross-node relay refresh)
	if err := svc.DeleteOutboundByNode(ctx, node.ID, "warp-out"); err != nil {
		t.Fatalf("DeleteOutboundByNode remote failed: %v", err)
	}
	if inv.invalidateAllCnt != beforeAll+2 {
		t.Fatalf("expected InvalidateAll on remote outbound delete, got %d -> %d", beforeAll, inv.invalidateAllCnt)
	}
	obsAfterDel, _ := svc.ListOutboundsByNode(ctx, node.ID)
	for _, ob := range obsAfterDel {
		if ob.Tag == "warp-out" {
			t.Fatalf("warp-out should be deleted from node")
		}
	}
	if err := svc.DeleteOutboundByNode(ctx, 0, "relay-to-us"); err != nil {
		t.Fatalf("DeleteOutboundByNode local failed: %v", err)
	}
	if inv.invalidateAllCnt != beforeAll+3 {
		t.Fatalf("expected InvalidateAll on local outbound delete, got %d -> %d", beforeAll, inv.invalidateAllCnt)
	}
}

func TestConfigService_SaveAndRollbackRawConfig_InvalidatesNodeCaches(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "raw_cache_inv.db")
	db, err := repository.InitSQLite(dbPath)
	if err != nil {
		t.Fatalf("InitSQLite failed: %v", err)
	}
	if sqlDB, err := db.DB(); err == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}

	inboundRepo := repository.NewInboundRepository(db)
	userRepo := repository.NewUserRepository(db)
	snapshotRepo := repository.NewGormConfigSnapshotRepository(db)
	cfgMgr := xray.NewConfigManager(filepath.Join(t.TempDir(), "local_xray.json"), "")
	compiler := xray.NewXrayCompiler(8080)
	inv := &spyNodeCacheInvalidator{}

	initialRaw := []byte(`{"inbounds":[],"outbounds":[{"tag":"direct","protocol":"freedom"}]}`)
	if err := cfgMgr.WriteConfig(context.Background(), initialRaw); err != nil {
		t.Fatalf("WriteConfig initial failed: %v", err)
	}

	svc := service.NewConfigService(cfgMgr, nil, inboundRepo, userRepo, snapshotRepo, compiler).
		WithNodeCacheInvalidator(inv)
	ctx := context.Background()

	updatedRaw := []byte(`{"inbounds":[],"outbounds":[{"tag":"direct","protocol":"freedom"},{"tag":"block","protocol":"blackhole"}]}`)
	if err := svc.SaveAndApplyRawConfig(ctx, updatedRaw); err != nil {
		t.Fatalf("SaveAndApplyRawConfig failed: %v", err)
	}
	if inv.invalidateAllCnt != 1 {
		t.Fatalf("expected InvalidateAll count 1 after SaveAndApplyRawConfig, got %d", inv.invalidateAllCnt)
	}

	snaps, err := svc.ListSnapshots(ctx, 10)
	if err != nil || len(snaps) == 0 {
		t.Fatalf("expected snapshot recorded before SaveAndApplyRawConfig, snaps=%d err=%v", len(snaps), err)
	}
	if err := svc.RollbackSnapshot(ctx, snaps[0].ID); err != nil {
		t.Fatalf("RollbackSnapshot failed: %v", err)
	}
	if inv.invalidateAllCnt != 2 {
		t.Fatalf("expected InvalidateAll count 2 after RollbackSnapshot, got %d", inv.invalidateAllCnt)
	}
}

func TestConfigService_RawConfig_RejectsRemoteInboundTagCollision(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "raw_remote_collision.db")
	db, err := repository.InitSQLite(dbPath)
	if err != nil {
		t.Fatalf("InitSQLite failed: %v", err)
	}
	if sqlDB, err := db.DB(); err == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}

	inboundRepo := repository.NewInboundRepository(db)
	userRepo := repository.NewUserRepository(db)
	snapshotRepo := repository.NewGormConfigSnapshotRepository(db)
	cfgPath := filepath.Join(t.TempDir(), "local_xray.json")
	cfgMgr := xray.NewConfigManager(cfgPath, "")
	compiler := xray.NewXrayCompiler(8080)

	ctx := context.Background()
	remoteIb := &domain.Inbound{
		NodeID:   2,
		Tag:      "jp-remote-vless",
		Port:     18443,
		Listen:   "0.0.0.0",
		Protocol: "vless",
		Enabled:  true,
	}
	if err := inboundRepo.Create(ctx, remoteIb); err != nil {
		t.Fatalf("create remote inbound failed: %v", err)
	}

	originalLocal := []byte(`{"inbounds":[],"outbounds":[{"tag":"direct","protocol":"freedom"}]}`)
	if err := cfgMgr.WriteConfig(ctx, originalLocal); err != nil {
		t.Fatalf("WriteConfig failed: %v", err)
	}
	beforeDiskRaw, err := cfgMgr.ReadRawConfig()
	if err != nil {
		t.Fatalf("ReadRawConfig before failed: %v", err)
	}

	svc := service.NewConfigService(cfgMgr, nil, inboundRepo, userRepo, snapshotRepo, compiler)

	collidingRaw := []byte(`{
		"inbounds": [
			{"tag": "jp-remote-vless", "port": 9999, "listen": "127.0.0.1", "protocol": "vless", "settings": {}}
		],
		"outbounds": [{"tag": "direct", "protocol": "freedom"}]
	}`)

	err = svc.SaveAndApplyRawConfig(ctx, collidingRaw)
	if err == nil {
		t.Fatalf("expected SaveAndApplyRawConfig to reject colliding remote inbound tag")
	}
	if !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput on remote tag collision, got: %v", err)
	}

	// Remote inbound in DB must remain untouched
	afterDB, err := inboundRepo.GetByTag(ctx, "jp-remote-vless")
	if err != nil {
		t.Fatalf("GetByTag failed: %v", err)
	}
	if afterDB.Port != 18443 || afterDB.NodeID != 2 {
		t.Fatalf("remote inbound was mutated despite collision rejection: %+v", afterDB)
	}

	// Local config.json must not have been overwritten with colliding raw JSON
	diskRaw, err := cfgMgr.ReadRawConfig()
	if err != nil {
		t.Fatalf("ReadRawConfig failed: %v", err)
	}
	if string(diskRaw) != string(beforeDiskRaw) {
		t.Fatalf("local config.json was overwritten on rejected SaveAndApplyRawConfig: %s", string(diskRaw))
	}

	// Direct SyncFromFile must also reject colliding remote inbound tag without mutating DB
	if err := os.WriteFile(cfgPath, collidingRaw, 0o600); err != nil {
		t.Fatalf("write colliding file failed: %v", err)
	}
	if err := svc.SyncFromFile(ctx); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected SyncFromFile to reject colliding remote inbound tag with ErrInvalidInput, got: %v", err)
	}
	afterSyncDB, err := inboundRepo.GetByTag(ctx, "jp-remote-vless")
	if err != nil || afterSyncDB.Port != 18443 || afterSyncDB.NodeID != 2 {
		t.Fatalf("remote inbound mutated during rejected SyncFromFile: %+v err=%v", afterSyncDB, err)
	}
}

func TestConfigService_EmptyInboundRemoteRouting_NeverReturnsNullRules(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "empty_routing_rules.db")
	db, err := repository.InitSQLite(dbPath)
	if err != nil {
		t.Fatalf("InitSQLite failed: %v", err)
	}
	if sqlDB, err := db.DB(); err == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}

	nodeRepo := repository.NewNodeRepository(db)
	inboundRepo := repository.NewInboundRepository(db)
	userRepo := repository.NewUserRepository(db)
	snapshotRepo := repository.NewGormConfigSnapshotRepository(db)
	cfgMgr := xray.NewConfigManager(filepath.Join(t.TempDir(), "local_xray.json"), "")
	compiler := xray.NewXrayCompiler(8080)

	ctx := context.Background()
	if err := cfgMgr.WriteConfig(ctx, []byte(`{"inbounds":[],"outbounds":[{"tag":"direct","protocol":"freedom"}],"routing":{"domainStrategy":"IPIfNonMatch"}}`)); err != nil {
		t.Fatalf("WriteConfig failed: %v", err)
	}

	svc := service.NewConfigService(cfgMgr, nil, inboundRepo, userRepo, snapshotRepo, compiler).
		WithNodeRepo(nodeRepo)

	node := &domain.Node{
		Name:        "Empty-Remote-Node",
		Host:        "127.0.0.1",
		TokenHash:   "empty-routing-token-hash",
		TokenPrefix: "empty-rt",
		Enabled:     true,
		RoutingJSON: "",
	}
	if err := nodeRepo.Create(ctx, node); err != nil {
		t.Fatalf("create node failed: %v", err)
	}

	// 1. Fresh remote node with 0 inbounds and empty RoutingJSON must return non-nil [] rules
	remoteCfg, err := svc.GetRoutingConfigByNode(ctx, node.ID)
	if err != nil {
		t.Fatalf("GetRoutingConfigByNode failed: %v", err)
	}
	if remoteCfg.Rules == nil || len(remoteCfg.Rules) != 0 {
		t.Fatalf("expected non-nil empty rules slice, got %#v", remoteCfg.Rules)
	}
	rawRemote, err := json.Marshal(remoteCfg)
	if err != nil {
		t.Fatalf("marshal remote routing failed: %v", err)
	}
	if !strings.Contains(string(rawRemote), `"rules":[]`) || strings.Contains(string(rawRemote), `"rules":null`) {
		t.Fatalf("expected JSON to contain \"rules\":[], got %s", string(rawRemote))
	}

	// 2. Saving a routing config with nil Rules must persist "rules":[] (not null)
	if err := svc.SaveRoutingConfigByNode(ctx, node.ID, &domain.RoutingConfig{
		DomainStrategy: "IPIfNonMatch",
		Rules:          nil,
	}); err != nil {
		t.Fatalf("SaveRoutingConfigByNode with nil rules failed: %v", err)
	}
	storedNode, err := nodeRepo.GetByID(ctx, node.ID)
	if err != nil {
		t.Fatalf("GetByID failed: %v", err)
	}
	if !strings.Contains(storedNode.RoutingJSON, `"rules":[]`) || strings.Contains(storedNode.RoutingJSON, `"rules":null`) {
		t.Fatalf("expected persisted RoutingJSON to contain \"rules\":[], got %s", storedNode.RoutingJSON)
	}

	// 3. Master (nodeID=0) with 0 inbounds and omitted rules must also return "rules":[]
	localCfg, err := svc.GetRoutingConfigByNode(ctx, 0)
	if err != nil {
		t.Fatalf("GetRoutingConfigByNode(0) failed: %v", err)
	}
	if localCfg.Rules == nil {
		t.Fatalf("expected non-nil rules for Master, got nil")
	}
	rawLocal, err := json.Marshal(localCfg)
	if err != nil {
		t.Fatalf("marshal local routing failed: %v", err)
	}
	if !strings.Contains(string(rawLocal), `"rules":[]`) {
		t.Fatalf("expected Master JSON to contain \"rules\":[], got %s", string(rawLocal))
	}
}

func TestConfigService_ListInbounds_DerivesRealityPublicKey(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "reality_pbk.db")
	db, err := repository.InitSQLite(dbPath)
	if err != nil {
		t.Fatalf("InitSQLite failed: %v", err)
	}
	if sqlDB, err := db.DB(); err == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}

	inboundRepo := repository.NewInboundRepository(db)
	userRepo := repository.NewUserRepository(db)
	snapshotRepo := repository.NewGormConfigSnapshotRepository(db)
	compiler := xray.NewXrayCompiler(8080)
	svc := service.NewConfigService(nil, nil, inboundRepo, userRepo, snapshotRepo, compiler)

	kp, err := svc.GenerateRealityKeyPair()
	if err != nil {
		t.Fatalf("GenerateRealityKeyPair failed: %v", err)
	}

	ctx := context.Background()
	falseVal := false
	inboundsToCreate := []*domain.Inbound{
		{
			NodeID:         0,
			Tag:            "local-reality",
			Port:           24443,
			Listen:         "127.0.0.1",
			Protocol:       "vless",
			StreamSettings: fmt.Sprintf(`{"network":"tcp","security":"reality","realitySettings":{"privateKey":"%s","shortIds":["abcd"]}}`, kp.PrivateKey),
			Enabled:        false, // disabled to skip TCP dial wait
		},
		{
			NodeID:         5,
			Tag:            "remote-reality-hidden",
			Port:           24444,
			Listen:         "0.0.0.0",
			Protocol:       "vless",
			StreamSettings: fmt.Sprintf(`{"network":"xhttp","security":"reality","realitySettings":{"privateKey":"%s","shortIds":["ef01"]}}`, kp.PrivateKey),
			Enabled:        true,
			SubExposed:     &falseVal,
		},
		{
			NodeID:         5,
			Tag:            "remote-tls",
			Port:           24445,
			Listen:         "0.0.0.0",
			Protocol:       "trojan",
			StreamSettings: `{"network":"tcp","security":"tls","tlsSettings":{"serverName":"example.test"}}`,
			Enabled:        true,
		},
		{
			NodeID:         5,
			Tag:            "remote-bad-reality",
			Port:           24446,
			Listen:         "0.0.0.0",
			Protocol:       "vless",
			StreamSettings: `{"network":"tcp","security":"reality","realitySettings":{"privateKey":"not-a-valid-key"}}`,
			Enabled:        true,
		},
	}
	for _, ib := range inboundsToCreate {
		if err := inboundRepo.Create(ctx, ib); err != nil {
			t.Fatalf("create inbound %s failed: %v", ib.Tag, err)
		}
	}

	list, err := svc.ListInbounds(ctx)
	if err != nil {
		t.Fatalf("ListInbounds failed: %v", err)
	}
	byTag := make(map[string]domain.Inbound, len(list))
	for _, ib := range list {
		byTag[ib.Tag] = ib
	}

	if got := byTag["local-reality"].RealityPublicKey; got != kp.PublicKey {
		t.Fatalf("expected local-reality pbk=%q, got %q", kp.PublicKey, got)
	}
	if got := byTag["remote-reality-hidden"].RealityPublicKey; got != kp.PublicKey {
		t.Fatalf("expected remote-reality-hidden pbk=%q, got %q", kp.PublicKey, got)
	}
	if got := byTag["remote-tls"].RealityPublicKey; got != "" {
		t.Fatalf("expected empty pbk for tls inbound, got %q", got)
	}
	if got := byTag["remote-bad-reality"].RealityPublicKey; got != "" {
		t.Fatalf("expected empty pbk for invalid privateKey, got %q", got)
	}

	rawRemote, err := json.Marshal(byTag["remote-reality-hidden"])
	if err != nil {
		t.Fatalf("marshal remote reality inbound failed: %v", err)
	}
	if !strings.Contains(string(rawRemote), fmt.Sprintf(`"realityPublicKey":"%s"`, kp.PublicKey)) {
		t.Fatalf("expected JSON to include derived realityPublicKey, got %s", string(rawRemote))
	}
	rawTLS, err := json.Marshal(byTag["remote-tls"])
	if err != nil {
		t.Fatalf("marshal tls inbound failed: %v", err)
	}
	if strings.Contains(string(rawTLS), "realityPublicKey") {
		t.Fatalf("expected realityPublicKey to be omitted for non-reality inbound, got %s", string(rawTLS))
	}
}

type failingConfigStorage struct {
	service.ConfigStorage
	raw          []byte
	failValidate error
	failWrite    error
}

func (f *failingConfigStorage) ReadRawConfig() ([]byte, error) {
	if len(f.raw) > 0 {
		return f.raw, nil
	}
	return []byte(`{"inbounds":[],"outbounds":[{"tag":"direct","protocol":"freedom"}]}`), nil
}

func (f *failingConfigStorage) ValidateConfig(ctx context.Context, raw []byte) error {
	return f.failValidate
}

func (f *failingConfigStorage) WriteConfig(ctx context.Context, raw []byte) error {
	if err := f.ValidateConfig(ctx, raw); err != nil {
		return err
	}
	if f.failWrite != nil {
		return f.failWrite
	}
	f.raw = raw
	return nil
}

func TestConfigService_InboundCRUD_SagaRollback(t *testing.T) {
	ctx := context.Background()
	db, err := repository.InitSQLite(":memory:")
	if err != nil {
		t.Fatalf("InitSQLite failed: %v", err)
	}
	if sqlDB, err := db.DB(); err == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}

	inboundRepo := repository.NewInboundRepository(db)
	userRepo := repository.NewUserRepository(db)
	snapshotRepo := repository.NewGormConfigSnapshotRepository(db)
	compiler := xray.NewXrayCompiler(8080)
	storage := &failingConfigStorage{}
	svc := service.NewConfigService(storage, nil, inboundRepo, userRepo, snapshotRepo, compiler)

	// 1. CreateInbound failure on recompile must roll back DB insertion (using WithoutCancel ctx even if caller ctx cancelled)
	storage.failValidate = errors.New("xray -test validation failed")
	newInb := &domain.Inbound{
		Tag:          "vless-create-fail",
		Port:         14431,
		Listen:       "0.0.0.0",
		Protocol:     "vless",
		SettingsJSON: `{"decryption":"none"}`,
		Enabled:      true,
	}
	if err := svc.CreateInbound(ctx, newInb); err == nil {
		t.Fatalf("expected CreateInbound to fail when ValidateConfig fails")
	}
	if _, err := inboundRepo.GetByTag(ctx, "vless-create-fail"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected created inbound to be rolled back from DB, got err=%v", err)
	}

	// 2. Seed valid inbound + user referencing it, then test UpdateInbound rollback
	storage.failValidate = nil
	validInb := &domain.Inbound{
		Tag:          "vless-saga",
		Port:         14432,
		Listen:       "0.0.0.0",
		Protocol:     "vless",
		Remark:       "before-update",
		SettingsJSON: `{"decryption":"none"}`,
		Enabled:      true,
	}
	if err := svc.CreateInbound(ctx, validInb); err != nil {
		t.Fatalf("seed CreateInbound failed: %v", err)
	}

	storage.failWrite = errors.New("disk full")
	updatedInb := *validInb
	updatedInb.Port = 14499
	updatedInb.Remark = "after-failed-update"
	if err := svc.UpdateInbound(ctx, &updatedInb); err == nil {
		t.Fatalf("expected UpdateInbound to fail when WriteConfig fails")
	}
	gotAfterUpdateFail, err := inboundRepo.GetByID(ctx, validInb.ID)
	if err != nil {
		t.Fatalf("GetByID after UpdateInbound rollback failed: %v", err)
	}
	if gotAfterUpdateFail.Port != 14432 || gotAfterUpdateFail.Remark != "before-update" {
		t.Fatalf("expected UpdateInbound DB rollback to restore port=14432 remark='before-update', got port=%d remark=%q", gotAfterUpdateFail.Port, gotAfterUpdateFail.Remark)
	}

	// 3. Seed user referencing vless-saga + another tag, test DeleteInbound rollback restores BOTH inbound and user tags
	user := &domain.User{
		UUID:        "11111111-1111-1111-1111-111111111111",
		Email:       "saga@example.com",
		InboundTag:  "vless-saga",
		InboundTags: "vless-saga,other-tag",
		SubToken:    "tok-saga-1",
		Enabled:     true,
	}
	if err := userRepo.Create(ctx, user); err != nil {
		t.Fatalf("create user failed: %v", err)
	}

	if err := svc.DeleteInbound(ctx, validInb.ID); err == nil {
		t.Fatalf("expected DeleteInbound to fail when WriteConfig fails")
	}
	restoredInb, err := inboundRepo.GetByID(ctx, validInb.ID)
	if err != nil || restoredInb == nil {
		t.Fatalf("expected deleted inbound to be restored on rollback, got err=%v", err)
	}
	restoredUser, err := userRepo.GetByID(ctx, user.ID)
	if err != nil {
		t.Fatalf("GetByID user failed: %v", err)
	}
	if restoredUser.InboundTags != "vless-saga,other-tag" || restoredUser.InboundTag != "vless-saga" {
		t.Fatalf("expected user inbound tags rolled back to 'vless-saga,other-tag'/'vless-saga', got (%q, %q)", restoredUser.InboundTags, restoredUser.InboundTag)
	}
}

func TestConfigService_DeleteInbound_CascadesUsersAndVlessRoutes(t *testing.T) {
	ctx := context.Background()
	db, err := repository.InitSQLite(":memory:")
	if err != nil {
		t.Fatalf("InitSQLite failed: %v", err)
	}
	if sqlDB, err := db.DB(); err == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}

	inboundRepo := repository.NewInboundRepository(db)
	userRepo := repository.NewUserRepository(db)
	snapshotRepo := repository.NewGormConfigSnapshotRepository(db)
	compiler := xray.NewXrayCompiler(8080)
	storage := &failingConfigStorage{
		raw: []byte(`{
			"inbounds": [],
			"outbounds": [{"tag": "direct", "protocol": "freedom"}, {"tag": "jp-out", "protocol": "freedom"}],
			"routing": {
				"domainStrategy": "IPIfNonMatch",
				"rules": [
					{"type": "field", "inboundTag": ["vless-del"], "vlessRoute": "7", "outboundTag": "jp-out"},
					{"type": "field", "domain": ["geosite:cn"], "outboundTag": "direct"}
				]
			}
		}`),
	}
	svc := service.NewConfigService(storage, nil, inboundRepo, userRepo, snapshotRepo, compiler)

	inbDel := &domain.Inbound{
		Tag:           "vless-del",
		Port:          14440,
		Listen:        "0.0.0.0",
		Protocol:      "vless",
		SettingsJSON:  `{"decryption":"none"}`,
		SubRoutesJson: `[{"routeId":7,"name":"JP","outboundTag":"jp-out","enabled":true}]`,
		Enabled:       true,
	}
	inbKeep := &domain.Inbound{
		Tag:          "vless-keep",
		Port:         14441,
		Listen:       "0.0.0.0",
		Protocol:     "vless",
		SettingsJSON: `{"decryption":"none"}`,
		Enabled:      true,
	}
	if err := svc.CreateInbound(ctx, inbDel); err != nil {
		t.Fatalf("create inbDel failed: %v", err)
	}
	if err := svc.CreateInbound(ctx, inbKeep); err != nil {
		t.Fatalf("create inbKeep failed: %v", err)
	}

	uMulti := &domain.User{
		UUID:        "22222222-2222-2222-2222-222222222221",
		Email:       "multi@example.com",
		InboundTag:  "vless-del",
		InboundTags: "vless-del,vless-keep",
		SubToken:    "tok-multi-1",
		Enabled:     true,
	}
	uPrefix := &domain.User{
		UUID:        "22222222-2222-2222-2222-222222222222",
		Email:       "prefix@example.com",
		InboundTag:  "vless-del-2",
		InboundTags: "vless-del-2",
		SubToken:    "tok-prefix-1",
		Enabled:     true,
	}
	if err := userRepo.Create(ctx, uMulti); err != nil {
		t.Fatalf("create uMulti failed: %v", err)
	}
	if err := userRepo.Create(ctx, uPrefix); err != nil {
		t.Fatalf("create uPrefix failed: %v", err)
	}

	if err := svc.DeleteInbound(ctx, inbDel.ID); err != nil {
		t.Fatalf("DeleteInbound failed: %v", err)
	}

	uMultiAfter, err := userRepo.GetByID(ctx, uMulti.ID)
	if err != nil {
		t.Fatalf("GetByID uMulti failed: %v", err)
	}
	if uMultiAfter.InboundTags != "vless-keep" || uMultiAfter.InboundTag != "vless-keep" {
		t.Fatalf("expected uMulti tags cleaned to 'vless-keep', got (%q, %q)", uMultiAfter.InboundTags, uMultiAfter.InboundTag)
	}

	uPrefixAfter, err := userRepo.GetByID(ctx, uPrefix.ID)
	if err != nil {
		t.Fatalf("GetByID uPrefix failed: %v", err)
	}
	if uPrefixAfter.InboundTags != "vless-del-2" || uPrefixAfter.InboundTag != "vless-del-2" {
		t.Fatalf("expected uPrefix tags untouched, got (%q, %q)", uPrefixAfter.InboundTags, uPrefixAfter.InboundTag)
	}

	routing, err := svc.GetRoutingConfig(ctx)
	if err != nil {
		t.Fatalf("GetRoutingConfig failed: %v", err)
	}
	for _, r := range routing.Rules {
		if r.VlessRoute == "7" {
			t.Fatalf("expected zombie VlessRoute rule for deleted inbound to be removed, still got: %+v", r)
		}
	}
}

func TestConfigService_RWMutexAndBoundedPortProbe(t *testing.T) {
	inbounds := make([]domain.Inbound, 0, 24)
	for i := 0; i < 24; i++ {
		inbounds = append(inbounds, domain.Inbound{
			ID:       uint(i + 1),
			NodeID:   0,
			Tag:      fmt.Sprintf("local-tcp-%d", i),
			Listen:   "127.0.0.1",
			Port:     65000 - i, // closed ephemeral ports, quick connection refused or timeout
			Protocol: "vless",
			Enabled:  true,
		})
	}
	inbRepo := &mockInboundRepoWithList{inbounds: inbounds}
	userRepo := &mockUserRepoForConfig{}
	cfgStorage := &mockConfigStorageWithContent{
		content: []byte(`{"inbounds":[],"outbounds":[{"tag":"direct","protocol":"freedom"}],"routing":{"domainStrategy":"IPIfNonMatch","rules":[]},"dns":{"servers":["8.8.8.8"]}}`),
	}
	compiler := xray.NewXrayCompiler(10085)
	svc := service.NewConfigService(cfgStorage, nil, inbRepo, userRepo, nil, compiler)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Concurrent RLock readers alongside writers must run cleanly under -race without deadlock.
	var wg sync.WaitGroup
	for r := 0; r < 6; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 5; j++ {
				list, err := svc.ListInbounds(ctx)
				if err != nil || len(list) != 24 {
					t.Errorf("ListInbounds failed: len=%d err=%v", len(list), err)
					return
				}
				if _, err := svc.ListOutbounds(ctx); err != nil {
					t.Errorf("ListOutbounds failed: %v", err)
					return
				}
				if _, err := svc.GetRoutingConfig(ctx); err != nil {
					t.Errorf("GetRoutingConfig failed: %v", err)
					return
				}
				if _, err := svc.GetDNSConfig(ctx); err != nil {
					t.Errorf("GetDNSConfig failed: %v", err)
					return
				}
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for j := 0; j < 3; j++ {
			_ = svc.SaveOutbound(ctx, domain.Outbound{Tag: "direct", Protocol: "freedom"})
		}
	}()
	wg.Wait()

	// Canceled context must terminate ListInbounds probing immediately without panic.
	canceledCtx, cancelNow := context.WithCancel(context.Background())
	cancelNow()
	if list, err := svc.ListInbounds(canceledCtx); err != nil || len(list) != 24 {
		t.Fatalf("expected ListInbounds with canceled ctx to return 24 items cleanly, got len=%d err=%v", len(list), err)
	}
}

func TestConfigService_SaveRoutingConfigByNode_NormalizesThroughPipeline(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "remote_routing_norm.db")
	db, err := repository.InitSQLite(dbPath)
	if err != nil {
		t.Fatalf("InitSQLite failed: %v", err)
	}
	if sqlDB, err := db.DB(); err == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}
	nodeRepo := repository.NewNodeRepository(db)
	inboundRepo := repository.NewInboundRepository(db)
	userRepo := repository.NewUserRepository(db)
	snapRepo := repository.NewGormConfigSnapshotRepository(db)
	cfgMgr := &syncConfigStorage{content: []byte(`{"inbounds":[],"outbounds":[{"tag":"direct","protocol":"freedom"}]}`)}
	compiler := xray.NewXrayCompiler(10085)

	svc := service.NewConfigService(cfgMgr, nil, inboundRepo, userRepo, snapRepo, compiler).WithNodeRepo(nodeRepo)
	ctx := context.Background()

	node := &domain.Node{Name: "edge-norm", Host: "198.51.100.42", TokenHash: "hash-norm-1", TokenPrefix: "hashnorm", Enabled: true}
	if err := nodeRepo.Create(ctx, node); err != nil {
		t.Fatalf("create node failed: %v", err)
	}

	dupRule := domain.RoutingRule{Type: "field", Domain: []string{"geosite:cn"}, OutboundTag: "direct"}
	apiRule := domain.RoutingRule{Type: "field", InboundTag: []string{"api"}, OutboundTag: "api"}
	if err := svc.SaveRoutingConfigByNode(ctx, node.ID, &domain.RoutingConfig{
		DomainStrategy: "",
		Rules:          []domain.RoutingRule{apiRule, dupRule, dupRule},
	}); err != nil {
		t.Fatalf("SaveRoutingConfigByNode failed: %v", err)
	}

	stored, err := nodeRepo.GetByID(ctx, node.ID)
	if err != nil {
		t.Fatalf("GetByID failed: %v", err)
	}
	var persisted domain.RoutingConfig
	if err := json.Unmarshal([]byte(stored.RoutingJSON), &persisted); err != nil {
		t.Fatalf("unmarshal persisted RoutingJSON failed: %v", err)
	}
	if persisted.DomainStrategy != "IPIfNonMatch" {
		t.Fatalf("expected default DomainStrategy=IPIfNonMatch, got %q", persisted.DomainStrategy)
	}
	if len(persisted.Rules) != 1 || len(persisted.Rules[0].Domain) != 1 || persisted.Rules[0].Domain[0] != "geosite:cn" {
		t.Fatalf("expected api rule stripped and duplicate rules deduplicated to 1 rule, got %+v", persisted.Rules)
	}
}

func TestConfigService_ListInbounds_ProbeCacheAndInvalidation(t *testing.T) {
	ctx := context.Background()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to listen on 127.0.0.1: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port

	sup := &mockStatusSupervisor{active: true}
	repo := &mockInboundRepoWithList{
		inbounds: []domain.Inbound{
			{Tag: "cached-tcp", Listen: "127.0.0.1", Port: port, Protocol: "vless", Enabled: true},
		},
	}
	svc := service.NewConfigService(&mockConfigStorage{}, sup, repo, nil, nil, nil)
	svc.SetProbeCacheTTL(5 * time.Second)

	first, err := svc.ListInbounds(ctx)
	if err != nil {
		t.Fatalf("first ListInbounds failed: %v", err)
	}
	if len(first) != 1 || !first[0].IsAlive {
		t.Fatalf("expected listener alive on first probe, got %+v", first)
	}

	// Close the listener; within TTL, cached probe result should still report alive without re-dialing.
	_ = ln.Close()
	cached, err := svc.ListInbounds(ctx)
	if err != nil {
		t.Fatalf("cached ListInbounds failed: %v", err)
	}
	if len(cached) != 1 || !cached[0].IsAlive {
		t.Fatalf("expected cached alive result within TTL, got %+v", cached)
	}

	// Explicit invalidation (e.g., via RestartService) must immediately observe closed port.
	if err := svc.RestartService(ctx); err != nil {
		t.Fatalf("RestartService failed: %v", err)
	}
	afterInvalidate, err := svc.ListInbounds(ctx)
	if err != nil {
		t.Fatalf("post-invalidation ListInbounds failed: %v", err)
	}
	if len(afterInvalidate) != 1 || afterInvalidate[0].IsAlive {
		t.Fatalf("expected closed listener after invalidation, got %+v", afterInvalidate)
	}
}







