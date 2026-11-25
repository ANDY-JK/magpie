package gateway

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
)

// readSSE walks a server-sent event stream, calling fn with each event's
// name and data. Data lines of one event are joined with newlines.
func readSSE(r io.Reader, fn func(event, data string) error) error {
	return readSSEAlive(r, fn, nil)
}

// readSSEAlive is readSSE that also calls alive, when not nil, after each
// event and each comment: every sign that the stream is alive, a
// keepalive (": keepalive") as much as an answer.
//
// A vendor that packs two events' JSON onto lines with no blank line
// between them — one event's data lines, by the protocol's reading — has
// fn called once per object: a client parsing a whole event's data as one
// JSON fails on the second object ("Unexpected non-whitespace character
// after JSON", ZCode on a group), and a translated reply lost both.
func readSSEAlive(r io.Reader, fn func(event, data string) error, alive func()) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), 32<<20)
	var event string
	var data []string
	flush := func() error {
		if len(data) == 0 {
			event = ""
			return nil
		}
		joined := strings.Join(data, "\n")
		ev := event
		event, data = "", nil
		var err error
		for _, d := range splitJSONData(joined) {
			if err = fn(ev, d); err != nil {
				return err
			}
			if alive != nil {
				alive()
			}
		}
		return nil
	}
	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == "":
			if err := flush(); err != nil {
				return err
			}
		case strings.HasPrefix(line, ":"):
			if alive != nil {
				alive()
			}
		case strings.HasPrefix(line, "event:"):
			event = strings.TrimSpace(line[6:])
		case strings.HasPrefix(line, "data:"):
			data = append(data, strings.TrimPrefix(line[5:], " "))
		}
	}
	if err := flush(); err != nil {
		return err
	}
	return sc.Err()
}

// splitJSONData is data as the objects it holds: one, when it is a single
// JSON value or no JSON at all, and each of several when a vendor packed
// whole objects onto one event's lines with no blank line between them.
// Only objects ({…}) are split; a value that isn't JSON, or one whose
// braces don't close, goes on as it came.
func splitJSONData(data string) []string {
	trimmed := strings.TrimSpace(data)
	if trimmed == "" || strings.IndexByte(trimmed, '{') != 0 {
		return []string{data}
	}
	var out []string
	depth, inStr, esc := 0, false, false
	start := -1
	for i := 0; i < len(trimmed); i++ {
		c := trimmed[i]
		if depth == 0 && start < 0 && !isJSONSpace(c) && c != '{' {
			// something after an object, and not another: not two replies
			return []string{data}
		}
		switch {
		case inStr:
			switch {
			case esc:
				esc = false
			case c == '\\':
				esc = true
			case c == '"':
				inStr = false
			}
		case c == '"':
			inStr = true
		case c == '{':
			if start < 0 {
				start = i
			}
			depth++
		case c == '}':
			depth--
			if depth == 0 {
				out = append(out, trimmed[start:i+1])
				start = -1
				for i+1 < len(trimmed) && isJSONSpace(trimmed[i+1]) {
					i++
				}
			}
		}
	}
	if start >= 0 || len(out) == 0 {
		return []string{data}
	}
	return out
}

// gluedLines puts a blank line between two events a vendor packed onto
// consecutive data lines with nothing between them: by the protocol they
// are one event's data lines, and a client reading the event's data as one
// JSON fails on the second object. A reply relayed as it came goes through
// it, so the client sees the two events the vendor meant.
type gluedLines struct{ prev bool }

func (g *gluedLines) write(b []byte) []byte {
	var out []byte
	for len(b) > 0 {
		i := bytes.IndexByte(b, '\n')
		var line []byte
		if i < 0 {
			line, b = b, nil
		} else {
			line, b = b[:i+1], b[i+1:]
		}
		trimmed := bytes.TrimRight(line, "\r\n")
		data, isData := bytes.CutPrefix(bytes.TrimLeft(trimmed, " \t"), []byte("data:"))
		whole := isData && json.Valid(bytes.TrimSpace(data))
		if whole && g.prev {
			out = append(out, '\n')
		}
		out = append(out, line...)
		g.prev = whole && len(bytes.TrimSpace(trimmed)) > 0
	}
	return out
}

// sseWriter writes events to a client and flushes each one.
type sseWriter struct {
	w     http.ResponseWriter
	f     http.Flusher
	begun bool
	wrote time.Time // when the client was last written to
}

func newSSEWriter(w http.ResponseWriter) *sseWriter {
	f, _ := w.(http.Flusher)
	return &sseWriter{w: w, f: f}
}

func (s *sseWriter) begin() {
	if s.begun {
		return
	}
	s.begun = true
	h := s.w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	if h.Get("Connection") == "" { // a handed-off gateway's close stays (closesWhenHandedOff)
		h.Set("Connection", "keep-alive")
	}
	h.Set("X-Accel-Buffering", "no")
	s.w.WriteHeader(http.StatusOK)
	s.flush()
	s.wrote = time.Now()
}

func (s *sseWriter) flush() {
	if s.f != nil {
		s.f.Flush()
	}
}

// quiet is how long the client has had nothing from s; a stream not yet
// begun has been quiet for ever.
func (s *sseWriter) quiet() time.Duration {
	if !s.begun {
		return 1<<63 - 1
	}
	return time.Since(s.wrote)
}

// comment writes an SSE comment, which every event stream reader skips:
// no event, only the news that the stream is alive. No blank line after
// it: openai-go v2 (Crush) reads a blank line as an event even with no
// data, and fails on it ("unexpected end of JSON input").
func (s *sseWriter) comment(text string) {
	s.begin()
	io.WriteString(s.w, ": "+text+"\n")
	s.flush()
	s.wrote = time.Now()
}

// event writes one event; a JSON-marshallable value or a raw string.
func (s *sseWriter) event(name string, v any) {
	s.begin()
	var b bytes.Buffer
	if name != "" {
		b.WriteString("event: ")
		b.WriteString(name)
		b.WriteByte('\n')
	}
	b.WriteString("data: ")
	switch x := v.(type) {
	case string:
		b.WriteString(x)
	case []byte:
		b.Write(x)
	case json.RawMessage:
		b.Write(x)
	default:
		j, _ := json.Marshal(x)
		b.Write(j)
	}
	b.WriteString("\n\n")
	s.w.Write(b.Bytes())
	s.flush()
	s.wrote = time.Now()
}
