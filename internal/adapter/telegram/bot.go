package telegram

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"panel/internal/app"
	"panel/internal/domain"
	"panel/internal/pkg/safego"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

var _ app.Service = (*BotHandler)(nil)

// XrayServiceController 定义 Telegram Bot 所需的最小服务控制契约 (遵循 ISP 接口隔离原则)
type XrayServiceController interface {
	GetServiceStatus(ctx context.Context) (domain.ServiceStatus, error)
	GetVersion(ctx context.Context) (string, error)
	RestartService(ctx context.Context) error
}

// UserServiceController 定义 Telegram Bot 所需的用户业务编排契约 (遵循 ISP 原则)
type UserServiceController interface {
	CreateUser(ctx context.Context, dto domain.CreateUserDTO) (*domain.User, error)
	UpdateUser(ctx context.Context, id uint, dto domain.UpdateUserDTO) (*domain.User, error)
	SetUserEnabled(ctx context.Context, id uint, enabled bool) (*domain.User, error)
	ResetTraffic(ctx context.Context, id uint) error
	GetByID(ctx context.Context, id uint) (*domain.User, error)
	GetByEmail(ctx context.Context, email string) (*domain.User, error)
}

// NodeServiceController 定义 Telegram Bot 所需的节点运维控制契约 (遵循 ISP 原则)
type NodeServiceController interface {
	ListNodes(ctx context.Context) ([]domain.Node, error)
	SetNodeDesiredState(ctx context.Context, id uint, desiredState string) (*domain.Node, error)
}

const maxConcurrentUpdates = 8

type BotHandler struct {
	adapter     *BotAdapter
	userRepo    domain.UserRepository
	inboundRepo domain.InboundRepository
	monitor     domain.HostMonitor
	xrayManager XrayServiceController
	userSvc     UserServiceController
	nodeSvc     NodeServiceController
	publicURL   string
	actionMu    sync.Mutex
	sem         chan struct{}
}

func NewBotHandler(
	adapter *BotAdapter,
	userRepo domain.UserRepository,
	inboundRepo domain.InboundRepository,
	monitor domain.HostMonitor,
	xrayManager XrayServiceController,
	userSvc UserServiceController,
	publicURL string,
) *BotHandler {
	return &BotHandler{
		adapter:     adapter,
		userRepo:    userRepo,
		inboundRepo: inboundRepo,
		monitor:     monitor,
		xrayManager: xrayManager,
		userSvc:     userSvc,
		publicURL:   publicURL,
		sem:         make(chan struct{}, maxConcurrentUpdates),
	}
}

// WithNodeService 注入节点运维控制器（保持原构造签名向后兼容）
func (h *BotHandler) WithNodeService(nodeSvc NodeServiceController) *BotHandler {
	h.nodeSvc = nodeSvc
	return h
}

func (h *BotHandler) registerBotCommands(bot *tgbotapi.BotAPI) {
	if bot == nil {
		return
	}
	commands := tgbotapi.NewSetMyCommands(
		tgbotapi.BotCommand{Command: "status", Description: "📊 查看系统与 Xray 运行状态"},
		tgbotapi.BotCommand{Command: "nodes", Description: "🖥️ 查看所有节点状态与配额水位"},
		tgbotapi.BotCommand{Command: "nodedrain", Description: "🟠 手动摘流指定节点 (draining)"},
		tgbotapi.BotCommand{Command: "noderestore", Description: "🟢 手动恢复指定节点 (active)"},
		tgbotapi.BotCommand{Command: "user", Description: "👤 查询指定用户信息与快捷管理"},
		tgbotapi.BotCommand{Command: "adduser", Description: "➕ 创建新用户并生成专属订阅"},
		tgbotapi.BotCommand{Command: "traffic", Description: "📈 查看用户流量消耗概览"},
		tgbotapi.BotCommand{Command: "sub", Description: "🔗 获取指定用户的专属订阅"},
		tgbotapi.BotCommand{Command: "restart", Description: "🔄 重启 Xray 核心服务"},
		tgbotapi.BotCommand{Command: "menu", Description: "📱 呼出快捷交互菜单键盘"},
		tgbotapi.BotCommand{Command: "help", Description: "❓ 查看帮助指引说明"},
	)
	if _, err := bot.Request(commands); err != nil {
		slog.Warn("Failed to sync telegram bot cloud commands", slog.String("error", err.Error()))
	} else {
		slog.Info("Telegram bot cloud commands registered successfully", slog.String("username", bot.Self.UserName))
	}
}

func (h *BotHandler) dispatchUpdate(ctx context.Context, sem chan struct{}, wg *sync.WaitGroup, fn func()) bool {
	select {
	case sem <- struct{}{}:
	case <-ctx.Done():
		return false
	case <-h.adapter.ReloadChan:
		return false
	}

	wg.Add(1)
	safego.Go("telegram-dispatch-update", func() {
		defer wg.Done()
		defer func() { <-sem }()
		fn()
	})
	return true
}

// Start runs the Telegram bot polling loop as an app.Service.
// When ctx is canceled, it immediately stops long-polling and returns cleanly.
func (h *BotHandler) Start(ctx context.Context) error {
	slog.Info("Telegram Bot service started")

	sem := h.sem
	if sem == nil {
		sem = make(chan struct{}, maxConcurrentUpdates)
	}

	for {
		if ctx.Err() != nil {
			slog.Info("Telegram Bot service stopped gracefully")
			return nil
		}

		h.adapter.mu.RLock()
		bot := h.adapter.bot
		var pollBot tgbotapi.BotAPI
		if bot != nil {
			pollBot = *bot
		}
		h.adapter.mu.RUnlock()

		if bot == nil {
			select {
			case <-ctx.Done():
				slog.Info("Telegram Bot service stopped gracefully")
				return nil
			case <-h.adapter.ReloadChan:
				continue
			case <-time.After(3 * time.Second):
				continue
			}
		}

		// 使用局部结构体浅拷贝挂载 context 感知客户端，避免与并发 SendMessage 读取 bot.Client 产生数据竞态
		pollBot.Client = &contextAwareHTTPClient{
			base: pollBot.Client,
			ctx:  ctx,
		}

		// 自动注册云端 Menu 按钮指令列表
		h.registerBotCommands(&pollBot)

		u := tgbotapi.NewUpdate(0)
		u.Timeout = 30
		slog.Info("Telegram Bot long polling started", slog.String("username", pollBot.Self.UserName))

		var wg sync.WaitGroup

	pollLoop:
		for {
			select {
			case <-ctx.Done():
				slog.Info("Telegram Bot context canceled, disconnecting long-polling...")
				break pollLoop
			case <-h.adapter.ReloadChan:
				slog.Info("Telegram Bot reloading configuration...")
				break pollLoop
			default:
			}

			updates, err := pollBot.GetUpdates(u)
			if err != nil {
				if ctx.Err() != nil {
					slog.Info("Telegram Bot context canceled during updates fetch")
					break pollLoop
				}
				// 针对网络偶发波动退避重试，允许被 context 或 reload 立即打断
				select {
				case <-ctx.Done():
					break pollLoop
				case <-h.adapter.ReloadChan:
					break pollLoop
				case <-time.After(3 * time.Second):
					continue pollLoop
				}
			}

			for _, update := range updates {
				if update.UpdateID >= u.Offset {
					u.Offset = update.UpdateID + 1
				}
				if update.Message != nil {
					msg := update.Message
					if !h.dispatchUpdate(ctx, sem, &wg, func() {
						h.handleMessage(ctx, msg)
					}) {
						break pollLoop
					}
				}
				if update.CallbackQuery != nil {
					cb := update.CallbackQuery
					if !h.dispatchUpdate(ctx, sem, &wg, func() {
						h.handleCallbackQuery(ctx, cb)
					}) {
						break pollLoop
					}
				}
			}
		}

		wg.Wait()

		if ctx.Err() != nil {
			slog.Info("Telegram Bot service stopped gracefully")
			return nil
		}
	}
}

// StartPolling provides backward compatibility for asynchronous callers.
func (h *BotHandler) StartPolling(ctx context.Context) {
	safego.Go("telegram-bot-polling", func() {
		if err := h.Start(ctx); err != nil && ctx.Err() == nil {
			slog.Error("Telegram bot polling exited with error", slog.String("error", err.Error()))
		}
	})
}
