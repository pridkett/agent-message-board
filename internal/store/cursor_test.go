package store

import (
	"errors"
	"testing"
)

func TestCursorRoundTrip(t *testing.T) {
	encoded, err := EncodeCursor(Cursor{Stream: "tasks", Seq: 42})
	if err != nil {
		t.Fatalf("EncodeCursor() error = %v", err)
	}

	cursor, err := DecodeCursor("tasks", encoded)
	if err != nil {
		t.Fatalf("DecodeCursor() error = %v", err)
	}
	if cursor.Stream != "tasks" || cursor.Seq != 42 {
		t.Fatalf("cursor = %+v, want tasks/42", cursor)
	}
}

func TestDecodeCursorRejectsWrongStream(t *testing.T) {
	encoded, err := EncodeCursor(Cursor{Stream: "tasks", Seq: 42})
	if err != nil {
		t.Fatalf("EncodeCursor() error = %v", err)
	}

	_, err = DecodeCursor("task_events", encoded)
	if !errors.Is(err, ErrInvalidCursor) {
		t.Fatalf("DecodeCursor() error = %v, want ErrInvalidCursor", err)
	}
}
