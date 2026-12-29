package v1

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/haonox/Aegis/internal/call"
)

const sample = `{"tool":"ticket.read","arguments":{"project":"alpha","ticket_id":"T-42"}}`

func TestTicketContract(t *testing.T) {
	input, err := DecodeRequest([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	bound, err := call.Bind("req_01", call.Principal{ID: "support"}, input)
	if err != nil {
		t.Fatal(err)
	}
	if bound.Input.Tool != "ticket.read" || bound.Input.Arguments["project"] != "alpha" || bound.Input.Arguments["ticket_id"] != "T-42" {
		t.Fatalf("unexpected ticket input %+v", bound.Input)
	}
	response, err := EncodeSuccess(call.Result{
		RequestID: bound.RequestID,
		Value:     map[string]any{"ticket_id": bound.Input.Arguments["ticket_id"], "status": "open"},
	})
	if err != nil || response.Status != 200 || string(response.Body) != `{"request_id":"req_01","result":{"status":"open","ticket_id":"T-42"}}` {
		t.Fatalf("unexpected result %s, error %v", response.Body, err)
	}
}

func TestDecodeRequest(t *testing.T) {
	got, err := DecodeRequest([]byte(`{
		"arguments":{"id":9007199254740993,"items":[{},[],true,null,"你好",{"n":1.250e-3}]},
		"tool":"ticket.read"
	}`))
	want := call.Input{
		Tool: "ticket.read",
		Arguments: map[string]any{
			"id":    json.Number("9007199254740993"),
			"items": []any{map[string]any{}, []any{}, true, nil, "你好", map[string]any{"n": json.Number("1.250e-3")}},
		},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, err %v, want %#v", got, err, want)
	}
}

func TestRejectInvalidRequest(t *testing.T) {
	for _, body := range []string{
		"", "null", "[]", "{}", "{", sample + "{}", sample + "junk",
		`{"tool":"t"}`, `{"arguments":{}}`, `{"tool":1,"arguments":{}}`,
		`{"tool":"ticket/read","arguments":{}}`, `{"Tool":"t","arguments":{}}`,
		`{"tool":"t","arguments":null}`, `{"tool":"t","arguments":[]}`,
		`{"tool":"a","tool":"b","arguments":{}}`,
		`{"tool":"a","arguments":{},"arg\u0075ments":{}}`,
		`{"tool":"a","arguments":{"x":[{"project":"a","project":"b"}]}}`,
		`{"tool":"a","arguments":{"x":[1,]}}`, `{"tool":"a","arguments":{"x":true]`,
		`{"tool":"t","arguments":{"x":"` + "\xff" + `"}}`,
	} {
		t.Run(body, func(t *testing.T) {
			assertRejected(t, body)
		})
	}
	for _, key := range []string{"principal", "request_id", "agent_id", "role", "policy", "url", "extra", "Tool"} {
		assertRejected(t, `{"tool":"ticket.read","arguments":{},"`+key+`":"spoof"}`)
	}
}

func assertRejected(t *testing.T, body string) {
	t.Helper()
	got, err := DecodeRequest([]byte(body))
	if err != call.InvalidRequest || got.Tool != "" || got.Arguments != nil {
		t.Fatalf("DecodeRequest(%q) = %+v, %v", body, got, err)
	}
}

func TestNestingLimit(t *testing.T) {
	nested := func(levels int) string {
		return `{"tool":"t","arguments":{"x":` + strings.Repeat("[", levels) + "0" + strings.Repeat("]", levels) + "}}"
	}
	if _, err := DecodeRequest([]byte(nested(62))); err != nil {
		t.Fatal(err)
	}
	assertRejected(t, nested(63))
}

func FuzzDecodeRequest(f *testing.F) {
	f.Add([]byte(sample))
	f.Add([]byte(`{"tool":"t","arguments":{}}`))
	f.Add([]byte(`{"tool":"t","arguments":{"id":1,"id":2}}`))
	f.Fuzz(func(t *testing.T, body []byte) {
		input, err := DecodeRequest(body)
		if err != nil {
			return
		}
		if !json.Valid(body) || !input.Tool.Valid() || input.Arguments == nil {
			t.Fatalf("accepted invalid input %q", body)
		}
	})
}

func BenchmarkDecodeRequest(b *testing.B) {
	body := []byte(sample)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := DecodeRequest(body); err != nil {
			b.Fatal(err)
		}
	}
}
