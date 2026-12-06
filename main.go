package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"golang.org/x/sync/errgroup"

	"panel/internal/adapter/monitor"
	"panel/internal/adapter/reality"
	"panel/internal/adapter/repository"
	"panel/internal/adapter/telegram"
	"panel/internal/adapter/xray"
	"panel/internal/app"
	"panel/internal/config"
	deliveryCron "panel/internal/delivery/cron"
	deliveryHTTP "panel/internal/delivery/http"
	"panel/internal/domain"
	"panel/internal/pkg/logger"
	"panel/internal/pkg/safego"
	"panel/internal/service"
)

var (
	Version   = "v2.11.1"
	Commit    = "dev"
	BuildTime = "unknown"
)

func main() {
	// 1. 加载配置与初始化结构化日志
	cfg := config.Load(Version, Commit, BuildTime)
	logger.Init(cfg.LogLevel, cfg.LogJSON)

	slog.Info("Starting Xray Decoupled Panel",
		slog.String("version", cfg.PanelVersion),
		slog.String("host", cfg.ListenHost),
		slog.String("port", cfg.ListenPort),
		slog.String("addr", cfg.ListenAddr()),
		slog.String("xray_grpc", cfg.XrayGRPCAddr),
		slog.String("db_path", cfg.DBPath),
	)

	// 2. 初始化持久化 SQLite（读写分离双池：写池 MaxOpen=1，文件型只读池 MaxOpen=4）
	dbPool, err := repository.InitSQLitePool(cfg.DBPath)
	if err != nil {
		slog.Error("Failed to init SQLite", slog.String("error", err.Error()))
		os.Exit(1)
	}
	db := dbPool.WriteDB
	readDB := dbPool.ReadDB

	userRepo := repository.NewUserRepository(db).WithReadDB(readDB)
	inboundRepo := repository.NewInboundRepository(db).WithReadDB(readDB)
	trafficLogRepo := repository.NewGormTrafficLogRepository(db).WithReadDB(readDB)
	snapshotRepo := repository.NewGormConfigSnapshotRepository(db)
	settingRepo := repository.NewSettingRepository(db).WithReadDB(readDB)
	adminRepo := repository.NewAdminRepository(db)
	ticketRepo := repository.NewTicketRepository(db)
	auditLogRepo := repository.NewGormAuditLogRepository(db).WithReadDB(readDB)
	nodeRepo := repository.NewNodeRepository(db).WithReadDB(readDB)

	// 3. 启动期核心路径只读锁定与旧版数据库兼容解析
	bgCtx := context.Background()
	dbSettings, err := settingRepo.GetAll(bgCtx)
	if err != nil {
		slog.Warn("Failed to preload settings during startup legacy path resolution", slog.String("error", err.Error()))
	}
	legacyPathKeys := config.ApplyLegacyCorePaths(cfg, dbSettings)
	effectiveGeoDataDir := service.ResolveGeoDataDir(cfg.XrayBinPath, cfg.XrayGeoDataDir)

	// 4. 初始化适配器 Adapters
	grpcClient := xray.NewGRPCClient(cfg.XrayGRPCAddr)
	configMgr := xray.NewConfigManager(cfg.XrayConfigPath, cfg.XrayBinPath)
	configMgr.SetServiceName(cfg.ServiceName)
	supervisor := xray.NewSystemdSupervisor(cfg.ServiceName, cfg.XrayBinPath)
	xrayManager := xray.NewManager(grpcClient, configMgr, supervisor, inboundRepo)
	hostMonitor := monitor.NewGopsutilMonitor()

	// 确保 JWT Secret 安全初始化 (优先使用环境变量/参数，未指定则从数据库加载或自动生成高熵密钥)
	if cfg.JWTSecret == "" || cfg.JWTSecret == "super-secret-key-change-me" {
		savedSecret, err := settingRepo.Get(bgCtx, "jwt_secret")
		if err == nil && savedSecret != "" {
			cfg.JWTSecret = savedSecret
		} else {
			randomBytes := make([]byte, 32)
			if _, err := rand.Read(randomBytes); err != nil {
				slog.Error("Failed to generate secure random JWT secret", slog.String("error", err.Error()))
				os.Exit(1)
			}
			cfg.JWTSecret = hex.EncodeToString(randomBytes)
			if err := settingRepo.Set(bgCtx, "jwt_secret", cfg.JWTSecret); err != nil {
				slog.Warn("Failed to persist JWT secret to database", slog.String("error", err.Error()))
			} else {
				slog.Info("Generated and persisted secure high-entropy JWT secret")
			}
		}
	}
	tgToken, err := settingRepo.Get(bgCtx, "tg_bot_token")
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		slog.Warn("Failed to load Telegram bot token setting", slog.String("error", err.Error()))
	}
	tgChatIDStr, err := settingRepo.Get(bgCtx, "tg_admin_chat_id")
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		slog.Warn("Failed to load Telegram admin chat ID setting", slog.String("error", err.Error()))
	}
	var tgChatID int64
	if tgChatIDStr != "" {
		parsedID, err := strconv.ParseInt(tgChatIDStr, 10, 64)
		if err != nil {
			slog.Warn("Failed to parse Telegram admin chat ID setting", slog.String("error", err.Error()))
		} else {
			tgChatID = parsedID
		}
	}

	botAdapter := telegram.NewBotAdapter(tgToken, tgChatID)
	if err := botAdapter.Init(); err != nil {
		slog.Warn("Failed to initialize Telegram bot adapter", slog.String("error", err.Error()))
	}

	// 4. 初始化业务用例深模块 Services
	grpcPort := 8080
	if cfg.XrayGRPCAddr != "" {
		if _, portStr, err := net.SplitHostPort(cfg.XrayGRPCAddr); err == nil {
			if p, err := strconv.Atoi(portStr); err == nil && p > 0 {
				grpcPort = p
			}
		} else if p, err := strconv.Atoi(cfg.XrayGRPCAddr); err == nil && p > 0 {
			grpcPort = p
		}
	}
	compiler := xray.NewXrayCompiler(grpcPort)
	if savedLogLevel, err := settingRepo.Get(bgCtx, "xray_log_level"); err == nil && savedLogLevel != "" {
		compiler.SetLogLevel(savedLogLevel)
	}

	nodeSvc := service.NewNodeService(nodeRepo, inboundRepo, userRepo, compiler)
	configSvc := service.NewConfigService(configMgr, supervisor, inboundRepo, userRepo, snapshotRepo, compiler).
		WithNodeCacheInvalidator(nodeSvc).
		WithNodeRepo(nodeRepo)
	nodeSvc.WithLocalOutboundsProvider(configSvc.ListOutbounds)
	if err := configSvc.SyncFromFile(bgCtx); err != nil {
		slog.Error("failed to sync config from file on startup, proceeding with database config", slog.Any("error", err))
	}
	if err := configSvc.RecompileAndApply(bgCtx, "面板启动自动同步与编译配置"); err != nil {
		slog.Error("CRITICAL: failed to compile or reload xray config on startup", slog.Any("error", err))
		// 尝试从最近快照回滚降级
		snapshots, sErr := configSvc.ListSnapshots(bgCtx, 1)
		if sErr == nil && len(snapshots) > 0 {
			slog.Warn("attempting fallback to last known good config snapshot", slog.Uint64("snapshot_id", uint64(snapshots[0].ID)))
			if rErr := configSvc.RollbackSnapshot(bgCtx, snapshots[0].ID); rErr != nil {
				slog.Error("DEGRADED: fallback snapshot rollback also failed, running in degraded state", slog.Any("error", rErr))
			} else {
				slog.Info("successfully recovered startup config from snapshot fallback", slog.Uint64("snapshot_id", uint64(snapshots[0].ID)))
			}
		} else {
			slog.Error("DEGRADED: no fallback snapshot available, running in degraded state")
		}
	}

	userSvc := service.NewUserService(userRepo, inboundRepo, trafficLogRepo, xrayManager, configSvc).
		WithTicketRepo(ticketRepo).
		WithNodeCacheInvalidator(nodeSvc)
	botHandler := telegram.NewBotHandler(botAdapter, userRepo, inboundRepo, hostMonitor, xrayManager, userSvc, cfg.PublicURL).
		WithNodeService(nodeSvc)
	subSvc := service.NewSubService(userRepo, inboundRepo, settingRepo).WithNodeRepo(nodeRepo)
	monitorSvc := service.NewMonitorService(hostMonitor, xrayManager, userRepo, inboundRepo)
	alertSvc := service.NewAlertService(botAdapter, userRepo, hostMonitor, configMgr).
		WithNodeQuota(nodeRepo)
	nodeSvc.WithStateChangeNotifier(alertSvc.NotifyNodeStateChange)
	rootCtx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()

	logSvc := service.NewLogService(configMgr).WithConfigPath(cfg.XrayConfigPath)
	geoSvc := service.NewGeoDataService(cfg.XrayBinPath, xrayManager, nil).
		WithGeoDataDir(effectiveGeoDataDir).
		WithLifecycleContext(rootCtx)
	ticketSvc := service.NewTicketService(ticketRepo, userRepo, subSvc, settingRepo)
	auditLogSvc := service.NewAuditLogService(auditLogRepo)
	authSvc := service.NewAuthService(adminRepo, cfg.JWTSecret, auditLogSvc)
	authSvc.SetInitialPasswordFile(repository.InitialPasswordFilePath(cfg.DBPath))
	settingSvc := service.NewSettingService(settingRepo, configMgr, supervisor, botAdapter, auditLogSvc).
		WithLogLevelSetter(compiler).
		WithRecompiler(configSvc).
		WithCorePaths(service.CorePathSettings{
			XrayBinPath:     cfg.XrayBinPath,
			XrayConfigPath:  cfg.XrayConfigPath,
			XrayServiceName: cfg.ServiceName,
			XrayGeoDataDir:  effectiveGeoDataDir,
			LegacyPathKeys:  legacyPathKeys,
		})
	realityProber := reality.NewDefaultRealityProber()
	realityMonitorSvc := service.NewRealityMonitorService(inboundRepo, realityProber, alertSvc)
	backupAdapter := repository.NewSQLiteBackupAdapter(db, cfg.DBPath)
	backupSvc := service.NewBackupService(backupAdapter, settingRepo, botAdapter, auditLogSvc)
	ipLimitSvc := service.NewIPLimitService(
		domain.NewUserOnlineIPTracker(),
		userRepo,
		settingRepo,
		xrayManager,
		xrayManager,
		nodeSvc,
		alertSvc,
		auditLogSvc,
	)
	nodeSvc.WithOnlineIPReporter(ipLimitSvc)
	userSvc.WithOnlineIPProvider(ipLimitSvc)

	// 5. 初始化 HTTP API 处理器
	handlers := &deliveryHTTP.Handlers{
		Auth:      deliveryHTTP.NewAuthHandler(authSvc),
		Dashboard: deliveryHTTP.NewDashboardHandler(monitorSvc, cfg.PanelVersion, cfg.Commit, cfg.BuildTime),
		User:      deliveryHTTP.NewUserHandler(userSvc, subSvc, auditLogSvc).WithIPLimitService(ipLimitSvc),
		Inbound:   deliveryHTTP.NewInboundHandler(configSvc, auditLogSvc, realityMonitorSvc),
		Outbound:  deliveryHTTP.NewOutboundHandler(configSvc, auditLogSvc),
		Routing:   deliveryHTTP.NewRoutingHandler(configSvc, auditLogSvc),
		Config:    deliveryHTTP.NewConfigHandler(configSvc, auditLogSvc),
		Sub:       deliveryHTTP.NewSubHandler(subSvc),
		Setting:   deliveryHTTP.NewSettingHandler(settingSvc),
		Backup:    deliveryHTTP.NewBackupHandler(backupSvc),
		Log:       deliveryHTTP.NewLogHandler(logSvc, auditLogSvc).WithNodeService(nodeSvc),
		DNS:       deliveryHTTP.NewDNSHandler(configSvc),
		GeoData:   deliveryHTTP.NewGeoDataHandler(geoSvc).WithNodeService(nodeSvc),
		Ticket:    deliveryHTTP.NewTicketHandler(ticketSvc),
		AuditLog:  deliveryHTTP.NewAuditLogHandler(auditLogSvc),
		Node:      deliveryHTTP.NewNodeHandler(nodeSvc, auditLogSvc),
		Agent:       deliveryHTTP.NewAgentHandler(nodeSvc),
		AgentAuth:   deliveryHTTP.AgentAuth(nodeSvc),
		CORSOrigins: cfg.CORSOrigins,
	}

	staticFS := getStaticFS()
	router := deliveryHTTP.SetupRouter(handlers, cfg.JWTSecret, staticFS)

	// 6. 生命周期管理与统一服务编排调度
	httpSvc := deliveryHTTP.NewServer(cfg.ListenHost, cfg.ListenPort, router, deliveryHTTP.WithShutdownTimeout(5*time.Second))
	syncJob := deliveryCron.NewTrafficSyncJob(xrayManager, userRepo, inboundRepo, trafficLogRepo, alertSvc, userSvc, ticketRepo, 5*time.Second).
		WithNodeQuotaCron(nodeSvc).
		WithNodeBatchRepo(nodeRepo).
		WithIPLimitEvaluator(ipLimitSvc, 15*time.Second)
	realitySyncJob := deliveryCron.NewRealitySyncJob(realityMonitorSvc, 12*time.Hour)
	backupSyncJob := deliveryCron.NewBackupSyncJob(backupSvc, 10*time.Minute)

	services := []struct {
		name    string
		service app.Service
	}{
		{name: "Host Monitor", service: hostMonitor},
		{name: "HTTP Server", service: httpSvc},
		{name: "Traffic Sync Job", service: syncJob},
		{name: "Reality Sync Job", service: realitySyncJob},
		{name: "Backup Sync Job", service: backupSyncJob},
		{name: "Telegram Bot", service: botHandler},
	}

	// 使用 errgroup.WithContext 统一拉起所有 Service
	g, gCtx := errgroup.WithContext(rootCtx)

	for _, s := range services {
		svc := s
		g.Go(func() error {
			slog.Info("Starting service", slog.String("name", svc.name))
			if err := safego.RunErr(svc.name, func() error {
				return svc.service.Start(gCtx)
			}); err != nil {
				slog.Error("Service exited with error", slog.String("name", svc.name), slog.String("error", err.Error()))
				return fmt.Errorf("%s: %w", svc.name, err)
			}
			if gCtx.Err() == nil {
				err := fmt.Errorf("service %s stopped unexpectedly", svc.name)
				slog.Error("Service stopped unexpectedly", slog.String("name", svc.name))
				return err
			}
			slog.Info("Service stopped cleanly", slog.String("name", svc.name))
			return nil
		})
	}

	slog.Info("All background services orchestrated and running")

	// 等待所有服务退出 (任一服务异常崩溃或收到外部终止信号时，级联通知所有服务优雅退出)
	var exitCode int
	if err := g.Wait(); err != nil {
		slog.Error("Application terminated due to service failure", slog.String("error", err.Error()))
		exitCode = 1
	} else {
		slog.Info("All background services shut down gracefully")
	}

	// 退出阶段：释放外部连接与数据库锁
	slog.Info("Executing application cleanup phases...")

	// 阶段 1: 停止后台 GeoData 下载任务并关闭外部客户端连接
	slog.Info("[Phase 1/2] Stopping GeoData background worker and closing Xray gRPC client connection...")
	geoShutdownCtx, geoCancel := context.WithTimeout(context.Background(), 5*time.Second)
	if err := geoSvc.Shutdown(geoShutdownCtx); err != nil {
		slog.Warn("GeoData background worker did not finish before shutdown timeout", slog.String("error", err.Error()))
	}
	geoCancel()
	if err := grpcClient.Close(); err != nil {
		slog.Warn("Failed to close Xray gRPC client cleanly", slog.String("error", err.Error()))
	} else {
		slog.Info("Xray gRPC client connection closed successfully")
	}

	// 阶段 2: 所有服务退出后，统一关闭双连接池释放数据库锁，再退出主进程
	slog.Info("[Phase 2/2] Closing database storage pools to release database file lock...")
	if err := dbPool.Close(); err != nil {
		slog.Error("Failed to close database storage", slog.String("error", err.Error()))
		if exitCode == 0 {
			exitCode = 1
		}
	} else {
		slog.Info("Database storage closed and file locks released successfully")
	}

	slog.Info("Panel server exited safely")
	if exitCode != 0 {
		os.Exit(exitCode)
	}
}
