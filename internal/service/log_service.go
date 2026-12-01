package service

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"panel/internal/domain"
)

type LogReader interface {
	GetLogPaths() (accessLog, errorLog string)
	ReadLastLinesFiltered(filePath string, maxLines int, filter domain.LogFilter) ([]string, error)
	ParseAccessLog(line string) *domain.AccessLogEntry
	ParseErrorLog(line string) *domain.ErrorLogEntry
}

type LogService struct {
	reader     LogReader
	configPath string
}

func NewLogService(reader LogReader) *LogService {
	return &LogService{reader: reader}
}

// WithConfigPath 注入启动期 Xray 配置文件路径，用于解析相对日志路径与划定受控日志根目录。
func (s *LogService) WithConfigPath(configPath string) *LogService {
	s.configPath = strings.TrimSpace(configPath)
	return s
}

type LogResponse struct {
	Type     string                  `json:"type"`
	FilePath string                  `json:"filePath"`
	Lines    []string                `json:"lines"`
	Access   []domain.AccessLogEntry `json:"access,omitempty"`
	Errors   []domain.ErrorLogEntry  `json:"errors,omitempty"`
}

func (s *LogService) GetRecentLogs(ctx context.Context, logType string, maxLines int, filters ...domain.LogFilter) (*LogResponse, error) {
	accessPath, errorPath := s.reader.GetLogPaths()

	var targetPath string
	if logType == "error" {
		targetPath = errorPath
	} else {
		logType = "access"
		targetPath = accessPath
	}

	if targetPath == "" {
		return &LogResponse{
			Type:     logType,
			FilePath: "未在 config.json 的 log 字段中配置",
			Lines:    []string{"提示: 当前配置文件中未指定 log.access 或 log.error 路径"},
		}, nil
	}

	resolvedPath, err := s.resolveAndValidateLogPath(targetPath)
	if err != nil {
		return nil, err
	}

	filter := domain.LogFilter{}
	if len(filters) > 0 {
		filter = filters[0]
	}

	lines, err := s.reader.ReadLastLinesFiltered(resolvedPath, maxLines, filter)
	if err != nil {
		return &LogResponse{
			Type:     logType,
			FilePath: resolvedPath,
			Lines:    []string{fmt.Sprintf("读取日志文件失败: %v", err)},
		}, nil
	}

	resp := &LogResponse{
		Type:     logType,
		FilePath: resolvedPath,
		Lines:    lines,
	}

	if logType == "access" {
		entries := make([]domain.AccessLogEntry, 0, len(lines))
		for _, l := range lines {
			if e := s.reader.ParseAccessLog(l); e != nil {
				entries = append(entries, *e)
			}
		}
		resp.Access = entries
	} else {
		entries := make([]domain.ErrorLogEntry, 0, len(lines))
		for _, l := range lines {
			if e := s.reader.ParseErrorLog(l); e != nil {
				entries = append(entries, *e)
			}
		}
		resp.Errors = entries
	}

	return resp, nil
}

// ClearLogs 安全截断日志文件（大小置为 0）
func (s *LogService) ClearLogs(ctx context.Context, logType string) error {
	accessPath, errorPath := s.reader.GetLogPaths()

	var targetPath string
	if logType == "error" {
		targetPath = errorPath
	} else {
		targetPath = accessPath
	}

	if targetPath == "" {
		return fmt.Errorf("当前未配置 %s 日志路径", logType)
	}

	resolvedPath, err := s.resolveAndValidateLogPath(targetPath)
	if err != nil {
		return err
	}

	if fi, statErr := os.Stat(resolvedPath); statErr == nil && fi.IsDir() {
		return fmt.Errorf("%w: log path points to a directory", domain.ErrInvalidInput)
	}

	if err := os.Truncate(resolvedPath, 0); err != nil {
		return fmt.Errorf("清空日志文件失败: %w", err)
	}

	return nil
}

func (s *LogService) resolveAndValidateLogPath(rawPath string) (string, error) {
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "" {
		return "", fmt.Errorf("%w: empty log path", domain.ErrInvalidInput)
	}
	for _, r := range trimmed {
		if r < 0x20 || r == 0x7f {
			return "", fmt.Errorf("%w: log path contains invalid control characters", domain.ErrInvalidInput)
		}
	}
	if hasPathTraversalSegment(trimmed) {
		return "", fmt.Errorf("%w: log path traversal is forbidden", domain.ErrInvalidInput)
	}

	cwd, err := os.Getwd()
	if err != nil {
		cwd = "."
	}

	var configDir string
	if s.configPath != "" {
		configDir = filepath.Dir(s.configPath)
	}

	candidate := filepath.Clean(trimmed)
	if !filepath.IsAbs(candidate) && !strings.HasPrefix(trimmed, "/") && !strings.HasPrefix(trimmed, "\\") {
		baseDir := cwd
		if configDir != "" {
			baseDir = configDir
		}
		candidate = filepath.Join(baseDir, candidate)
	}
	absTarget, err := filepath.Abs(candidate)
	if err != nil {
		return "", fmt.Errorf("%w: resolve log path failed: %v", domain.ErrInvalidInput, err)
	}

	allowedRoots := s.buildAllowedLogRoots(cwd, configDir)
	if !isWithinAnyRoot(absTarget, allowedRoots) {
		return "", fmt.Errorf("%w: log path %q is outside allowed directories", domain.ErrInvalidInput, rawPath)
	}

	realTarget, hasReal, err := resolveExistingSymlinks(absTarget)
	if err != nil {
		return "", fmt.Errorf("%w: resolve log path symlinks failed: %v", domain.ErrInvalidInput, err)
	}
	if hasReal {
		realRoots := resolveAllowedRootSymlinks(allowedRoots)
		if !isWithinAnyRoot(realTarget, realRoots) {
			return "", fmt.Errorf("%w: log path %q resolves outside allowed directories", domain.ErrInvalidInput, rawPath)
		}
		return realTarget, nil
	}
	return absTarget, nil
}

func (s *LogService) buildAllowedLogRoots(cwd, configDir string) []string {
	candidates := []string{
		"/var/log/xray",
		"/var/log",
		filepath.Join(cwd, "logs"),
		os.TempDir(),
	}
	if configDir != "" {
		candidates = append(candidates, configDir)
	}
	if extra := strings.TrimSpace(os.Getenv("PANEL_ALLOWED_LOG_DIRS")); extra != "" {
		for _, dir := range filepath.SplitList(extra) {
			if d := strings.TrimSpace(dir); d != "" {
				candidates = append(candidates, d)
			}
		}
	}

	seen := make(map[string]struct{}, len(candidates))
	roots := make([]string, 0, len(candidates))
	for _, c := range candidates {
		absRoot, err := filepath.Abs(filepath.Clean(c))
		if err != nil || absRoot == "" {
			continue
		}
		if _, ok := seen[absRoot]; ok {
			continue
		}
		seen[absRoot] = struct{}{}
		roots = append(roots, absRoot)
	}
	return roots
}

func resolveAllowedRootSymlinks(roots []string) []string {
	resolved := make([]string, 0, len(roots)*2)
	seen := make(map[string]struct{}, len(roots)*2)
	add := func(p string) {
		if p == "" {
			return
		}
		if _, ok := seen[p]; !ok {
			seen[p] = struct{}{}
			resolved = append(resolved, p)
		}
	}
	for _, r := range roots {
		add(r)
		if realR, err := filepath.EvalSymlinks(r); err == nil {
			add(realR)
		}
	}
	return resolved
}

func resolveExistingSymlinks(absTarget string) (string, bool, error) {
	fi, err := os.Lstat(absTarget)
	if err == nil {
		if fi.IsDir() {
			return "", false, fmt.Errorf("path is a directory")
		}
		realPath, evalErr := filepath.EvalSymlinks(absTarget)
		if evalErr != nil {
			return "", false, evalErr
		}
		return realPath, true, nil
	}
	if !os.IsNotExist(err) {
		return "", false, err
	}

	// File doesn't exist yet: walk up to nearest existing ancestor to catch symlinked parent directories.
	cur := filepath.Dir(absTarget)
	tail := filepath.Base(absTarget)
	for cur != "" {
		if _, statErr := os.Lstat(cur); statErr == nil {
			realDir, evalErr := filepath.EvalSymlinks(cur)
			if evalErr != nil {
				return "", false, evalErr
			}
			return filepath.Join(realDir, tail), true, nil
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		tail = filepath.Join(filepath.Base(cur), tail)
		cur = parent
	}
	return absTarget, false, nil
}

func isWithinAnyRoot(target string, roots []string) bool {
	for _, root := range roots {
		rel, err := filepath.Rel(root, target)
		if err != nil {
			continue
		}
		if rel != "" && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

func hasPathTraversalSegment(raw string) bool {
	normalized := strings.ReplaceAll(raw, "\\", "/")
	for _, seg := range strings.Split(normalized, "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}
