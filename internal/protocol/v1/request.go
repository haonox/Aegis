// Package v1 defines the HTTP/JSON tool call contract and authentication
// adapter. It does not authorize or execute requests.
package v1

import (
	"bytes"
	"encoding/json"
	"io"
	"unicode/utf8"

	"github.com/haonox/Aegis/internal/call"
)

const (
	Method    = "POST"
	Path      = "/v1/tools/call"
	MediaType = "application/json"
	maxDepth  = 64
)

// DecodeRequest expects a size-limited body from the transport. Only the
// two public input fields may cross into the governance layer.
func DecodeRequest(body []byte) (call.Input, error) {
	if !utf8.Valid(body) {
		return call.Input{}, call.InvalidRequest
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	value, err := readValue(dec, 0)
	if err != nil {
		return call.Input{}, call.InvalidRequest
	}
	if _, err := dec.Token(); err != io.EOF {
		return call.Input{}, call.InvalidRequest
	}
	obj, ok := value.(map[string]any)
	if !ok || len(obj) != 2 {
		return call.Input{}, call.InvalidRequest
	}
	name, _ := obj["tool"].(string)
	args, ok := obj["arguments"].(map[string]any)
	if !ok || !call.ToolName(name).Valid() {
		return call.Input{}, call.InvalidRequest
	}
	return call.Input{Tool: call.ToolName(name), Arguments: args}, nil
}

// Using tokens keeps names case-sensitive and detects duplicate keys before
// they can overwrite values, including objects nested inside arrays.
func readValue(dec *json.Decoder, depth int) (any, error) {
	token, err := dec.Token()
	if err != nil {
		return nil, err
	}
	delim, container := token.(json.Delim)
	if !container {
		return token, nil
	}
	if depth >= maxDepth {
		return nil, call.InvalidRequest
	}

	switch delim {
	case '{':
		obj := make(map[string]any)
		for dec.More() {
			key, err := dec.Token()
			if err != nil {
				return nil, err
			}
			name, ok := key.(string)
			if !ok {
				return nil, call.InvalidRequest
			}
			if _, exists := obj[name]; exists {
				return nil, call.InvalidRequest
			}
			value, err := readValue(dec, depth+1)
			if err != nil {
				return nil, err
			}
			obj[name] = value
		}
		_, err := dec.Token()
		return obj, err
	case '[':
		items := make([]any, 0)
		for dec.More() {
			value, err := readValue(dec, depth+1)
			if err != nil {
				return nil, err
			}
			items = append(items, value)
		}
		_, err := dec.Token()
		return items, err
	default:
		return nil, call.InvalidRequest
	}
}
