package telegram_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"panel/internal/adapter/repository"
	"panel/internal/adapter/telegram"
	"panel/internal/adapter/xray"
	"panel/internal/adapter/xray/proto"
	panelDomain "panel/internal/domain"
	"panel/internal/service"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestBotHandler_LifecycleNilBot(t *testing.T) {
	adapter := telegram.NewBotAdapter("", 0)
	_ = adapter.Init()

	handler := telegram.NewBotHandler(adapter, nil, nil, nil, nil, nil, "http://localhost")

	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)

	go func() {
		errCh <- handler.Start(ctx)
	}()

	time.Sleep(20 * time.Millisecond)
	cancel()

	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("expected nil error on cancel, got: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("BotHandler failed to stop within timeout")
	}
}

func TestBotHandler_StartPollingCompatibility(t *testing.T) {
	adapter := telegram.NewBotAdapter("", 0)
	_ = adapter.Init()

	handler := telegram.NewBotHandler(adapter, nil, nil, nil, nil, nil, "http://localhost")

	ctx, cancel := context.WithCancel(context.Background())
	handler.StartPolling(ctx)

	time.Sleep(20 * time.Millisecond)
	cancel()
	// Just verify no panic/hang
	time.Sleep(50 * time.Millisecond)
}

func TestBotHandler_LifecycleActiveLongPolling(t *testing.T) {
	longPollStarted := make(chan struct{}, 1)
	requestCanceled := make(chan struct{}, 1)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(r.URL.Path, "getMe") {
			_, _ = w.Write([]byte(`{"ok":true,"result":{"id":123,"is_bot":true,"first_name":"TestBot","username":"test_bot"}}`))
			return
		}
		if strings.Contains(r.URL.Path, "getMyCommands") || strings.Contains(r.URL.Path, "setMyCommands") {
			_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
			return
		}
		if strings.Contains(r.URL.Path, "getUpdates") {
			_, _ = io.ReadAll(r.Body)
			select {
			case longPollStarted <- struct{}{}:
			default:
			}
			// Simulate long-poll waiting for updates or client cancellation
			select {
			case <-r.Context().Done():
				select {
				case requestCanceled <- struct{}{}:
				default:
				}
				return
			case <-time.After(10 * time.Second):
				_, _ = w.Write([]byte(`{"ok":true,"result":[]}`))
				return
			}
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
	}))
	defer server.Close()

	endpoint := server.URL + "/bot%s/%s"
	bot, err := tgbotapi.NewBotAPIWithAPIEndpoint("123456:ABC-DEF1234ghIkl-zyx57W2v1u123ew11", endpoint)
	if err != nil {
		t.Fatalf("failed to init mock bot: %v", err)
	}

	adapter := telegram.NewBotAdapter("", 0)
	adapter.SetBotForTest(bot)

	handler := telegram.NewBotHandler(adapter, nil, nil, nil, nil, nil, "http://localhost")

	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)

	go func() {
		errCh <- handler.Start(ctx)
	}()

	// Wait for long polling to actually connect to the server
	select {
	case <-longPollStarted:
	case <-time.After(3 * time.Second):
		cancel()
		t.Fatal("long polling did not start within timeout")
	}

	// Now cancel context - this should immediately cancel the HTTP request and exit Start
	cancelStart := time.Now()
	cancel()

	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("expected nil error on cancel, got: %v", err)
		}
	case <-time.After(1 * time.Second):
		t.Fatal("handler.Start did not stop within 1 second; long-polling was not interrupted!")
	}

	elapsed := time.Since(cancelStart)
	if elapsed > 800*time.Millisecond {
		t.Errorf("expected instant cancellation, took %v", elapsed)
	}

	// Verify server observed client cancellation
	select {
	case <-requestCanceled:
		// Success: HTTP request was cleanly canceled at transport layer
	case <-time.After(500 * time.Millisecond):
		t.Error("HTTP server did not observe client request cancellation")
	}
}

func TestParseAddUserCommand(t *testing.T) {
	tests := []struct {
		name        string
		args        string
		wantEmail   string
		wantBytes   int64
		wantExpire  int
		wantErr     bool
	}{
		{
			name:       "valid email only (defaults)",
			args:       "user@example.com",
			wantEmail:  "user@example.com",
			wantBytes:  0,
			wantExpire: 0,
			wantErr:    false,
		},
		{
			name:       "valid email with GB",
			args:       "user@example.com 10",
			wantEmail:  "user@example.com",
			wantBytes:  10 * 1024 * 1024 * 1024,
			wantExpire: 0,
			wantErr:    false,
		},
		{
			name:       "valid email with GB and days",
			args:       "user@example.com 50 30",
			wantEmail:  "user@example.com",
			wantBytes:  50 * 1024 * 1024 * 1024,
			wantExpire: 30,
			wantErr:    false,
		},
		{
			name:       "valid with extra spaces",
			args:       "   admin@test.org    20    60   ",
			wantEmail:  "admin@test.org",
			wantBytes:  20 * 1024 * 1024 * 1024,
			wantExpire: 60,
			wantErr:    false,
		},
		{
			name:    "empty args",
			args:    "",
			wantErr: true,
		},
		{
			name:    "spaces only",
			args:    "    ",
			wantErr: true,
		},
		{
			name:    "invalid email format without at",
			args:    "not-an-email 10 30",
			wantErr: true,
		},
		{
			name:    "invalid email format no domain",
			args:    "user@ 10 30",
			wantErr: true,
		},
		{
			name:    "non-numeric GB",
			args:    "user@example.com abc 30",
			wantErr: true,
		},
		{
			name:    "negative GB",
			args:    "user@example.com -10 30",
			wantErr: true,
		},
		{
			name:    "non-numeric days",
			args:    "user@example.com 10 xyz",
			wantErr: true,
		},
		{
			name:    "negative days",
			args:    "user@example.com 10 -5",
			wantErr: true,
		},
		{
			name:    "too many arguments",
			args:    "user@example.com 10 30 extra",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			email, totalBytes, expireDays, err := telegram.ParseAddUserCommand(tt.args)
			if (err != nil) != tt.wantErr {
				t.Fatalf("ParseAddUserCommand() error = %v, wantErr %v", err, tt.wantErr)
			}
			if !tt.wantErr {
				if email != tt.wantEmail {
					t.Errorf("email = %v, want %v", email, tt.wantEmail)
				}
				if totalBytes != tt.wantBytes {
					t.Errorf("totalBytes = %v, want %v", totalBytes, tt.wantBytes)
				}
				if expireDays != tt.wantExpire {
					t.Errorf("expireDays = %v, want %v", expireDays, tt.wantExpire)
				}
			}
		})
	}
}

func TestParseCallbackData(t *testing.T) {
	tests := []struct {
		name       string
		data       string
		wantDomain string
		wantAction string
		wantTarget uint
		wantErr    bool
	}{
		{
			name:       "status:refresh",
			data:       "status:refresh",
			wantDomain: "status",
			wantAction: "refresh",
			wantTarget: 0,
			wantErr:    false,
		},
		{
			name:       "status:restart",
			data:       "status:restart",
			wantDomain: "status",
			wantAction: "restart",
			wantTarget: 0,
			wantErr:    false,
		},
		{
			name:       "user:toggle:12",
			data:       "user:toggle:12",
			wantDomain: "user",
			wantAction: "toggle",
			wantTarget: 12,
			wantErr:    false,
		},
		{
			name:       "user:reset:99",
			data:       "user:reset:99",
			wantDomain: "user",
			wantAction: "reset",
			wantTarget: 99,
			wantErr:    false,
		},
		{
			name:       "user:sub:1",
			data:       "user:sub:1",
			wantDomain: "user",
			wantAction: "sub",
			wantTarget: 1,
			wantErr:    false,
		},
		{
			name:       "user:refresh:42",
			data:       "user:refresh:42",
			wantDomain: "user",
			wantAction: "refresh",
			wantTarget: 42,
			wantErr:    false,
		},
		{
			name:    "empty string",
			data:    "",
			wantErr: true,
		},
		{
			name:    "single segment",
			data:    "status",
			wantErr: true,
		},
		{
			name:    "empty domain",
			data:    ":refresh",
			wantErr: true,
		},
		{
			name:    "empty action",
			data:    "status:",
			wantErr: true,
		},
		{
			name:    "four segments",
			data:    "user:toggle:12:extra",
			wantErr: true,
		},
		{
			name:    "user action missing target id",
			data:    "user:toggle",
			wantErr: true,
		},
		{
			name:    "user action non-numeric target id",
			data:    "user:toggle:abc",
			wantErr: true,
		},
		{
			name:    "user action negative target id",
			data:    "user:toggle:-5",
			wantErr: true,
		},
		{
			name:    "user action zero target id",
			data:    "user:toggle:0",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d, a, id, err := telegram.ParseCallbackData(tt.data)
			if (err != nil) != tt.wantErr {
				t.Fatalf("ParseCallbackData() error = %v, wantErr %v", err, tt.wantErr)
			}
			if !tt.wantErr {
				if d != tt.wantDomain {
					t.Errorf("domain = %v, want %v", d, tt.wantDomain)
				}
				if a != tt.wantAction {
					t.Errorf("action = %v, want %v", a, tt.wantAction)
				}
				if id != tt.wantTarget {
					t.Errorf("targetID = %v, want %v", id, tt.wantTarget)
				}
			}
		})
	}
}

func TestRenderStatusCard(t *testing.T) {
	metrics := &panelDomain.SystemMetrics{
		CPUUsagePercent: 15.5,
		MemoryUsedBytes:  4 * 1024 * 1024 * 1024,
		MemoryTotalBytes: 8 * 1024 * 1024 * 1024,
		MemoryUsagePct:   50.0,
		DiskUsedBytes:    20 * 1024 * 1024 * 1024,
		DiskTotalBytes:   100 * 1024 * 1024 * 1024,
		DiskUsagePct:     20.0,
		NetUpSpeedBps:    1024 * 1024 * 2.5,
		NetDownSpeedBps:  1024 * 1024 * 10.5,
		UptimeSeconds:    7200,
	}
	svcStatus := panelDomain.ServiceStatus{
		Active:   true,
		SubState: "running",
	}
	updateTime := time.Date(2026, 9, 20, 18, 0, 0, 0, time.Local)
	xrayVer := "1.8.24"

	text, keyboard := telegram.RenderStatusCard(metrics, svcStatus, xrayVer, updateTime)

	if !strings.Contains(text, "15.5%") {
		t.Errorf("expected text to contain CPU usage, got: %s", text)
	}
	if !strings.Contains(text, "🟢 正常运行") {
		t.Errorf("expected text to contain active status, got: %s", text)
	}
	if !strings.Contains(text, "1.8.24") {
		t.Errorf("expected text to contain version, got: %s", text)
	}
	if !strings.Contains(text, "2026-09-20 18:00:00") {
		t.Errorf("expected text to contain formatted time, got: %s", text)
	}

	// Verify keyboard layout
	if len(keyboard.InlineKeyboard) != 1 {
		t.Fatalf("expected 1 row of inline keyboard, got %d", len(keyboard.InlineKeyboard))
	}
	row := keyboard.InlineKeyboard[0]
	if len(row) != 2 {
		t.Fatalf("expected 2 buttons in first row, got %d", len(row))
	}
	if *row[0].CallbackData != "status:refresh" {
		t.Errorf("expected button 0 callback data 'status:refresh', got %s", *row[0].CallbackData)
	}
	if *row[1].CallbackData != "status:restart" {
		t.Errorf("expected button 1 callback data 'status:restart', got %s", *row[1].CallbackData)
	}
}

func TestRenderUserCard(t *testing.T) {
	now := time.Now()

	t.Run("active user with limit and expire", func(t *testing.T) {
		user := &panelDomain.User{
			ID:         42,
			Email:      "active@example.com",
			UUID:       "550e8400-e29b-41d4-a716-446655440000",
			Enabled:    true,
			TotalBytes: 100 * 1024 * 1024 * 1024,
			UpBytes:    10 * 1024 * 1024 * 1024,
			DownBytes:  20 * 1024 * 1024 * 1024,
			ExpireTime: now.Add(48 * time.Hour).UnixMilli(),
			ResetDay:   1,
		}

		text, keyboard := telegram.RenderUserCard(user, "https://sub.example.com")
		if !strings.Contains(text, "active@example.com") {
			t.Errorf("missing email in text: %s", text)
		}
		if !strings.Contains(text, "🟢 正常") {
			t.Errorf("expected status '🟢 正常', got: %s", text)
		}
		if !strings.Contains(text, "30.00 GB / 100.00 GB") {
			t.Errorf("expected traffic format, got: %s", text)
		}
		if !strings.Contains(text, "每月 1 号") {
			t.Errorf("expected reset day info, got: %s", text)
		}

		// Verify 2 rows of buttons
		if len(keyboard.InlineKeyboard) != 2 {
			t.Fatalf("expected 2 rows, got %d", len(keyboard.InlineKeyboard))
		}
		// Row 1: toggle (Disable) & reset
		if !strings.Contains(keyboard.InlineKeyboard[0][0].Text, "禁用") {
			t.Errorf("expected '禁用' button for active user, got: %s", keyboard.InlineKeyboard[0][0].Text)
		}
		if *keyboard.InlineKeyboard[0][0].CallbackData != "user:toggle:42" {
			t.Errorf("wrong callback data: %s", *keyboard.InlineKeyboard[0][0].CallbackData)
		}
		if *keyboard.InlineKeyboard[0][1].CallbackData != "user:reset:42" {
			t.Errorf("wrong callback data: %s", *keyboard.InlineKeyboard[0][1].CallbackData)
		}
		// Row 2: sub & refresh
		if *keyboard.InlineKeyboard[1][0].CallbackData != "user:sub:42" {
			t.Errorf("wrong callback data: %s", *keyboard.InlineKeyboard[1][0].CallbackData)
		}
		if *keyboard.InlineKeyboard[1][1].CallbackData != "user:refresh:42" {
			t.Errorf("wrong callback data: %s", *keyboard.InlineKeyboard[1][1].CallbackData)
		}
	})

	t.Run("disabled user", func(t *testing.T) {
		user := &panelDomain.User{
			ID:      7,
			Email:   "disabled@example.com",
			Enabled: false,
		}
		text, keyboard := telegram.RenderUserCard(user, "https://sub.example.com")
		if !strings.Contains(text, "🔴 已禁用") {
			t.Errorf("expected status '🔴 已禁用', got: %s", text)
		}
		if !strings.Contains(keyboard.InlineKeyboard[0][0].Text, "启用") {
			t.Errorf("expected '启用' button for disabled user, got: %s", keyboard.InlineKeyboard[0][0].Text)
		}
		if *keyboard.InlineKeyboard[0][0].CallbackData != "user:toggle:7" {
			t.Errorf("wrong callback data: %s", *keyboard.InlineKeyboard[0][0].CallbackData)
		}
	})

	t.Run("traffic exceeded user", func(t *testing.T) {
		user := &panelDomain.User{
			ID:         10,
			Email:      "exceeded@example.com",
			Enabled:    true,
			TotalBytes: 50 * 1024 * 1024 * 1024,
			UpBytes:    30 * 1024 * 1024 * 1024,
			DownBytes:  25 * 1024 * 1024 * 1024,
		}
		text, _ := telegram.RenderUserCard(user, "https://sub.example.com")
		if !strings.Contains(text, "⚠️ 流量超额") {
			t.Errorf("expected status '⚠️ 流量超额', got: %s", text)
		}
	})

	t.Run("expired user", func(t *testing.T) {
		user := &panelDomain.User{
			ID:         11,
			Email:      "expired@example.com",
			Enabled:    true,
			ExpireTime: now.Add(-1 * time.Hour).UnixMilli(),
		}
		text, _ := telegram.RenderUserCard(user, "https://sub.example.com")
		if !strings.Contains(text, "⚠️ 已过期") {
			t.Errorf("expected status '⚠️ 已过期', got: %s", text)
		}
	})

	t.Run("unlimited and never expire", func(t *testing.T) {
		user := &panelDomain.User{
			ID:         12,
			Email:      "unlimited@example.com",
			Enabled:    true,
			TotalBytes: 0,
			ExpireTime: 0,
			ResetDay:   0,
		}
		text, _ := telegram.RenderUserCard(user, "https://sub.example.com")
		if !strings.Contains(text, "无限制") {
			t.Errorf("expected '无限制', got: %s", text)
		}
		if !strings.Contains(text, "永不过期") {
			t.Errorf("expected '永不过期', got: %s", text)
		}
		if !strings.Contains(text, "不重置") {
			t.Errorf("expected '不重置', got: %s", text)
		}
	})
}

// ============================================================================
// M3: Telegram BotAPI Mock HTTP 测试基础设施与交互回归测试
// ============================================================================

type capturedRequest struct {
	Endpoint string
	Params   map[string]string
}

type tgUpdatesResponse struct {
	Ok     bool              `json:"ok"`
	Result []tgbotapi.Update `json:"result"`
}

type mockTelegramServer struct {
	server      *httptest.Server
	updateCh    chan tgbotapi.Update
	sentMsgs    chan capturedRequest
	editMsgs    chan capturedRequest
	answeredCbs chan capturedRequest
	updateSeq   int64
}

func newMockTelegramServer(t *testing.T) *mockTelegramServer {
	t.Helper()
	mts := &mockTelegramServer{
		updateCh:    make(chan tgbotapi.Update, 100),
		sentMsgs:    make(chan capturedRequest, 100),
		editMsgs:    make(chan capturedRequest, 100),
		answeredCbs: make(chan capturedRequest, 100),
	}

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		if strings.Contains(r.URL.Path, "getMe") {
			_, _ = w.Write([]byte(`{"ok":true,"result":{"id":123,"is_bot":true,"first_name":"TestBot","username":"test_bot"}}`))
			return
		}
		if strings.Contains(r.URL.Path, "getMyCommands") || strings.Contains(r.URL.Path, "setMyCommands") {
			_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
			return
		}
		if strings.Contains(r.URL.Path, "getUpdates") {
			select {
			case up := <-mts.updateCh:
				resp := tgUpdatesResponse{
					Ok:     true,
					Result: []tgbotapi.Update{up},
				}
				data, _ := json.Marshal(resp)
				_, _ = w.Write(data)
				return
			case <-r.Context().Done():
				return
			case <-time.After(50 * time.Millisecond):
				_, _ = w.Write([]byte(`{"ok":true,"result":[]}`))
				return
			}
		}

		params := make(map[string]string)
		if strings.Contains(r.Header.Get("Content-Type"), "multipart/form-data") {
			_ = r.ParseMultipartForm(10 << 20)
		} else {
			_ = r.ParseForm()
		}
		for k, v := range r.Form {
			if len(v) > 0 {
				params[k] = v[0]
			}
		}

		if strings.Contains(r.URL.Path, "sendMessage") {
			mts.sentMsgs <- capturedRequest{Endpoint: "sendMessage", Params: params}
			_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":1001,"date":1600000000,"chat":{"id":123}}}`))
			return
		}
		if strings.Contains(r.URL.Path, "editMessageText") {
			mts.editMsgs <- capturedRequest{Endpoint: "editMessageText", Params: params}
			_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":1001,"date":1600000000,"chat":{"id":123}}}`))
			return
		}
		if strings.Contains(r.URL.Path, "answerCallbackQuery") {
			mts.answeredCbs <- capturedRequest{Endpoint: "answerCallbackQuery", Params: params}
			_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
			return
		}

		_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
	})

	mts.server = httptest.NewServer(handler)
	return mts
}

func (s *mockTelegramServer) SendMessageUpdate(chatID int64, text string) {
	seq := atomic.AddInt64(&s.updateSeq, 1)
	words := strings.Split(text, " ")
	cmdLen := 0
	if strings.HasPrefix(text, "/") {
		cmdLen = len(words[0])
	}

	var entities []tgbotapi.MessageEntity
	if cmdLen > 0 {
		entities = append(entities, tgbotapi.MessageEntity{
			Type:   "bot_command",
			Offset: 0,
			Length: cmdLen,
		})
	}

	s.updateCh <- tgbotapi.Update{
		UpdateID: int(seq),
		Message: &tgbotapi.Message{
			MessageID: int(seq * 10),
			Chat:      &tgbotapi.Chat{ID: chatID},
			From:      &tgbotapi.User{ID: chatID, UserName: "tester"},
			Text:      text,
			Entities:  entities,
		},
	}
}

func (s *mockTelegramServer) SendCallbackUpdate(fromID int64, chatID int64, msgID int, data string) {
	seq := atomic.AddInt64(&s.updateSeq, 1)
	s.updateCh <- tgbotapi.Update{
		UpdateID: int(seq),
		CallbackQuery: &tgbotapi.CallbackQuery{
			ID:   fmt.Sprintf("cb-%d", seq),
			From: &tgbotapi.User{ID: fromID, UserName: "tester"},
			Data: data,
			Message: &tgbotapi.Message{
				MessageID: msgID,
				Chat:      &tgbotapi.Chat{ID: chatID},
			},
		},
	}
}

func (s *mockTelegramServer) WaitSentMsg(t *testing.T, timeout time.Duration) capturedRequest {
	t.Helper()
	select {
	case req := <-s.sentMsgs:
		return req
	case <-time.After(timeout):
		t.Fatalf("timed out waiting for sendMessage")
		return capturedRequest{}
	}
}

func (s *mockTelegramServer) WaitEditMsg(t *testing.T, timeout time.Duration) capturedRequest {
	t.Helper()
	select {
	case req := <-s.editMsgs:
		return req
	case <-time.After(timeout):
		t.Fatalf("timed out waiting for editMessageText")
		return capturedRequest{}
	}
}

func (s *mockTelegramServer) WaitAnswerCb(t *testing.T, timeout time.Duration) capturedRequest {
	t.Helper()
	select {
	case req := <-s.answeredCbs:
		return req
	case <-time.After(timeout):
		t.Fatalf("timed out waiting for answerCallbackQuery")
		return capturedRequest{}
	}
}

type mockHostMonitor struct {
	metrics *panelDomain.SystemMetrics
	err     error
}

func (m *mockHostMonitor) GetSystemMetrics(ctx context.Context) (*panelDomain.SystemMetrics, error) {
	return m.metrics, m.err
}

func (m *mockHostMonitor) GetNetworkSpeed(ctx context.Context) (uint64, uint64, error) {
	return 1024, 2048, nil
}

type mockXrayManager struct {
	mu           sync.Mutex
	status       panelDomain.ServiceStatus
	version      string
	restartFunc  func(ctx context.Context) error
	restartCalls int
}

func (m *mockXrayManager) GetServiceStatus(ctx context.Context) (panelDomain.ServiceStatus, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.status, nil
}

func (m *mockXrayManager) GetVersion(ctx context.Context) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.version, nil
}

func (m *mockXrayManager) RestartService(ctx context.Context) error {
	m.mu.Lock()
	m.restartCalls++
	fn := m.restartFunc
	m.mu.Unlock()
	if fn != nil {
		return fn(ctx)
	}
	return nil
}

type mockUserService struct {
	mu          sync.Mutex
	users       map[uint]*panelDomain.User
	createCalls []service.CreateUserDTO
	updateCalls []panelDomain.UpdateUserDTO
	resetCalls  []uint
}

func (m *mockUserService) CreateUser(ctx context.Context, dto service.CreateUserDTO) (*panelDomain.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.createCalls = append(m.createCalls, dto)
	u := &panelDomain.User{
		ID:         uint(len(m.users) + 100),
		Email:      dto.Email,
		UUID:       "mock-uuid-1234",
		SubToken:   "sub-token-" + dto.Email,
		TotalBytes: dto.TotalBytes,
		Enabled:    true,
	}
	if dto.ExpireDays > 0 {
		u.ExpireTime = time.Now().AddDate(0, 0, dto.ExpireDays).UnixMilli()
	}
	m.users[u.ID] = u
	return u, nil
}

func (m *mockUserService) UpdateUser(ctx context.Context, id uint, dto panelDomain.UpdateUserDTO) (*panelDomain.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.updateCalls = append(m.updateCalls, dto)
	u, ok := m.users[id]
	if !ok {
		return nil, fmt.Errorf("user not found")
	}
	if dto.Enabled != nil {
		u.Enabled = *dto.Enabled
	}
	return u, nil
}

func (m *mockUserService) SetUserEnabled(ctx context.Context, id uint, enabled bool) (*panelDomain.User, error) {
	return m.UpdateUser(ctx, id, panelDomain.UpdateUserDTO{Enabled: &enabled})
}

func (m *mockUserService) ResetTraffic(ctx context.Context, id uint) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.resetCalls = append(m.resetCalls, id)
	u, ok := m.users[id]
	if !ok {
		return fmt.Errorf("user not found")
	}
	u.UpBytes = 0
	u.DownBytes = 0
	return nil
}

func (m *mockUserService) GetByID(ctx context.Context, id uint) (*panelDomain.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[id]
	if !ok {
		return nil, fmt.Errorf("user not found")
	}
	cp := *u
	return &cp, nil
}

func (m *mockUserService) GetByEmail(ctx context.Context, email string) (*panelDomain.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, u := range m.users {
		if u.Email == email {
			cp := *u
			return &cp, nil
		}
	}
	return nil, fmt.Errorf("user not found")
}

type mockInboundRepo struct {
	inbounds []panelDomain.Inbound
}

func (m *mockInboundRepo) Create(ctx context.Context, inbound *panelDomain.Inbound) error { return nil }
func (m *mockInboundRepo) Update(ctx context.Context, inbound *panelDomain.Inbound) error { return nil }
func (m *mockInboundRepo) Delete(ctx context.Context, id uint) error                      { return nil }
func (m *mockInboundRepo) GetByID(ctx context.Context, id uint) (*panelDomain.Inbound, error) {
	return nil, nil
}
func (m *mockInboundRepo) GetByTag(ctx context.Context, tag string) (*panelDomain.Inbound, error) {
	return nil, nil
}
func (m *mockInboundRepo) ListAll(ctx context.Context) ([]panelDomain.Inbound, error) {
	return m.inbounds, nil
}
func (m *mockInboundRepo) FindByNodeID(ctx context.Context, nodeID uint) ([]panelDomain.Inbound, error) {
	var matched []panelDomain.Inbound
	for _, in := range m.inbounds {
		if in.NodeID == nodeID {
			matched = append(matched, in)
		}
	}
	return matched, nil
}
func (m *mockInboundRepo) AddTraffic(ctx context.Context, tag string, upBytes, downBytes int64) error {
	return nil
}

type testEnv struct {
	server      *mockTelegramServer
	bot         *tgbotapi.BotAPI
	adapter     *telegram.BotAdapter
	handler     *telegram.BotHandler
	userSvc     *mockUserService
	xrayManager *mockXrayManager
	monitor     *mockHostMonitor
	inboundRepo *mockInboundRepo
	adminChatID int64
	cancel      context.CancelFunc
	errCh       chan error
}

func setupTestEnv(t *testing.T, adminChatID int64) *testEnv {
	t.Helper()
	server := newMockTelegramServer(t)

	endpoint := server.server.URL + "/bot%s/%s"
	bot, err := tgbotapi.NewBotAPIWithAPIEndpoint("123456:ABC-DEF1234ghIkl-zyx57W2v1u123ew11", endpoint)
	if err != nil {
		t.Fatalf("failed to init mock bot: %v", err)
	}

	adapter := telegram.NewBotAdapter("", adminChatID)
	adapter.SetBotForTest(bot)

	userSvc := &mockUserService{
		users: make(map[uint]*panelDomain.User),
	}
	xrayManager := &mockXrayManager{
		status:  panelDomain.ServiceStatus{Active: true, SubState: "running"},
		version: "1.8.24",
	}
	monitor := &mockHostMonitor{
		metrics: &panelDomain.SystemMetrics{
			CPUUsagePercent:  12.5,
			MemoryUsedBytes:  1024 * 1024 * 1024,
			MemoryTotalBytes: 4 * 1024 * 1024 * 1024,
			MemoryUsagePct:   25.0,
			DiskUsedBytes:    20 * 1024 * 1024 * 1024,
			DiskTotalBytes:   100 * 1024 * 1024 * 1024,
			DiskUsagePct:     20.0,
			UptimeSeconds:    3600 * 48,
		},
	}
	inboundRepo := &mockInboundRepo{
		inbounds: []panelDomain.Inbound{
			{ID: 1, Tag: "vless-in", Enabled: true},
			{ID: 2, Tag: "vmess-in", Enabled: false},
		},
	}

	handler := telegram.NewBotHandler(
		adapter,
		nil,
		inboundRepo,
		monitor,
		xrayManager,
		userSvc,
		"https://panel.example.com",
	)

	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		errCh <- handler.Start(ctx)
	}()

	env := &testEnv{
		server:      server,
		bot:         bot,
		adapter:     adapter,
		handler:     handler,
		userSvc:     userSvc,
		xrayManager: xrayManager,
		monitor:     monitor,
		inboundRepo: inboundRepo,
		adminChatID: adminChatID,
		cancel:      cancel,
		errCh:       errCh,
	}

	t.Cleanup(func() {
		cancel()
		select {
		case <-errCh:
		case <-time.After(2 * time.Second):
			t.Log("handler.Start wait timeout on cleanup")
		}
		server.server.Close()
	})

	return env
}

func TestBotHandler_NonAdminInterception(t *testing.T) {
	adminID := int64(88888)
	env := setupTestEnv(t, adminID)

	t.Run("non-admin message interception", func(t *testing.T) {
		env.server.SendMessageUpdate(99999, "/status")
		req := env.server.WaitSentMsg(t, 2*time.Second)
		if req.Params["chat_id"] != "99999" {
			t.Errorf("expected chat_id 99999, got: %s", req.Params["chat_id"])
		}
		if !strings.Contains(req.Params["text"], "无权使用此机器人") {
			t.Errorf("expected rejection message, got: %s", req.Params["text"])
		}
	})

	t.Run("non-admin callback query interception", func(t *testing.T) {
		env.server.SendCallbackUpdate(99999, 99999, 101, "status:refresh")
		req := env.server.WaitAnswerCb(t, 2*time.Second)
		if !strings.Contains(req.Params["text"], "无权操作") {
			t.Errorf("expected '无权操作' alert, got: %s", req.Params["text"])
		}
		if req.Params["show_alert"] != "true" {
			t.Errorf("expected show_alert to be true, got: %s", req.Params["show_alert"])
		}
		// 确认未触发任何编辑消息行为
		select {
		case edit := <-env.server.editMsgs:
			t.Fatalf("unexpected editMessageText for non-admin callback: %v", edit)
		case <-time.After(100 * time.Millisecond):
		}
	})

	t.Run("unbound admin chat ID prompt", func(t *testing.T) {
		unboundEnv := setupTestEnv(t, 0)
		unboundEnv.server.SendMessageUpdate(12345, "/start")
		req := unboundEnv.server.WaitSentMsg(t, 2*time.Second)
		if !strings.Contains(req.Params["text"], "12345") || !strings.Contains(req.Params["text"], "系统设置") {
			t.Errorf("expected prompt with chat ID for binding, got: %s", req.Params["text"])
		}

		unboundEnv.server.SendCallbackUpdate(12345, 12345, 101, "status:refresh")
		cbReq := unboundEnv.server.WaitAnswerCb(t, 2*time.Second)
		if !strings.Contains(cbReq.Params["text"], "尚未绑定管理员 Chat ID") {
			t.Errorf("expected unbound alert callback, got: %s", cbReq.Params["text"])
		}
	})
}

func TestBotHandler_StatusAndCallbacks(t *testing.T) {
	adminID := int64(88888)
	env := setupTestEnv(t, adminID)

	t.Run("status command send message", func(t *testing.T) {
		env.server.SendMessageUpdate(adminID, "/status")
		sentReq := env.server.WaitSentMsg(t, 2*time.Second)
		if !strings.Contains(sentReq.Params["text"], "🟢 正常运行") {
			t.Errorf("expected running status in card, got: %s", sentReq.Params["text"])
		}
		if !strings.Contains(sentReq.Params["text"], "1.8.24") {
			t.Errorf("expected version 1.8.24 in card, got: %s", sentReq.Params["text"])
		}
		if !strings.Contains(sentReq.Params["reply_markup"], "status:refresh") {
			t.Errorf("expected status:refresh button in keyboard, got: %s", sentReq.Params["reply_markup"])
		}
		if !strings.Contains(sentReq.Params["reply_markup"], "status:restart") {
			t.Errorf("expected status:restart button in keyboard, got: %s", sentReq.Params["reply_markup"])
		}
	})

	t.Run("status:refresh in-place edit callback", func(t *testing.T) {
		env.monitor.metrics.CPUUsagePercent = 45.2
		env.server.SendCallbackUpdate(adminID, adminID, 1001, "status:refresh")

		ansReq := env.server.WaitAnswerCb(t, 2*time.Second)
		if !strings.Contains(ansReq.Params["text"], "状态指标已刷新") {
			t.Errorf("expected toast '状态指标已刷新', got: %s", ansReq.Params["text"])
		}

		editReq := env.server.WaitEditMsg(t, 2*time.Second)
		if editReq.Params["message_id"] != "1001" {
			t.Errorf("expected edit message_id 1001, got: %s", editReq.Params["message_id"])
		}
		if !strings.Contains(editReq.Params["text"], "45.2%") {
			t.Errorf("expected updated CPU in edited card, got: %s", editReq.Params["text"])
		}
	})

	t.Run("status:restart callback", func(t *testing.T) {
		env.server.SendCallbackUpdate(adminID, adminID, 1001, "status:restart")

		ansRestartReq := env.server.WaitAnswerCb(t, 2*time.Second)
		if !strings.Contains(ansRestartReq.Params["text"], "正在重启") {
			t.Errorf("expected toast '正在重启', got: %s", ansRestartReq.Params["text"])
		}

		editRestartReq := env.server.WaitEditMsg(t, 3*time.Second)
		if editRestartReq.Params["message_id"] != "1001" {
			t.Errorf("expected edit message_id 1001, got: %s", editRestartReq.Params["message_id"])
		}
		if env.xrayManager.restartCalls == 0 {
			t.Errorf("expected RestartService to have been called")
		}
	})
}

func TestBotHandler_UserAndCallbacks(t *testing.T) {
	adminID := int64(88888)
	env := setupTestEnv(t, adminID)

	user := &panelDomain.User{
		ID:         42,
		Email:      "alice@example.com",
		UUID:       "uuid-alice-42",
		SubToken:   "token-alice-42",
		TotalBytes: 50 * 1024 * 1024 * 1024,
		UpBytes:    10 * 1024 * 1024 * 1024,
		DownBytes:  5 * 1024 * 1024 * 1024,
		Enabled:    true,
	}
	env.userSvc.users[42] = user

	t.Run("user query command", func(t *testing.T) {
		env.server.SendMessageUpdate(adminID, "/user alice@example.com")
		sentReq := env.server.WaitSentMsg(t, 2*time.Second)
		if !strings.Contains(sentReq.Params["text"], "alice@example.com") {
			t.Errorf("expected user card to contain alice@example.com, got: %s", sentReq.Params["text"])
		}
		if !strings.Contains(sentReq.Params["text"], "🟢 正常") {
			t.Errorf("expected status '🟢 正常', got: %s", sentReq.Params["text"])
		}
		if !strings.Contains(sentReq.Params["reply_markup"], "user:toggle:42") {
			t.Errorf("expected toggle button for user 42, got: %s", sentReq.Params["reply_markup"])
		}
	})

	t.Run("user:toggle disable and re-enable", func(t *testing.T) {
		// Toggle to disable
		env.server.SendCallbackUpdate(adminID, adminID, 1001, "user:toggle:42")
		editToggleReq := env.server.WaitEditMsg(t, 2*time.Second)
		ansToggleReq := env.server.WaitAnswerCb(t, 2*time.Second)

		if !strings.Contains(ansToggleReq.Params["text"], "已禁用") {
			t.Errorf("expected toast '已禁用', got: %s", ansToggleReq.Params["text"])
		}
		if !strings.Contains(editToggleReq.Params["text"], "🔴 已禁用") {
			t.Errorf("expected edited text to show '🔴 已禁用', got: %s", editToggleReq.Params["text"])
		}
		if !strings.Contains(editToggleReq.Params["reply_markup"], "启用用户") {
			t.Errorf("expected toggle button to flip to '启用用户', got: %s", editToggleReq.Params["reply_markup"])
		}

		// Toggle back to enable
		env.server.SendCallbackUpdate(adminID, adminID, 1001, "user:toggle:42")
		editEnableReq := env.server.WaitEditMsg(t, 2*time.Second)
		ansEnableReq := env.server.WaitAnswerCb(t, 2*time.Second)

		if !strings.Contains(ansEnableReq.Params["text"], "已启用") {
			t.Errorf("expected toast '已启用', got: %s", ansEnableReq.Params["text"])
		}
		if !strings.Contains(editEnableReq.Params["text"], "🟢 正常") {
			t.Errorf("expected edited text to show '🟢 正常', got: %s", editEnableReq.Params["text"])
		}
	})

	t.Run("user:reset traffic", func(t *testing.T) {
		env.server.SendCallbackUpdate(adminID, adminID, 1001, "user:reset:42")
		editResetReq := env.server.WaitEditMsg(t, 2*time.Second)
		ansResetReq := env.server.WaitAnswerCb(t, 2*time.Second)

		if !strings.Contains(ansResetReq.Params["text"], "流量已重置") {
			t.Errorf("expected toast '流量已重置', got: %s", ansResetReq.Params["text"])
		}
		if !strings.Contains(editResetReq.Params["text"], "0.00 GB") {
			t.Errorf("expected traffic reset to 0.00 GB, got: %s", editResetReq.Params["text"])
		}
	})

	t.Run("user:sub subscription modal alert", func(t *testing.T) {
		env.server.SendCallbackUpdate(adminID, adminID, 1001, "user:sub:42")
		ansSubReq := env.server.WaitAnswerCb(t, 2*time.Second)

		if ansSubReq.Params["show_alert"] != "true" {
			t.Errorf("expected show_alert=true for subscription modal alert")
		}
		if !strings.Contains(ansSubReq.Params["text"], "token-alice-42") {
			t.Errorf("expected sub token in alert text, got: %s", ansSubReq.Params["text"])
		}
	})

	t.Run("user:refresh in-place card update", func(t *testing.T) {
		env.server.SendCallbackUpdate(adminID, adminID, 1001, "user:refresh:42")
		editRefReq := env.server.WaitEditMsg(t, 2*time.Second)
		ansRefReq := env.server.WaitAnswerCb(t, 2*time.Second)

		if !strings.Contains(ansRefReq.Params["text"], "用户状态已刷新") {
			t.Errorf("expected toast '用户状态已刷新', got: %s", ansRefReq.Params["text"])
		}
		if editRefReq.Params["message_id"] != "1001" {
			t.Errorf("expected edit message_id 1001, got: %s", editRefReq.Params["message_id"])
		}
	})
}

func TestBotHandler_AddUser(t *testing.T) {
	adminID := int64(88888)
	env := setupTestEnv(t, adminID)

	t.Run("adduser with full parameters", func(t *testing.T) {
		env.server.SendMessageUpdate(adminID, "/adduser bob@example.com 20 30")
		sentReq := env.server.WaitSentMsg(t, 2*time.Second)

		if len(env.userSvc.createCalls) == 0 {
			t.Fatalf("expected CreateUser to be called")
		}
		dto := env.userSvc.createCalls[0]
		if dto.Email != "bob@example.com" {
			t.Errorf("expected email bob@example.com, got: %s", dto.Email)
		}
		if dto.TotalBytes != 20*1024*1024*1024 {
			t.Errorf("expected TotalBytes 20GB, got: %d", dto.TotalBytes)
		}
		if dto.ExpireDays != 30 {
			t.Errorf("expected ExpireDays 30, got: %d", dto.ExpireDays)
		}
		if len(dto.InboundTags) != 1 || dto.InboundTags[0] != "vless-in" {
			t.Errorf("expected active inbound tag vless-in, got: %v", dto.InboundTags)
		}

		if !strings.Contains(sentReq.Params["text"], "用户创建成功") {
			t.Errorf("expected success notification, got: %s", sentReq.Params["text"])
		}
		if !strings.Contains(sentReq.Params["text"], "bob@example.com") {
			t.Errorf("expected email in text, got: %s", sentReq.Params["text"])
		}
		if !strings.Contains(sentReq.Params["text"], "20.00 GB") {
			t.Errorf("expected 20.00 GB in text, got: %s", sentReq.Params["text"])
		}
	})

	t.Run("adduser with default parameters", func(t *testing.T) {
		env.server.SendMessageUpdate(adminID, "/adduser default@example.com")
		sentReq := env.server.WaitSentMsg(t, 2*time.Second)

		if len(env.userSvc.createCalls) < 2 {
			t.Fatalf("expected CreateUser second call")
		}
		dto := env.userSvc.createCalls[1]
		if dto.Email != "default@example.com" {
			t.Errorf("expected email default@example.com, got: %s", dto.Email)
		}
		if dto.TotalBytes != 0 {
			t.Errorf("expected default TotalBytes 0, got: %d", dto.TotalBytes)
		}
		if dto.ExpireDays != 0 {
			t.Errorf("expected default ExpireDays 0, got: %d", dto.ExpireDays)
		}
		if !strings.Contains(sentReq.Params["text"], "无限制") {
			t.Errorf("expected '无限制' for default quota, got: %s", sentReq.Params["text"])
		}
	})

	t.Run("adduser invalid arguments error", func(t *testing.T) {
		env.server.SendMessageUpdate(adminID, "/adduser invalid-email-format")
		sentReq := env.server.WaitSentMsg(t, 2*time.Second)
		if !strings.Contains(sentReq.Params["text"], "参数错误") {
			t.Errorf("expected error message for invalid email, got: %s", sentReq.Params["text"])
		}
	})
}

type tgFakeLocalHandlerServer struct {
	proto.UnimplementedHandlerServiceServer
	mu         sync.Mutex
	localTags  map[string]bool
	calledTags []string
}

func (s *tgFakeLocalHandlerServer) AlterInbound(ctx context.Context, req *proto.AlterInboundRequest) (*proto.AlterInboundResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calledTags = append(s.calledTags, req.GetTag())
	if !s.localTags[req.GetTag()] {
		return nil, status.Errorf(codes.Unknown, "app/proxyman/command: failed to get handler: handler not found: %s", req.GetTag())
	}
	return &proto.AlterInboundResponse{}, nil
}

func TestBotHandler_AddUser_LocalAndRemoteCoexistence(t *testing.T) {
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen failed: %v", err)
	}
	grpcSrv := grpc.NewServer()
	fakeXray := &tgFakeLocalHandlerServer{
		localTags: map[string]bool{"local-vless": true},
	}
	proto.RegisterHandlerServiceServer(grpcSrv, fakeXray)
	go func() { _ = grpcSrv.Serve(lis) }()
	defer grpcSrv.Stop()

	dbPath := filepath.Join(t.TempDir(), "tg_coexist.db")
	db, err := repository.InitSQLite(dbPath)
	if err != nil {
		t.Fatalf("InitSQLite failed: %v", err)
	}
	if sqlDB, err := db.DB(); err == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}

	userRepo := repository.NewUserRepository(db)
	inboundRepo := repository.NewInboundRepository(db)
	trafficLogRepo := repository.NewGormTrafficLogRepository(db)
	snapshotRepo := repository.NewGormConfigSnapshotRepository(db)

	compiler := xray.NewXrayCompiler(8080)
	cfgMgr := xray.NewConfigManager(filepath.Join(t.TempDir(), "tg_xray.json"), "")
	grpcClient := xray.NewGRPCClient(lis.Addr().String())
	defer func() { _ = grpcClient.Close() }()
	xrayMgr := xray.NewManager(grpcClient, cfgMgr, nil, inboundRepo)
	configSvc := service.NewConfigService(cfgMgr, nil, inboundRepo, userRepo, snapshotRepo, compiler)
	userSvc := service.NewUserService(userRepo, inboundRepo, trafficLogRepo, xrayMgr, configSvc)

	ctx := context.Background()
	if err := inboundRepo.Create(ctx, &panelDomain.Inbound{
		NodeID:   0,
		Tag:      "local-vless",
		Port:     18441,
		Protocol: "vless",
		Enabled:  true,
	}); err != nil {
		t.Fatalf("create local inbound failed: %v", err)
	}
	if err := inboundRepo.Create(ctx, &panelDomain.Inbound{
		NodeID:   2,
		Tag:      "remote-jp-vless",
		Port:     18442,
		Protocol: "vless",
		Enabled:  true,
	}); err != nil {
		t.Fatalf("create remote inbound failed: %v", err)
	}

	server := newMockTelegramServer(t)
	endpoint := server.server.URL + "/bot%s/%s"
	bot, err := tgbotapi.NewBotAPIWithAPIEndpoint("123456:ABC-DEF1234ghIkl-zyx57W2v1u123ew11", endpoint)
	if err != nil {
		t.Fatalf("failed to init mock bot: %v", err)
	}
	adminID := int64(88889)
	adapter := telegram.NewBotAdapter("", adminID)
	adapter.SetBotForTest(bot)

	handler := telegram.NewBotHandler(adapter, userRepo, inboundRepo, nil, xrayMgr, userSvc, "https://panel.example.test")
	runCtx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() { errCh <- handler.Start(runCtx) }()
	t.Cleanup(func() {
		cancel()
		<-errCh
	})

	server.SendMessageUpdate(adminID, "/adduser tg-coexist@example.com 15 30")
	sentReq := server.WaitSentMsg(t, 3*time.Second)

	if !strings.Contains(sentReq.Params["text"], "用户创建成功") {
		t.Fatalf("expected /adduser success with local+remote inbounds, got: %s", sentReq.Params["text"])
	}

	created, err := userRepo.GetByEmail(ctx, "tg-coexist@example.com")
	if err != nil {
		t.Fatalf("created user not found in DB: %v", err)
	}
	if !created.HasInbound("local-vless") || !created.HasInbound("remote-jp-vless") {
		t.Fatalf("expected both local and remote tags authorized in DB, got: %q", created.InboundTags)
	}

	fakeXray.mu.Lock()
	defer fakeXray.mu.Unlock()
	if len(fakeXray.calledTags) != 1 || fakeXray.calledTags[0] != "local-vless" {
		t.Fatalf("local gRPC must ONLY be called for local-vless, got: %v", fakeXray.calledTags)
	}
}

func TestBotHandler_ActionLock_ConcurrencyToast(t *testing.T) {
	adminID := int64(88888)
	env := setupTestEnv(t, adminID)

	restartEntered := make(chan struct{})
	releaseRestart := make(chan struct{})

	env.xrayManager.mu.Lock()
	env.xrayManager.restartFunc = func(ctx context.Context) error {
		select {
		case restartEntered <- struct{}{}:
		default:
		}
		select {
		case <-releaseRestart:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	env.xrayManager.mu.Unlock()

	// 1. 发起耗时操作 status:restart
	env.server.SendCallbackUpdate(adminID, adminID, 1001, "status:restart")

	// 等待进入 RestartService，此时 actionMu 已被第一个 goroutine 锁定
	select {
	case <-restartEntered:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for restartFunc to enter")
	}

	// 消费 status:restart 的第一条 "正在重启" answerCallbackQuery
	firstAns := env.server.WaitAnswerCb(t, 2*time.Second)
	if !strings.Contains(firstAns.Params["text"], "正在重启") {
		t.Errorf("expected '正在重启' first answer, got: %s", firstAns.Params["text"])
	}

	// 2. 在第一个回调持有锁期间，模拟并发连击发送第二个回调 query (status:refresh)
	env.server.SendCallbackUpdate(adminID, adminID, 1001, "status:refresh")

	// 第二个请求必须被 actionMu.TryLock() 拦截并立即返回防连击 Toast
	conflictAns := env.server.WaitAnswerCb(t, 2*time.Second)
	if !strings.Contains(conflictAns.Params["text"], "操作正在执行中，请勿重复点击") {
		t.Errorf("expected concurrent collision toast, got: %s", conflictAns.Params["text"])
	}
	if conflictAns.Params["show_alert"] == "true" {
		t.Errorf("toast should not have show_alert set to true")
	}

	// 3. 释放第一个操作
	close(releaseRestart)

	// 第一个操作正常完成并在原消息处刷新卡片
	editReq := env.server.WaitEditMsg(t, 3*time.Second)
	if editReq.Params["message_id"] != "1001" {
		t.Errorf("expected edit message_id 1001, got: %s", editReq.Params["message_id"])
	}
}

func TestBotAdapter_HTTPClientTimeout(t *testing.T) {
	srv := newMockTelegramServer(t)
	defer srv.server.Close()

	adapter := telegram.NewBotAdapter("123456:ABC-DEF1234ghIkl-zyx57W2v1u123ew11", 88888)
	adapter.SetAPIEndpointForTest(srv.server.URL + "/bot%s/%s")

	if err := adapter.Init(); err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	bot := adapter.GetBotForTest()
	if bot == nil {
		t.Fatal("expected bot to be initialized")
	}
	hc, ok := bot.Client.(*http.Client)
	if !ok || hc.Timeout != 45*time.Second {
		t.Fatalf("expected Init bot.Client to be *http.Client with 45s timeout, got %T (%v)", bot.Client, bot.Client)
	}

	if err := adapter.UpdateConfig("654321:ABC-DEF1234ghIkl-zyx57W2v1u123ew11", 99999); err != nil {
		t.Fatalf("UpdateConfig failed: %v", err)
	}
	updatedBot := adapter.GetBotForTest()
	if updatedBot == nil {
		t.Fatal("expected updated bot to be initialized")
	}
	hc2, ok := updatedBot.Client.(*http.Client)
	if !ok || hc2.Timeout != 45*time.Second {
		t.Fatalf("expected UpdateConfig bot.Client to be *http.Client with 45s timeout, got %T (%v)", updatedBot.Client, updatedBot.Client)
	}
}

func TestBotHandler_ConcurrentSendMessageDuringPolling_NoRace(t *testing.T) {
	adminID := int64(88888)
	env := setupTestEnv(t, adminID)

	// Trigger concurrent SendMessage calls while long-polling loop is running
	var wg sync.WaitGroup
	errs := make(chan error, 10)
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if err := env.adapter.SendMessage(context.Background(), fmt.Sprintf("concurrent-alert-%d", idx)); err != nil {
				errs <- err
			}
		}(i)
	}
	env.server.SendMessageUpdate(adminID, "/status")

	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("SendMessage failed during concurrent polling: %v", err)
	}
	// Drain at least 11 sent messages (10 alerts + 1 /status reply)
	for i := 0; i < 11; i++ {
		_ = env.server.WaitSentMsg(t, 2*time.Second)
	}
}

type semaphoreProbeMonitor struct {
	active    atomic.Int32
	maxActive atomic.Int32
	entered   chan struct{}
	release   chan struct{}
}

func (m *semaphoreProbeMonitor) GetSystemMetrics(ctx context.Context) (*panelDomain.SystemMetrics, error) {
	cur := m.active.Add(1)
	for {
		prev := m.maxActive.Load()
		if cur <= prev || m.maxActive.CompareAndSwap(prev, cur) {
			break
		}
	}
	defer m.active.Add(-1)

	select {
	case m.entered <- struct{}{}:
	default:
	}

	select {
	case <-m.release:
	case <-ctx.Done():
	}

	return &panelDomain.SystemMetrics{CPUUsagePercent: 10}, nil
}

func (m *semaphoreProbeMonitor) GetNetworkSpeed(ctx context.Context) (uint64, uint64, error) {
	return 0, 0, nil
}

func TestBotHandler_SemaphoreLimitAndGracefulCancel(t *testing.T) {
	adminID := int64(88888)
	srv := newMockTelegramServer(t)
	defer srv.server.Close()

	endpoint := srv.server.URL + "/bot%s/%s"
	bot, err := tgbotapi.NewBotAPIWithAPIEndpoint("123456:ABC-DEF1234ghIkl-zyx57W2v1u123ew11", endpoint)
	if err != nil {
		t.Fatalf("failed to init mock bot: %v", err)
	}

	adapter := telegram.NewBotAdapter("", adminID)
	adapter.SetBotForTest(bot)

	probeMon := &semaphoreProbeMonitor{
		entered: make(chan struct{}, 32),
		release: make(chan struct{}),
	}
	xrayMgr := &mockXrayManager{
		status:  panelDomain.ServiceStatus{Active: true, SubState: "running"},
		version: "1.8.24",
	}
	handler := telegram.NewBotHandler(adapter, nil, nil, probeMon, xrayMgr, nil, "https://panel.example.com")

	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		errCh <- handler.Start(ctx)
	}()

	// Queue 12 /status updates
	const totalUpdates = 12
	for i := 0; i < totalUpdates; i++ {
		srv.SendMessageUpdate(adminID, "/status")
	}

	// Wait until 8 workers have entered GetSystemMetrics
	for i := 0; i < 8; i++ {
		select {
		case <-probeMon.entered:
		case <-time.After(3 * time.Second):
			cancel()
			t.Fatalf("timed out waiting for worker %d to enter", i)
		}
	}

	// Give polling loop a moment to ensure the 9th update does NOT bypass semaphore
	time.Sleep(80 * time.Millisecond)
	if got := probeMon.active.Load(); got != 8 {
		cancel()
		t.Fatalf("expected active workers capped at 8, got %d", got)
	}
	if gotMax := probeMon.maxActive.Load(); gotMax != 8 {
		cancel()
		t.Fatalf("expected maxActive == 8, got %d", gotMax)
	}

	// Release all blocked handlers
	close(probeMon.release)

	for i := 0; i < totalUpdates; i++ {
		_ = srv.WaitSentMsg(t, 3*time.Second)
	}

	if gotMax := probeMon.maxActive.Load(); gotMax > 8 {
		t.Fatalf("semaphore breached: maxActive = %d > 8", gotMax)
	}

	cancel()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("expected nil error on graceful shutdown, got %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("BotHandler failed to stop after cancel")
	}
}

type mockNodeService struct {
	mu    sync.Mutex
	nodes []panelDomain.Node
}

func (m *mockNodeService) ListNodes(ctx context.Context) ([]panelDomain.Node, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]panelDomain.Node, len(m.nodes))
	copy(out, m.nodes)
	return out, nil
}

func (m *mockNodeService) SetNodeDesiredState(ctx context.Context, id uint, desiredState string) (*panelDomain.Node, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.nodes {
		if m.nodes[i].ID == id {
			m.nodes[i].DesiredState = desiredState
			m.nodes[i].AutoStateReason = panelDomain.AutoReasonManual
			cp := m.nodes[i]
			return &cp, nil
		}
	}
	return nil, panelDomain.ErrNotFound
}

func TestBotHandler_NodeCommands(t *testing.T) {
	adminID := int64(88888)
	env := setupTestEnv(t, adminID)

	gb := int64(1024 * 1024 * 1024)
	nodeSvc := &mockNodeService{
		nodes: []panelDomain.Node{
			{
				ID:                1,
				Name:              "Tokyo-1",
				Region:            "JP",
				Enabled:           true,
				Online:            true,
				DesiredState:      panelDomain.NodeStateActive,
				TrafficLimitBytes: 100 * gb,
				CycleNicUpBytes:   40 * gb,
				CycleNicDownBytes: 40 * gb,
			},
			{
				ID:           2,
				Name:         "US-2",
				Region:       "US",
				Enabled:      true,
				Online:       false,
				DesiredState: panelDomain.NodeStateDraining,
			},
		},
	}
	env.handler.WithNodeService(nodeSvc)

	// 1. /nodes lists nodes and watermark
	env.server.SendMessageUpdate(adminID, "/nodes")
	nodesMsg := env.server.WaitSentMsg(t, 2*time.Second)
	if !strings.Contains(nodesMsg.Params["text"], "Tokyo-1") ||
		!strings.Contains(nodesMsg.Params["text"], "80.00 GB / 100.00 GB (80.0%)") ||
		!strings.Contains(nodesMsg.Params["text"], "US-2") {
		t.Fatalf("unexpected /nodes output: %s", nodesMsg.Params["text"])
	}

	// 2. /nodedrain 1
	env.server.SendMessageUpdate(adminID, "/nodedrain 1")
	drainMsg := env.server.WaitSentMsg(t, 2*time.Second)
	if !strings.Contains(drainMsg.Params["text"], "draining") || !strings.Contains(drainMsg.Params["text"], "manual") {
		t.Fatalf("unexpected /nodedrain output: %s", drainMsg.Params["text"])
	}

	// 3. /noderestore 1
	env.server.SendMessageUpdate(adminID, "/noderestore 1")
	restoreMsg := env.server.WaitSentMsg(t, 2*time.Second)
	if !strings.Contains(restoreMsg.Params["text"], "active") || !strings.Contains(restoreMsg.Params["text"], "manual") {
		t.Fatalf("unexpected /noderestore output: %s", restoreMsg.Params["text"])
	}

	// 4. /nodedrain 999 (missing node)
	env.server.SendMessageUpdate(adminID, "/nodedrain 999")
	missingMsg := env.server.WaitSentMsg(t, 2*time.Second)
	if !strings.Contains(missingMsg.Params["text"], "未找到节点 #999") {
		t.Fatalf("unexpected missing node output: %s", missingMsg.Params["text"])
	}

	// 5. /nodedrain bad-id
	env.server.SendMessageUpdate(adminID, "/nodedrain abc")
	invalidMsg := env.server.WaitSentMsg(t, 2*time.Second)
	if !strings.Contains(invalidMsg.Params["text"], "无效的节点 ID") {
		t.Fatalf("unexpected invalid id output: %s", invalidMsg.Params["text"])
	}
}

func TestBotHandler_UserToggle_PreservesQuotaAndMetadata_RealUserService(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "tg_toggle_real.db")
	db, err := repository.InitSQLite(dbPath)
	if err != nil {
		t.Fatalf("InitSQLite failed: %v", err)
	}
	if sqlDB, err := db.DB(); err == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}

	userRepo := repository.NewUserRepository(db)
	inboundRepo := repository.NewInboundRepository(db)
	trafficLogRepo := repository.NewGormTrafficLogRepository(db)
	snapshotRepo := repository.NewGormConfigSnapshotRepository(db)

	compiler := xray.NewXrayCompiler(8080)
	cfgMgr := xray.NewConfigManager(filepath.Join(t.TempDir(), "tg_toggle_xray.json"), "")
	configSvc := service.NewConfigService(cfgMgr, nil, inboundRepo, userRepo, snapshotRepo, compiler)
	userSvc := service.NewUserService(userRepo, inboundRepo, trafficLogRepo, nil, configSvc)

	ctx := context.Background()
	if err := inboundRepo.Create(ctx, &panelDomain.Inbound{
		NodeID:   0,
		Tag:      "local-vless",
		Port:     18451,
		Protocol: "vless",
		Enabled:  true,
	}); err != nil {
		t.Fatalf("create local inbound failed: %v", err)
	}

	wantExpire := time.Now().Add(30 * 24 * time.Hour).UnixMilli()
	wantTotalBytes := int64(50 * 1024 * 1024 * 1024)
	created, err := userSvc.CreateUser(ctx, service.CreateUserDTO{
		Email:       "keep-quota@example.com",
		InboundTags: []string{"local-vless"},
		Flow:        "xtls-rprx-vision",
		Remark:      "VIP-user",
		TotalBytes:  wantTotalBytes,
		ExpireTime:  wantExpire,
		ResetDay:    15,
		IPLimit:     3,
	})
	if err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	server := newMockTelegramServer(t)
	endpoint := server.server.URL + "/bot%s/%s"
	bot, err := tgbotapi.NewBotAPIWithAPIEndpoint("123456:ABC-DEF1234ghIkl-zyx57W2v1u123ew11", endpoint)
	if err != nil {
		t.Fatalf("failed to init mock bot: %v", err)
	}
	adminID := int64(88890)
	adapter := telegram.NewBotAdapter("", adminID)
	adapter.SetBotForTest(bot)

	handler := telegram.NewBotHandler(adapter, userRepo, inboundRepo, nil, nil, userSvc, "https://panel.example.test")
	runCtx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() { errCh <- handler.Start(runCtx) }()
	t.Cleanup(func() {
		cancel()
		<-errCh
	})

	server.SendCallbackUpdate(adminID, adminID, 2001, fmt.Sprintf("user:toggle:%d", created.ID))
	_ = server.WaitEditMsg(t, 2*time.Second)
	ans := server.WaitAnswerCb(t, 2*time.Second)
	if !strings.Contains(ans.Params["text"], "已禁用") {
		t.Fatalf("expected toggle disable toast, got: %s", ans.Params["text"])
	}

	afterDisable, err := userRepo.GetByID(ctx, created.ID)
	if err != nil {
		t.Fatalf("GetByID after disable failed: %v", err)
	}
	if afterDisable.Enabled {
		t.Fatalf("expected user to be disabled")
	}
	if afterDisable.TotalBytes != wantTotalBytes ||
		afterDisable.ExpireTime != wantExpire ||
		afterDisable.ResetDay != 15 ||
		afterDisable.IPLimit != 3 ||
		afterDisable.Remark != "VIP-user" ||
		afterDisable.Flow != "xtls-rprx-vision" ||
		afterDisable.InboundTags != "local-vless" {
		t.Fatalf("user:toggle overwrote non-enabled fields: %+v", afterDisable)
	}

	server.SendCallbackUpdate(adminID, adminID, 2001, fmt.Sprintf("user:toggle:%d", created.ID))
	_ = server.WaitEditMsg(t, 2*time.Second)
	ans2 := server.WaitAnswerCb(t, 2*time.Second)
	if !strings.Contains(ans2.Params["text"], "已启用") {
		t.Fatalf("expected toggle enable toast, got: %s", ans2.Params["text"])
	}
	afterEnable, err := userRepo.GetByID(ctx, created.ID)
	if err != nil {
		t.Fatalf("GetByID after enable failed: %v", err)
	}
	if !afterEnable.Enabled {
		t.Fatalf("expected user to be re-enabled")
	}
	if afterEnable.TotalBytes != wantTotalBytes || afterEnable.ExpireTime != wantExpire || afterEnable.ResetDay != 15 || afterEnable.IPLimit != 3 || afterEnable.Remark != "VIP-user" {
		t.Fatalf("user:toggle re-enable corrupted fields: %+v", afterEnable)
	}
}

func TestBotAdapter_SendMessageRespectsContextTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(r.URL.Path, "getMe") {
			_, _ = w.Write([]byte(`{"ok":true,"result":{"id":123,"is_bot":true,"first_name":"TestBot","username":"test_bot"}}`))
			return
		}
		if strings.Contains(r.URL.Path, "sendMessage") {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(5 * time.Second):
				_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":1}}`))
				return
			}
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
	}))
	defer server.Close()

	adapter := telegram.NewBotAdapter("123456:ABC-DEF1234ghIkl-zyx57W2v1u123ew11", 999)
	adapter.SetAPIEndpointForTest(server.URL + "/bot%s/%s")
	if err := adapter.Init(); err != nil {
		t.Fatalf("adapter.Init failed: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Millisecond)
	defer cancel()

	start := time.Now()
	err := adapter.SendMessage(ctx, "hello")
	elapsed := time.Since(start)
	if err == nil {
		t.Fatalf("expected SendMessage to fail on short context timeout")
	}
	if elapsed > 2*time.Second {
		t.Fatalf("expected SendMessage to abort promptly on ctx timeout, took %v", elapsed)
	}
}

func TestBotAdapter_IsConfiguredAndSendDocument(t *testing.T) {
	var (
		mu             sync.Mutex
		gotFileName    string
		gotFileContent []byte
		gotCaption     string
		gotParseMode   string
		gotChatID      string
	)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(r.URL.Path, "getMe") {
			_, _ = w.Write([]byte(`{"ok":true,"result":{"id":123,"is_bot":true,"first_name":"TestBot","username":"test_bot"}}`))
			return
		}
		if strings.Contains(r.URL.Path, "sendDocument") {
			if err := r.ParseMultipartForm(16 << 20); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			file, header, err := r.FormFile("document")
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			defer file.Close()
			payload, _ := io.ReadAll(file)

			mu.Lock()
			gotFileName = header.Filename
			gotFileContent = payload
			gotCaption = r.FormValue("caption")
			gotParseMode = r.FormValue("parse_mode")
			gotChatID = r.FormValue("chat_id")
			mu.Unlock()

			_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":2001,"date":1600000000,"chat":{"id":999}}}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
	}))
	defer server.Close()

	// Unconfigured adapter must report false and reject SendDocument
	unconfigured := telegram.NewBotAdapter("", 0)
	if unconfigured.IsConfigured() {
		t.Fatalf("expected empty adapter IsConfigured=false")
	}
	if err := unconfigured.SendDocument(context.Background(), "a.db.gz", []byte("abc"), "cap"); !errors.Is(err, panelDomain.ErrTelegramNotConfigured) {
		t.Fatalf("expected ErrTelegramNotConfigured, got %v", err)
	}

	adapter := telegram.NewBotAdapter("123456:ABC-DEF1234ghIkl-zyx57W2v1u123ew11", 999)
	adapter.SetAPIEndpointForTest(server.URL + "/bot%s/%s")
	if adapter.IsConfigured() {
		t.Fatalf("expected uninitialized adapter IsConfigured=false")
	}
	if err := adapter.Init(); err != nil {
		t.Fatalf("adapter.Init failed: %v", err)
	}
	if !adapter.IsConfigured() {
		t.Fatalf("expected initialized adapter IsConfigured=true")
	}

	// Enforce 50MB Telegram upload limit without making network request
	oversized := make([]byte, 50*1024*1024+1)
	if err := adapter.SendDocument(context.Background(), "huge.db.gz", oversized, "too big"); !errors.Is(err, panelDomain.ErrBackupTooLarge) {
		t.Fatalf("expected ErrBackupTooLarge for >50MB payload, got %v", err)
	}

	// Valid document upload with HTML special characters in caption
	docBytes := []byte("fake-gzip-backup-payload")
	rawCaption := "Backup <panel.db> & users=10"
	if err := adapter.SendDocument(context.Background(), "xray-panel-backup-20261204-120000.db.gz", docBytes, rawCaption); err != nil {
		t.Fatalf("SendDocument failed: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if gotChatID != "999" {
		t.Errorf("expected chat_id=999, got %q", gotChatID)
	}
	if gotFileName != "xray-panel-backup-20261204-120000.db.gz" {
		t.Errorf("unexpected uploaded filename: %q", gotFileName)
	}
	if !bytes.Equal(gotFileContent, docBytes) {
		t.Errorf("uploaded payload mismatch: got %q", string(gotFileContent))
	}
	if gotParseMode != "HTML" {
		t.Errorf("expected parse_mode=HTML, got %q", gotParseMode)
	}
	if gotCaption != "Backup &lt;panel.db&gt; &amp; users=10" {
		t.Errorf("expected HTML-escaped caption, got %q", gotCaption)
	}
}

func TestBotAdapter_SendDocumentConcurrentWithPolling(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(r.URL.Path, "getMe") {
			_, _ = w.Write([]byte(`{"ok":true,"result":{"id":123,"is_bot":true,"first_name":"TestBot","username":"test_bot"}}`))
			return
		}
		if strings.Contains(r.URL.Path, "getUpdates") {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(30 * time.Millisecond):
				_, _ = w.Write([]byte(`{"ok":true,"result":[]}`))
				return
			}
		}
		if strings.Contains(r.URL.Path, "sendDocument") {
			_, _ = io.Copy(io.Discard, r.Body)
			_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":2002,"date":1600000000,"chat":{"id":999}}}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
	}))
	defer server.Close()

	adapter := telegram.NewBotAdapter("123456:ABC-DEF1234ghIkl-zyx57W2v1u123ew11", 999)
	adapter.SetAPIEndpointForTest(server.URL + "/bot%s/%s")
	if err := adapter.Init(); err != nil {
		t.Fatalf("adapter.Init failed: %v", err)
	}

	handler := telegram.NewBotHandler(adapter, nil, nil, nil, nil, nil, "http://localhost")
	pollCtx, cancelPoll := context.WithCancel(context.Background())
	pollDone := make(chan error, 1)
	go func() {
		pollDone <- handler.Start(pollCtx)
	}()

	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if err := adapter.SendDocument(context.Background(), fmt.Sprintf("b-%d.db.gz", idx), []byte("payload"), "cap"); err != nil {
				t.Errorf("concurrent SendDocument %d failed: %v", idx, err)
			}
		}(i)
	}
	wg.Wait()
	cancelPoll()
	<-pollDone
}

func TestBotAdapter_SendIPLimitAlertAndRecovered_HTMLEscaped(t *testing.T) {
	var (
		mu       sync.Mutex
		messages []string
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(r.URL.Path, "getMe") {
			_, _ = w.Write([]byte(`{"ok":true,"result":{"id":123,"is_bot":true,"first_name":"TestBot","username":"test_bot"}}`))
			return
		}
		if strings.Contains(r.URL.Path, "sendMessage") {
			_ = r.ParseForm()
			mu.Lock()
			messages = append(messages, r.FormValue("text"))
			mu.Unlock()
			_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":3001,"date":1600000000,"chat":{"id":999}}}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
	}))
	defer server.Close()

	adapter := telegram.NewBotAdapter("123456:ABC-DEF1234ghIkl-zyx57W2v1u123ew11", 999)
	adapter.SetAPIEndpointForTest(server.URL + "/bot%s/%s")
	if err := adapter.Init(); err != nil {
		t.Fatalf("adapter.Init failed: %v", err)
	}

	if err := adapter.SendIPLimitAlert(context.Background(), panelDomain.IPLimitAlert{
		Email:          "alice<script>@example.com",
		OnlineIPCount:  4,
		IPLimit:        2,
		OnlineIPs:      []string{"203.0.113.1", "198.51.100.<2>&x"},
		AutoSuspended:  true,
		SuspendMinutes: 10,
	}); err != nil {
		t.Fatalf("SendIPLimitAlert failed: %v", err)
	}
	if err := adapter.SendIPLimitRecovered(context.Background(), "alice<script>@example.com"); err != nil {
		t.Fatalf("SendIPLimitRecovered failed: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(messages) != 2 {
		t.Fatalf("expected 2 sent messages, got %d", len(messages))
	}
	if strings.Contains(messages[0], "<script>") || !strings.Contains(messages[0], "alice&lt;script&gt;@example.com") {
		t.Fatalf("expected HTML-escaped email in violation alert, got: %s", messages[0])
	}
	if !strings.Contains(messages[0], "198.51.100.&lt;2&gt;&amp;x") {
		t.Fatalf("expected HTML-escaped IP in violation alert, got: %s", messages[0])
	}
	if strings.Contains(messages[1], "<script>") || !strings.Contains(messages[1], "alice&lt;script&gt;@example.com") {
		t.Fatalf("expected HTML-escaped email in recovery notice, got: %s", messages[1])
	}
}



