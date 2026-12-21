package engine

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ParseLogLine converts a raw output line into a structured LogEntry.
// If the line is a JSON object (e.g., slog, zap, pino, zerolog), it extracts
// level, message, and sorted extra fields while preserving Raw.
func ParseLogLine(proc, stream, raw string, seq uint64, ts time.Time) LogEntry {
	entry := LogEntry{
		Seq:       seq,
		Timestamp: ts,
		Process:   proc,
		Stream:    stream,
		Raw:       raw,
		Message:   raw,
	}

	trimmed := strings.TrimSpace(raw)
	if len(trimmed) >= 2 && trimmed[0] == '{' && trimmed[len(trimmed)-1] == '}' {
		var obj map[string]any
		if err := json.Unmarshal([]byte(trimmed), &obj); err == nil && len(obj) > 0 {
			entry.IsJSON = true
			parseJSONFields(&entry, obj)
			return entry
		}
	}

	entry.Level = inferLevelFromText(trimmed, stream)
	return entry
}

func parseJSONFields(entry *LogEntry, obj map[string]any) {
	skip := make(map[string]bool)

	// Extract level (supports string levels & pino numeric levels).
	for _, k := range []string{"level", "lvl", "severity", "log.level"} {
		if v, ok := obj[k]; ok {
			entry.Level = parseJSONLevel(v)
			skip[k] = true
			break
		}
	}

	// Extract message.
	for _, k := range []string{"msg", "message", "text", "error"} {
		if v, ok := obj[k]; ok {
			if s, ok := v.(string); ok {
				entry.Message = s
				if k != "error" {
					skip[k] = true
				}
				break
			}
		}
	}

	// Skip timestamp keys since devrun renders its own aligned timestamp.
	for _, k := range []string{"time", "ts", "timestamp", "@timestamp"} {
		if _, ok := obj[k]; ok {
			skip[k] = true
		}
	}

	// Collect remaining fields sorted by key for stable, readable display.
	keys := make([]string, 0, len(obj))
	for k := range obj {
		if !skip[k] {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)

	fields := make([]LogField, 0, len(keys))
	for _, k := range keys {
		fields = append(fields, LogField{
			Key:   k,
			Value: formatJSONValue(obj[k]),
		})
	}
	entry.Fields = fields
}

func parseJSONLevel(v any) LogLevel {
	switch val := v.(type) {
	case string:
		switch strings.ToLower(strings.TrimSpace(val)) {
		case "trace", "debug", "dbg":
			return LevelDebug
		case "info", "inf", "notice":
			return LevelInfo
		case "warn", "warning", "wrn":
			return LevelWarn
		case "error", "err", "fatal", "panic", "dpanic", "critical", "crit":
			return LevelError
		}
	case float64:
		// Pino / Bunyan numeric levels: 10=trace, 20=debug, 30=info, 40=warn, 50=error, 60=fatal
		switch {
		case val <= 20:
			return LevelDebug
		case val <= 30:
			return LevelInfo
		case val <= 40:
			return LevelWarn
		default:
			return LevelError
		}
	}
	return LevelUnknown
}

func formatJSONValue(v any) string {
	switch val := v.(type) {
	case string:
		if strings.ContainsAny(val, " \t") {
			return strconv.Quote(val)
		}
		return val
	case float64:
		return strconv.FormatFloat(val, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(val)
	case nil:
		return "null"
	default:
		b, err := json.Marshal(val)
		if err != nil {
			return fmt.Sprintf("%v", val)
		}
		return string(b)
	}
}

func inferLevelFromText(line, stream string) LogLevel {
	upper := strings.ToUpper(line)
	switch {
	case strings.Contains(upper, "FATAL") || strings.Contains(upper, "PANIC") ||
		strings.Contains(upper, "ERROR") || strings.Contains(upper, "[ERR]"):
		return LevelError
	case strings.Contains(upper, "WARN") || strings.Contains(upper, "[WRN]"):
		return LevelWarn
	case strings.Contains(upper, "DEBUG") || strings.Contains(upper, "[DBG]"):
		return LevelDebug
	case strings.Contains(upper, "INFO") || strings.Contains(upper, "[INF]"):
		return LevelInfo
	case stream == "stderr":
		return LevelError
	default:
		return LevelUnknown
	}
}
