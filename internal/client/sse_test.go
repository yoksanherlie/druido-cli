package client

import (
	"reflect"
	"testing"
)

func TestSSEParserBasicAndComments(t *testing.T) {
	p := newSSEParser()
	got := p.push([]byte(
		": keepalive\n" +
			"event: stdout\ndata: {\"data\":\"hello\\n\"}\n\n" +
			"event: exit\ndata: {\"exit_code\":0,\"duration_ms\":12.5}\n\n",
	))
	want := []sseEvent{
		{event: "stdout", data: `{"data":"hello\n"}`},
		{event: "exit", data: `{"exit_code":0,"duration_ms":12.5}`},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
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
	p := newSSEParser()
	var got []sseEvent
	for i := range raw {
		got = append(got, p.push(raw[i:i+1])...)
	}

	want := []sseEvent{
		{event: "stdout", data: `{"data":"héllo 👋"}`},
		{event: "message", data: "line1\nline2"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestSSEParserDiscardsUnterminatedTrailingEvent(t *testing.T) {
	p := newSSEParser()
	if evs := p.push([]byte("event: stdout\ndata: {\"data\":\"partial\"}\n")); len(evs) != 0 {
		t.Fatalf("expected 0 events, got %+v", evs)
	}
}
