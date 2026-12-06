package http

import (
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"io/fs"
	"mime"
	"net/http"
	stdpath "path"
	"strconv"
	"strings"
	"sync"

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
	Backup    *BackupHandler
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

	// 全局日志、Recovery 与基础安全响应头中间件
	r.Use(middleware.SlogLogger())
	r.Use(middleware.Recovery())
	r.Use(func(c *gin.Context) {
		h := c.Writer.Header()
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; object-src 'none'; base-uri 'self'")
		c.Next()
	})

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
	api.Use(middleware.GzipAPI())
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
			authGroup.POST("/users/:id/unsuspend", handlers.User.Unsuspend)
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

			// 数据库热备与校验
			if handlers.Backup != nil {
				authGroup.GET("/backup/status", handlers.Backup.GetStatus)
				authGroup.GET("/backup/download", handlers.Backup.Download)
				authGroup.POST("/backup/telegram", handlers.Backup.SendToTelegram)
				authGroup.POST("/backup/verify", handlers.Backup.Verify)
			}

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
					adminNodes.POST("/:id/agent-upgrade", handlers.Node.TriggerAgentUpgrade)
					adminNodes.GET("/:id/outbound-rtt", handlers.Node.GetOutboundRTT)
					adminNodes.POST("/:id/probe-rtt", handlers.Node.ProbeOutboundRTT)
				}
			}
		}
	}

	// 嵌入静态前端资源 (SPA fallback，支持构建期预压缩 .gz 透明响应与 ETag 304 协商缓存)
	if staticFS != nil {
		fileServer := http.FileServer(http.FS(staticFS))
		var staticETags sync.Map
		r.NoRoute(func(c *gin.Context) {
			reqPath := c.Request.URL.Path
			if strings.HasPrefix(reqPath, "/api") || strings.HasPrefix(reqPath, "/sub") {
				writeJSONError(c, http.StatusNotFound, ErrCodeNotFound, "route not found")
				return
			}

			cleanPath := stdpath.Clean("/" + reqPath)
			var cacheControl string
			if strings.HasPrefix(cleanPath, "/assets/") {
				cacheControl = "public, max-age=31536000, immutable"
			} else if cleanPath == "/index.html" {
				cacheControl = "no-cache"
			}

			trimmed := strings.TrimPrefix(cleanPath, "/")
			if trimmed != "" && serveStaticOrGzip(c, staticFS, fileServer, &staticETags, trimmed, cleanPath, cacheControl) {
				return
			}

			if serveStaticOrGzip(c, staticFS, fileServer, &staticETags, "index.html", "/", "no-cache") {
				return
			}

			c.String(http.StatusOK, "System API is running. Assets not found.")
		})
	}

	return r
}

func serveStaticOrGzip(
	c *gin.Context,
	staticFS fs.FS,
	fileServer http.Handler,
	etagCache *sync.Map,
	fsPath string,
	serveURLPath string,
	cacheControl string,
) bool {
	if f, err := staticFS.Open(fsPath); err == nil {
		info, statErr := f.Stat()
		_ = f.Close()
		if statErr == nil && !info.IsDir() {
			if cacheControl != "" {
				c.Header("Cache-Control", cacheControl)
			}
			if etag := resolveStaticETag(staticFS, etagCache, fsPath); etag != "" {
				c.Header("ETag", etag)
				if (c.Request.Method == http.MethodGet || c.Request.Method == http.MethodHead) &&
					ifNoneMatchMatches(c.GetHeader("If-None-Match"), etag) {
					c.Status(http.StatusNotModified)
					return true
				}
			}
			if serveURLPath != "" && c.Request.URL.Path != serveURLPath {
				c.Request.URL.Path = serveURLPath
			}
			fileServer.ServeHTTP(c.Writer, c.Request)
			return true
		}
	}

	gzPath := fsPath + ".gz"
	f, err := staticFS.Open(gzPath)
	if err != nil {
		return false
	}
	defer f.Close()

	info, statErr := f.Stat()
	if statErr != nil || info.IsDir() {
		return false
	}

	c.Writer.Header().Add("Vary", "Accept-Encoding")
	if cacheControl != "" {
		c.Header("Cache-Control", cacheControl)
	}
	if etag := resolveStaticETag(staticFS, etagCache, gzPath); etag != "" {
		c.Header("ETag", etag)
		if (c.Request.Method == http.MethodGet || c.Request.Method == http.MethodHead) &&
			ifNoneMatchMatches(c.GetHeader("If-None-Match"), etag) {
			c.Status(http.StatusNotModified)
			return true
		}
	}
	contentType := detectStaticContentType(fsPath)
	if contentType != "" {
		c.Header("Content-Type", contentType)
	}

	if middleware.AcceptsGzipEncoding(c.GetHeader("Accept-Encoding")) {
		c.Header("Content-Encoding", "gzip")
		if info.Size() >= 0 {
			c.Header("Content-Length", strconv.FormatInt(info.Size(), 10))
		}
		c.Status(http.StatusOK)
		if c.Request.Method != http.MethodHead {
			_, _ = io.Copy(c.Writer, f)
		}
		return true
	}

	gzReader, gzErr := gzip.NewReader(f)
	if gzErr != nil {
		writeInternalError(c, "failed to decompress static asset", gzErr)
		return true
	}
	defer gzReader.Close()

	c.Status(http.StatusOK)
	if c.Request.Method != http.MethodHead {
		_, _ = io.Copy(c.Writer, gzReader)
	}
	return true
}

func resolveStaticETag(staticFS fs.FS, cache *sync.Map, path string) string {
	if cache != nil {
		if v, ok := cache.Load(path); ok {
			if s, ok := v.(string); ok {
				return s
			}
		}
	}
	f, err := staticFS.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	sum := h.Sum(nil)
	etag := `W/"` + hex.EncodeToString(sum[:8]) + `"`
	if cache != nil {
		cache.Store(path, etag)
	}
	return etag
}

func ifNoneMatchMatches(headerVal, etag string) bool {
	trimmed := strings.TrimSpace(headerVal)
	if trimmed == "" || etag == "" {
		return false
	}
	if trimmed == "*" {
		return true
	}
	normTarget := strings.TrimPrefix(strings.TrimSpace(etag), "W/")
	for _, part := range strings.Split(trimmed, ",") {
		cand := strings.TrimSpace(part)
		if cand == "*" {
			return true
		}
		if strings.TrimPrefix(cand, "W/") == normTarget {
			return true
		}
	}
	return false
}

func detectStaticContentType(fsPath string) string {
	ext := strings.ToLower(stdpath.Ext(fsPath))
	switch ext {
	case ".html", ".htm":
		return "text/html; charset=utf-8"
	case ".js", ".mjs":
		return "application/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".json":
		return "application/json; charset=utf-8"
	}
	return mime.TypeByExtension(ext)
}
