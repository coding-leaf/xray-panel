package http

import (
	"io/fs"
	"net/http"
	"strings"

	"panel/internal/delivery/http/middleware"

	"github.com/gin-gonic/gin"
)

type Handlers struct {
	Auth      *AuthHandler
	Dashboard *DashboardHandler
	User      *UserHandler
	Inbound   *InboundHandler
	Outbound  *OutboundHandler
	Routing   *RoutingHandler
	Config    *ConfigHandler
	Sub       *SubHandler
	Setting   *SettingHandler
	Log       *LogHandler
	DNS       *DNSHandler
	GeoData   *GeoDataHandler
	Ticket    *TicketHandler
	AuditLog  *AuditLogHandler
	Node        *NodeHandler
	Agent       *AgentHandler
	AgentAuth   gin.HandlerFunc
	CORSOrigins []string
}

func SetupRouter(handlers *Handlers, jwtSecret string, staticFS fs.FS) *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	_ = r.SetTrustedProxies([]string{"127.0.0.1", "::1"})

	// 全局日志与 Recovery 中间件
	r.Use(middleware.SlogLogger())
	r.Use(middleware.Recovery())

	// 严格同源默认 + 可选显式 Origin 白名单 CORS 中间件（永不放行通配符 *）
	corsAllowlist := make(map[string]struct{})
	if handlers != nil {
		for _, raw := range handlers.CORSOrigins {
			origin := strings.TrimRight(strings.TrimSpace(raw), "/")
			if origin == "" || origin == "*" {
				continue
			}
			corsAllowlist[origin] = struct{}{}
		}
	}
	r.Use(func(c *gin.Context) {
		if len(corsAllowlist) > 0 {
			c.Writer.Header().Add("Vary", "Origin")
		}

		origin := strings.TrimSpace(c.GetHeader("Origin"))
		if origin != "" {
			if _, allowed := corsAllowlist[origin]; allowed {
				c.Writer.Header().Set("Access-Control-Allow-Origin", origin)
				c.Writer.Header().Set("Access-Control-Allow-Headers", "Content-Type, Content-Length, Accept-Encoding, X-CSRF-Token, Authorization, accept, origin, Cache-Control, X-Requested-With, X-Request-ID")
				c.Writer.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS, GET, PUT, DELETE")

				if c.Request.Method == http.MethodOptions {
					c.AbortWithStatus(http.StatusNoContent)
					return
				}
				c.Next()
				return
			}

			if c.Request.Method == http.MethodOptions {
				c.AbortWithStatus(http.StatusForbidden)
				return
			}
		}

		c.Next()
	})

	// 限制请求体大小上限为 10MB，防止超大恶意数据包打爆内存引发 OOM
	r.Use(func(c *gin.Context) {
		if c.Request.Body != nil {
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 10<<20)
		}
		c.Next()
	})

	// 公开订阅接口防刷限流 (单 IP 每分钟最多 60 次，保护 SQLite 资源)
	subLimiter := middleware.NewRateLimiter("60-M")

	// 根路径公开订阅接口 (兼容 /sub/:token 与 /sub?token=...)
	r.GET("/sub/:token", subLimiter, handlers.Sub.GetSubscription)
	r.GET("/sub", subLimiter, handlers.Sub.GetSubscription)

	api := r.Group("/api")
	{
		// 公开接口 (登录限制每分钟最多 5 次请求)
		loginLimiter := middleware.NewRateLimiter("5-M")
		api.POST("/auth/login", loginLimiter, handlers.Auth.Login)
		api.GET("/sub/:token", subLimiter, handlers.Sub.GetSubscription)
		api.GET("/sub", subLimiter, handlers.Sub.GetSubscription)

		// 凭据安全兑换公开接口 (单 IP 20 次/分钟, 全局总额 120 次/分钟)
		if handlers.Ticket != nil {
			portalIPLimiter := middleware.NewRateLimiter("20-M")
			portalGlobalLimiter := middleware.NewGlobalRateLimiter("120-M", "global_portal_claim")
			api.POST("/portal/claim", portalGlobalLimiter, portalIPLimiter, handlers.Ticket.ClaimTicket)
		}

		// 远端节点 Agent 独立鉴权同步路由 (单 IP 120 次/分钟防刷限流位于 AgentAuth 之前；严禁绕过或混用管理员 JWT 边界)
		if handlers.Agent != nil && handlers.AgentAuth != nil {
			agentLimiter := middleware.NewRateLimiter("120-M")
			agentGroup := api.Group("/agent")
			agentGroup.Use(agentLimiter, handlers.AgentAuth)
			{
				agentGroup.POST("/sync", handlers.Agent.Sync)
				agentGroup.POST("/commands/:id/result", handlers.Agent.ReportCommandResult)
			}
		}

		// 管理受保护接口 (JWT 鉴权 + TokenVersion 吊销校验)
		authGroup := api.Group("")
		if handlers.Auth != nil {
			authGroup.Use(middleware.JWTAuth(jwtSecret, handlers.Auth.ValidateTokenVersion))
		} else {
			authGroup.Use(middleware.JWTAuth(jwtSecret))
		}
		{
			authGroup.GET("/auth/info", handlers.Auth.GetAdminInfo)
			authGroup.POST("/auth/password", handlers.Auth.ChangePassword)
			authGroup.POST("/auth/change-password", handlers.Auth.ChangePassword)
			authGroup.GET("/auth/2fa/setup", handlers.Auth.Setup2FA)
			authGroup.POST("/auth/2fa/enable", handlers.Auth.Enable2FA)
			authGroup.POST("/auth/2fa/disable", handlers.Auth.Disable2FA)

			// 仪表盘与服务状态
			authGroup.GET("/dashboard", handlers.Dashboard.GetDashboard)
			authGroup.GET("/service/status", handlers.Dashboard.GetServiceStatus)

			// 用户管理
			authGroup.GET("/users", handlers.User.List)
			authGroup.GET("/users/speeds", handlers.User.GetSpeeds)
			authGroup.POST("/users", handlers.User.Create)
			authGroup.PUT("/users/:id", handlers.User.Update)
			authGroup.DELETE("/users/:id", handlers.User.Delete)
			authGroup.POST("/users/:id/reset", handlers.User.ResetTraffic)
			authGroup.POST("/users/:id/reset-traffic", handlers.User.ResetTraffic)
			authGroup.POST("/users/:id/reset-token", handlers.User.ResetToken)
			authGroup.POST("/users/batch-renew", handlers.User.BatchRenew)
			authGroup.POST("/users/batch-reset-traffic", handlers.User.BatchResetTraffic)
			authGroup.POST("/users/batch-status", handlers.User.BatchStatus)
			authGroup.POST("/users/batch-delete", handlers.User.BatchDelete)
			authGroup.GET("/users/:id/share", handlers.User.GetShareLink)
			authGroup.GET("/users/:id/traffic-history", handlers.User.GetTrafficHistory)
			if handlers.Ticket != nil {
				authGroup.POST("/users/:id/tickets", handlers.Ticket.CreateTicket)
			}

			// 节点入站管理
			authGroup.GET("/inbounds", handlers.Inbound.List)
			authGroup.POST("/inbounds", handlers.Inbound.Create)
			authGroup.PUT("/inbounds", handlers.Inbound.Update)
			authGroup.PUT("/inbounds/:id", handlers.Inbound.Update)
			authGroup.DELETE("/inbounds/:id", handlers.Inbound.Delete)
			authGroup.GET("/inbounds/reality-keypair", handlers.Inbound.GenerateRealityKey)
			authGroup.GET("/inbounds/reality-status", handlers.Inbound.GetRealityStatus)
			authGroup.POST("/inbounds/reality-status/check", handlers.Inbound.TriggerRealityCheck)
			authGroup.GET("/v1/inbounds/reality-status", handlers.Inbound.GetRealityStatus)
			authGroup.POST("/v1/inbounds/reality-status/check", handlers.Inbound.TriggerRealityCheck)

			// 出站管理
			authGroup.GET("/outbounds", handlers.Outbound.List)
			authGroup.POST("/outbounds", handlers.Outbound.Save)
			authGroup.DELETE("/outbounds/:tag", handlers.Outbound.Delete)

			// 路由分流规则管理
			authGroup.GET("/routing", handlers.Routing.Get)
			authGroup.POST("/routing", handlers.Routing.Save)

			// DNS 设置管理
			authGroup.GET("/dns", handlers.DNS.Get)
			authGroup.POST("/dns", handlers.DNS.Save)

			// 原始配置在线校验与保存及快照
			authGroup.GET("/config/raw", handlers.Config.GetRaw)
			authGroup.POST("/config/validate", handlers.Config.ValidateRaw)
			authGroup.POST("/config/save", handlers.Config.SaveAndApply)
			authGroup.GET("/config/snapshots", handlers.Config.ListSnapshots)
			authGroup.POST("/config/snapshots/:id/rollback", handlers.Config.RollbackSnapshot)

			// GeoData 规则库与升级
			authGroup.GET("/geodata/status", handlers.GeoData.GetStatus)
			authGroup.GET("/geodata/progress", handlers.GeoData.GetProgress)
			authGroup.POST("/geodata/update", handlers.GeoData.UpdateGeoData)

			// 运行日志查看与清空
			authGroup.GET("/logs", handlers.Log.GetLogs)
			authGroup.POST("/logs/clear", handlers.Log.ClearLogs)

			// 操作审查日志
			if handlers.AuditLog != nil {
				authGroup.GET("/audit-logs", handlers.AuditLog.GetAuditLogs)
				authGroup.DELETE("/audit-logs", handlers.AuditLog.ClearAuditLogs)
			}

			// 系统服务控制
			authGroup.POST("/service/restart", handlers.Config.RestartService)

			// 系统设置
			authGroup.GET("/settings", handlers.Setting.GetSettings)
			authGroup.POST("/settings", handlers.Setting.SaveSettings)
			authGroup.POST("/settings/test-telegram", handlers.Setting.TestTelegram)

			// 远端直连节点管理
			if handlers.Node != nil {
				adminNodes := authGroup.Group("/admin/nodes")
				{
					adminNodes.GET("", handlers.Node.List)
					adminNodes.GET("/:id", handlers.Node.Get)
					adminNodes.GET("/:id/dependencies", handlers.Node.Dependencies)
					adminNodes.POST("", handlers.Node.Create)
					adminNodes.PUT("/:id", handlers.Node.Update)
					adminNodes.DELETE("/:id", handlers.Node.Delete)
					adminNodes.POST("/:id/rotate-token", handlers.Node.RotateToken)
					adminNodes.POST("/:id/reset-traffic", handlers.Node.ResetTraffic)
					adminNodes.GET("/:id/install-script", handlers.Node.InstallScript)
					adminNodes.GET("/:id/commands/:commandId", handlers.Node.GetCommandStatus)
				}
			}
		}
	}

	// 嵌入静态前端资源 (SPA fallback)
	if staticFS != nil {
		fileServer := http.FileServer(http.FS(staticFS))
		r.NoRoute(func(c *gin.Context) {
			path := c.Request.URL.Path
			if strings.HasPrefix(path, "/api") || strings.HasPrefix(path, "/sub") {
				c.JSON(http.StatusNotFound, gin.H{"error": "route not found"})
				return
			}

			// 检查静态资源是否存在（非目录），存在则按路径策略设置缓存头后返回
			trimmed := strings.TrimPrefix(path, "/")
			if trimmed != "" {
				f, err := staticFS.Open(trimmed)
				if err == nil {
					info, statErr := f.Stat()
					_ = f.Close()
					if statErr == nil && !info.IsDir() {
						if strings.HasPrefix(path, "/assets/") {
							c.Header("Cache-Control", "public, max-age=31536000, immutable")
						} else if path == "/index.html" {
							c.Header("Cache-Control", "no-cache")
						}
						fileServer.ServeHTTP(c.Writer, c.Request)
						return
					}
				}
			}

			indexFile, err := staticFS.Open("index.html")
			if err == nil {
				_ = indexFile.Close()
				c.Header("Cache-Control", "no-cache")
				c.Request.URL.Path = "/"
				fileServer.ServeHTTP(c.Writer, c.Request)
				return
			}

			c.String(http.StatusOK, "System API is running. Assets not found.")
		})
	}

	return r
}
