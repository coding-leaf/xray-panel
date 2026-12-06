package middleware

import (
	"bytes"
	"compress/gzip"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"
)

const gzipMinCompressBytes = 512

var gzipWriterPool = sync.Pool{
	New: func() any {
		w, err := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed)
		if err != nil {
			slog.Warn("Failed to create pooled gzip writer", slog.String("error", err.Error()))
			return nil
		}
		return w
	},
}

// AcceptsGzipEncoding reports whether an HTTP Accept-Encoding header accepts gzip
// (explicitly rejecting q<=0 directives).
func AcceptsGzipEncoding(headerVal string) bool {
	if strings.TrimSpace(headerVal) == "" {
		return false
	}
	for _, part := range strings.Split(headerVal, ",") {
		segments := strings.Split(strings.TrimSpace(part), ";")
		encoding := strings.ToLower(strings.TrimSpace(segments[0]))
		if encoding != "gzip" {
			continue
		}
		rejected := false
		for _, param := range segments[1:] {
			kv := strings.SplitN(strings.TrimSpace(param), "=", 2)
			if len(kv) == 2 && strings.EqualFold(strings.TrimSpace(kv[0]), "q") {
				if q, err := strconv.ParseFloat(strings.TrimSpace(kv[1]), 64); err == nil && q <= 0 {
					rejected = true
				}
			}
		}
		if !rejected {
			return true
		}
	}
	return false
}

// GzipAPI compresses compressible text/JSON API responses >= 512B when the client
// advertises Accept-Encoding: gzip. Binary downloads, pre-encoded payloads, and
// small responses pass through uncompressed.
func GzipAPI() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Method == http.MethodHead || c.Request.Method == http.MethodOptions {
			c.Next()
			return
		}
		if !AcceptsGzipEncoding(c.GetHeader("Accept-Encoding")) {
			c.Next()
			return
		}

		origWriter := c.Writer
		gw := &gzipAPIResponseWriter{
			ResponseWriter: origWriter,
			statusCode:     http.StatusOK,
		}
		c.Writer = gw
		defer func() {
			gw.finish()
			c.Writer = origWriter
		}()

		c.Next()
	}
}

type gzipAPIResponseWriter struct {
	gin.ResponseWriter
	statusCode  int
	wroteHeader bool
	decided     bool
	useGzip     bool
	gz          *gzip.Writer
	buf         bytes.Buffer
	writtenSize int
}

func (w *gzipAPIResponseWriter) WriteHeader(code int) {
	if w.wroteHeader {
		return
	}
	w.statusCode = code
	w.wroteHeader = true
	if !statusAllowsBody(code) {
		w.decided = true
		w.useGzip = false
		w.ResponseWriter.WriteHeader(code)
	}
}

func (w *gzipAPIResponseWriter) WriteHeaderNow() {
	if !w.decided {
		w.decide(false)
	}
	w.ResponseWriter.WriteHeaderNow()
}

func (w *gzipAPIResponseWriter) Write(data []byte) (int, error) {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	if len(data) == 0 {
		return 0, nil
	}
	if !w.decided {
		if w.shouldBypassImmediately() {
			w.decide(false)
			return w.writePassthrough(data)
		}
		if w.buf.Len()+len(data) < gzipMinCompressBytes {
			n, err := w.buf.Write(data)
			w.writtenSize += n
			return n, err
		}
		w.decide(true)
	}
	if w.useGzip {
		n, err := w.gz.Write(data)
		w.writtenSize += n
		return n, err
	}
	return w.writePassthrough(data)
}

func (w *gzipAPIResponseWriter) WriteString(s string) (int, error) {
	return w.Write([]byte(s))
}

func (w *gzipAPIResponseWriter) Status() int {
	if w.wroteHeader {
		return w.statusCode
	}
	return w.ResponseWriter.Status()
}

func (w *gzipAPIResponseWriter) Size() int {
	if w.writtenSize > 0 {
		return w.writtenSize
	}
	return w.ResponseWriter.Size()
}

func (w *gzipAPIResponseWriter) Written() bool {
	return w.wroteHeader || w.writtenSize > 0 || w.ResponseWriter.Written()
}

func (w *gzipAPIResponseWriter) Flush() {
	if !w.decided {
		w.decide(false)
	}
	if w.useGzip && w.gz != nil {
		if err := w.gz.Flush(); err != nil {
			slog.Warn("Failed to flush gzip response writer", slog.String("error", err.Error()))
		}
	}
	w.ResponseWriter.Flush()
}

func (w *gzipAPIResponseWriter) writePassthrough(data []byte) (int, error) {
	n, err := w.ResponseWriter.Write(data)
	w.writtenSize += n
	return n, err
}

func (w *gzipAPIResponseWriter) shouldBypassImmediately() bool {
	if !statusAllowsBody(w.statusCode) {
		return true
	}
	h := w.Header()
	if strings.TrimSpace(h.Get("Content-Encoding")) != "" {
		return true
	}
	if strings.Contains(strings.ToLower(h.Get("Content-Disposition")), "attachment") {
		return true
	}
	ct := strings.ToLower(strings.TrimSpace(h.Get("Content-Type")))
	if ct != "" && !isCompressibleContentType(ct) {
		return true
	}
	return false
}

func (w *gzipAPIResponseWriter) decide(allowGzip bool) {
	if w.decided {
		return
	}
	w.decided = true
	if allowGzip && !w.shouldBypassImmediately() {
		h := w.Header()
		ct := strings.ToLower(strings.TrimSpace(h.Get("Content-Type")))
		if ct == "" {
			ct = strings.ToLower(http.DetectContentType(w.buf.Bytes()))
		}
		if isCompressibleContentType(ct) {
			gz, _ := gzipWriterPool.Get().(*gzip.Writer)
			if gz == nil {
				var err error
				gz, err = gzip.NewWriterLevel(w.ResponseWriter, gzip.BestSpeed)
				if err != nil {
					slog.Warn("Failed to create gzip writer, falling back to uncompressed response", slog.String("error", err.Error()))
				}
			} else {
				gz.Reset(w.ResponseWriter)
			}
			if gz != nil {
				w.useGzip = true
				h.Del("Content-Length")
				h.Set("Content-Encoding", "gzip")
				addVaryHeader(h, "Accept-Encoding")
				w.ResponseWriter.WriteHeader(w.statusCode)
				w.gz = gz
				if w.buf.Len() > 0 {
					if _, err := w.gz.Write(w.buf.Bytes()); err != nil {
						slog.Warn("Failed to write buffered response to gzip writer", slog.String("error", err.Error()))
					}
					w.buf.Reset()
				}
				return
			}
		}
	}

	w.useGzip = false
	if w.wroteHeader {
		w.ResponseWriter.WriteHeader(w.statusCode)
	}
	if w.buf.Len() > 0 {
		if _, err := w.ResponseWriter.Write(w.buf.Bytes()); err != nil {
			slog.Warn("Failed to write buffered passthrough response", slog.String("error", err.Error()))
		}
		w.buf.Reset()
	}
}

func (w *gzipAPIResponseWriter) finish() {
	if !w.decided {
		w.decide(w.buf.Len() >= gzipMinCompressBytes)
	}
	if w.useGzip && w.gz != nil {
		if err := w.gz.Close(); err != nil {
			slog.Warn("Failed to close gzip response writer", slog.String("error", err.Error()))
		}
		w.gz.Reset(io.Discard)
		gzipWriterPool.Put(w.gz)
		w.gz = nil
	}
}

func statusAllowsBody(code int) bool {
	return code >= http.StatusOK && code != http.StatusNoContent && code != http.StatusNotModified
}

func isCompressibleContentType(ct string) bool {
	if idx := strings.IndexByte(ct, ';'); idx >= 0 {
		ct = strings.TrimSpace(ct[:idx])
	}
	return strings.HasPrefix(ct, "application/json") ||
		strings.HasPrefix(ct, "text/") ||
		ct == "application/javascript" ||
		ct == "application/xml" ||
		ct == "application/yaml" ||
		ct == "application/x-yaml" ||
		ct == "image/svg+xml"
}

func addVaryHeader(h http.Header, token string) {
	for _, existing := range h.Values("Vary") {
		for _, part := range strings.Split(existing, ",") {
			if strings.EqualFold(strings.TrimSpace(part), token) {
				return
			}
		}
	}
	h.Add("Vary", token)
}
