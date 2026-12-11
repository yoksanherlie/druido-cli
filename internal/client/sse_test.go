package client

import (
	"reflect"
	"testing"
)

func TestSSEParserBasicAndComments(t *testing.T) {
	p := NewSSEParser()
	got := p.Push([]byte(
		": keepalive\n" +
			"event: stdout\ndata: {\"data\":\"hello\\n\"}\n\n" +
			"event: exit\ndata: {\"exit_code\":0,\"duration_ms\":12.5}\n\n",
	))
	want := []SSEEvent{
		{Event: "stdout", Data: `{"data":"hello\n"}`},
		{Event: "exit", Data: `{"exit_code":0,"duration_ms":12.5}`},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if end := p.End(); len(end) != 0 {
		t.Fatalf("unexpected end events: %+v", end)
	}
}

func TestSSEParserSplitUTF8AndCRLF(t *testing.T) {
	raw := []byte(
		"\ufeffevent: stdout\r\n" +
			"data: {\"data\":\"héllo 👋\"}\r\n" +
			"\r\n" +
			"data: line1\r" +
			"data: line2\r\r",
	)
	p := NewSSEParser()
	var got []SSEEvent
	for i := range raw {
		got = append(got, p.Push(raw[i:i+1])...)
	}
	got = append(got, p.End()...)

	want := []SSEEvent{
		{Event: "stdout", Data: `{"data":"héllo 👋"}`},
		{Event: "message", Data: "line1\nline2"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestSSEParserDiscardsUnterminatedTrailingEvent(t *testing.T) {
	p := NewSSEParser()
	if evs := p.Push([]byte("event: stdout\ndata: {\"data\":\"partial\"}\n")); len(evs) != 0 {
		t.Fatalf("expected 0 events, got %+v", evs)
	}
	if evs := p.End(); len(evs) != 0 {
		t.Fatalf("expected 0 end events, got %+v", evs)
	}
}
