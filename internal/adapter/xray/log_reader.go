package xray

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"sync"

	"panel/internal/domain"
)

var (
	logBufferPool = sync.Pool{
		New: func() any {
			b := make([]byte, 64*1024)
			return &b
		},
	}
)

type AccessLogEntry = domain.AccessLogEntry
type ErrorLogEntry = domain.ErrorLogEntry
type LogFilter = domain.LogFilter

// ReadLastLinesFiltered 从文件末尾反向高效分块读取（64KB Chunk Buffer，带 10MB/30,000 行安全预算与 sync.Pool 缓冲复用）
func ReadLastLinesFiltered(filePath string, maxLines int, filter LogFilter) ([]string, error) {
	if filePath == "" {
		return []string{}, nil
	}
	if maxLines <= 0 {
		maxLines = 100
	}
	if maxLines > 3000 {
		maxLines = 3000
	}

	file, err := os.Open(filePath)
	if err != nil {
		return nil, fmt.Errorf("open log file failed: %w", err)
	}
	defer file.Close()

	stat, err := file.Stat()
	if err != nil {
		return nil, err
	}
	fileSize := stat.Size()
	if fileSize == 0 {
		return []string{}, nil
	}

	const maxScanBytes = int64(10 * 1024 * 1024) // 最大逆向扫描 10MB
	const maxScanLines = 30000                   // 最大逆向扫描 30,000 行
	const maxLineBytes = 1024 * 1024             // 单行最大长度上限 1MB（防止无换行超长单行触发 OOM）

	bufPtr := logBufferPool.Get().(*[]byte)
	defer logBufferPool.Put(bufPtr)
	buf := *bufPtr

	var lines []string
	bufSize := int64(len(buf))
	offset := fileSize
	var remainderChunks [][]byte
	remainderBytes := 0
	scannedLines := 0
	scannedBytes := int64(0)

	assembleReversedChunks := func(prefix []byte, chunks [][]byte, totalChunkBytes int) []byte {
		if len(prefix) >= maxLineBytes {
			return prefix[:maxLineBytes]
		}
		total := len(prefix) + totalChunkBytes
		if total > maxLineBytes {
			total = maxLineBytes
		}
		out := make([]byte, total)
		pos := copy(out, prefix)
		for i := len(chunks) - 1; i >= 0 && pos < total; i-- {
			n := copy(out[pos:], chunks[i])
			pos += n
		}
		return out
	}

	for offset > 0 && len(lines) < maxLines && scannedLines < maxScanLines && scannedBytes < maxScanBytes {
		readSize := bufSize
		if offset < readSize {
			readSize = offset
		}
		offset -= readSize
		scannedBytes += readSize

		n, err := file.ReadAt(buf[:readSize], offset)
		if err != nil && err != io.EOF {
			return nil, err
		}
		chunk := buf[:n]

		for len(chunk) > 0 && len(lines) < maxLines && scannedLines < maxScanLines {
			idx := bytes.LastIndexByte(chunk, '\n')
			if idx == -1 {
				// 反向暂存当前分块（O(N) 避免反复 realloc+copy 导致的 O(N²) 开销），超出单行上限则丢弃尾部多余分块
				if remainderBytes < maxLineBytes {
					remainingCap := maxLineBytes - remainderBytes
					sliceStart := 0
					if len(chunk) > remainingCap {
						sliceStart = len(chunk) - remainingCap
					}
					part := chunk[sliceStart:]
					cp := make([]byte, len(part))
					copy(cp, part)
					remainderChunks = append(remainderChunks, cp)
					remainderBytes += len(cp)
				}
				chunk = nil
				break
			}

			linePart := chunk[idx+1:]
			var fullLine []byte
			if len(remainderChunks) > 0 {
				fullLine = assembleReversedChunks(linePart, remainderChunks, remainderBytes)
				remainderChunks = remainderChunks[:0]
				remainderBytes = 0
			} else {
				fullLine = linePart
			}

			chunk = chunk[:idx]
			trimmed := bytes.TrimRight(fullLine, "\r\n")
			if len(trimmed) == 0 {
				continue
			}

			scannedLines++
			if scannedLines > maxScanLines {
				break
			}

			if matchLineBytes(trimmed, filter) {
				lines = append(lines, string(trimmed))
			}
		}
	}

	if len(remainderChunks) > 0 && len(lines) < maxLines && scannedLines < maxScanLines && scannedBytes < maxScanBytes {
		fullLine := assembleReversedChunks(nil, remainderChunks, remainderBytes)
		trimmed := bytes.TrimRight(fullLine, "\r\n")
		if len(trimmed) > 0 && matchLineBytes(trimmed, filter) {
			lines = append(lines, string(trimmed))
		}
	}

	if len(lines) > maxLines {
		lines = lines[:maxLines]
	}

	// 反转恢复为时间正序（从旧到新）
	for i, j := 0, len(lines)-1; i < j; i, j = i+1, j-1 {
		lines[i], lines[j] = lines[j], lines[i]
	}

	return lines, nil
}
