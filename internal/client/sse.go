package client

import (
	"strings"
	"unicode/utf8"
)

// SSEEvent is a single Server-Sent Event dispatched on a blank line.
type SSEEvent struct {
	Event string
	Data  string
}

// SSEParser is an incremental WHATWG text/event-stream parser.
// It safely decodes UTF-8 across arbitrary byte chunk boundaries, handles
// \n, \r, and \r\n (including \r\n split across chunks), strips a leading
// UTF-8 BOM, ignores comments, joins multi-line data with \n, and discards
// unterminated trailing events on EOF.
type SSEParser struct {
	pendingUTF8 []byte
	buf         strings.Builder
	sawCR       bool
	first       bool
	eventType   string
	dataLines   []string
	hasData     bool
}

func NewSSEParser() *SSEParser {
	return &SSEParser{first: true}
}

// Push feeds a byte chunk and returns any completed events.
func (p *SSEParser) Push(chunk []byte) []SSEEvent {
	if len(chunk) == 0 {
		return nil
	}
	text := p.decodeUTF8(chunk, false)
	if p.first && len(text) > 0 {
		text = strings.TrimPrefix(text, "\ufeff")
		p.first = false
	}
	return p.consume(text)
}

// End flushes any remaining incomplete UTF-8 bytes and discards an unterminated trailing event.
func (p *SSEParser) End() []SSEEvent {
	var out []SSEEvent
	if rest := p.decodeUTF8(nil, true); rest != "" {
		if p.first {
			rest = strings.TrimPrefix(rest, "\ufeff")
			p.first = false
		}
		out = p.consume(rest)
	}
	if p.buf.Len() > 0 {
		p.processLine(p.buf.String())
		p.buf.Reset()
	}
	return out
}

func (p *SSEParser) decodeUTF8(chunk []byte, final bool) string {
	var raw []byte
	if len(p.pendingUTF8) > 0 {
		raw = append(p.pendingUTF8, chunk...)
		p.pendingUTF8 = nil
	} else {
		raw = chunk
	}
	if len(raw) == 0 {
		return ""
	}

	var b strings.Builder
	i := 0
	for i < len(raw) {
		if raw[i] < utf8.RuneSelf {
			b.WriteByte(raw[i])
			i++
			continue
		}
		r, size := utf8.DecodeRune(raw[i:])
		if r == utf8.RuneError && size == 1 {
			if !final && !utf8.FullRune(raw[i:]) {
				p.pendingUTF8 = append([]byte(nil), raw[i:]...)
				break
			}
			b.WriteRune(utf8.RuneError)
			i++
			continue
		}
		b.Write(raw[i : i+size])
		i += size
	}
	return b.String()
}

func (p *SSEParser) consume(text string) []SSEEvent {
	var out []SSEEvent
	if text == "" {
		return out
	}
	start := 0
	i := 0
	if p.sawCR && text[0] == '\n' {
		start = 1
		i = 1
	}
	p.sawCR = false

	for ; i < len(text); i++ {
		c := text[i]
		if c != '\n' && c != '\r' {
			continue
		}
		p.buf.WriteString(text[start:i])
		line := p.buf.String()
		p.buf.Reset()
		if c == '\r' {
			if i+1 < len(text) {
				if text[i+1] == '\n' {
					i++
				}
			} else {
				p.sawCR = true
			}
		}
		start = i + 1
		if ev, ok := p.processLine(line); ok {
			out = append(out, ev)
		}
	}
	if start < len(text) {
		p.buf.WriteString(text[start:])
	}
	return out
}

func (p *SSEParser) processLine(line string) (SSEEvent, bool) {
	if line == "" {
		return p.dispatch()
	}
	if line[0] == ':' {
		return SSEEvent{}, false
	}
	var field, value string
	if colon := strings.IndexByte(line, ':'); colon == -1 {
		field = line
	} else {
		field = line[:colon]
		value = line[colon+1:]
		value = strings.TrimPrefix(value, " ")
	}
	switch field {
	case "event":
		p.eventType = value
	case "data":
		p.dataLines = append(p.dataLines, value)
		p.hasData = true
	}
	return SSEEvent{}, false
}

func (p *SSEParser) dispatch() (SSEEvent, bool) {
	hasData := p.hasData
	evType := p.eventType
	if evType == "" {
		evType = "message"
	}
	ev := SSEEvent{
		Event: evType,
		Data:  strings.Join(p.dataLines, "\n"),
	}
	p.eventType = ""
	p.dataLines = nil
	p.hasData = false
	return ev, hasData
}
