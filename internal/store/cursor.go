package store

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
)

// ErrInvalidCursor is returned when an opaque cursor cannot be used for the
// requested stream.
var ErrInvalidCursor = errors.New("store: invalid cursor")

// Cursor is the server-side decoded form of an opaque client cursor.
type Cursor struct {
	Stream string `json:"s"`
	Seq    int64  `json:"seq"`
	ID     string `json:"id,omitempty"`
}

type cursorPayload struct {
	Version int    `json:"v"`
	Stream  string `json:"s"`
	Seq     int64  `json:"seq"`
	ID      string `json:"id,omitempty"`
}

// EncodeCursor turns a stream/seq position into an opaque cursor.
func EncodeCursor(cursor Cursor) (string, error) {
	payload, err := json.Marshal(cursorPayload{Version: 1, Stream: cursor.Stream, Seq: cursor.Seq, ID: cursor.ID})
	if err != nil {
		return "", fmt.Errorf("store: encode cursor: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(payload), nil
}

// DecodeCursor validates and decodes an opaque cursor for stream.
func DecodeCursor(stream, value string) (Cursor, error) {
	if value == "" {
		return Cursor{Stream: stream}, nil
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return Cursor{}, ErrInvalidCursor
	}
	var payload cursorPayload
	if err := json.Unmarshal(payloadBytes, &payload); err != nil {
		return Cursor{}, ErrInvalidCursor
	}
	if payload.Version != 1 || payload.Stream != stream || payload.Seq < 0 {
		return Cursor{}, ErrInvalidCursor
	}
	return Cursor{Stream: payload.Stream, Seq: payload.Seq, ID: payload.ID}, nil
}
