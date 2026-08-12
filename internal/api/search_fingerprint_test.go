package api

import (
	"reflect"
	"testing"
	"time"

	"github.com/pridkett/agent-message-board/internal/store"
)

// notFilterFields are the SearchListOptions fields that do not change the result
// SET and therefore must not participate in the fingerprint. Limit changes page
// size only; Cursor is the position the fingerprint validates; Fingerprint is
// the output itself.
var notFilterFields = map[string]string{
	"Limit":       "page size, not a filter: the same cursor is valid across limits",
	"Cursor":      "the position being validated, not part of what it is validated against",
	"Fingerprint": "the output of this function",
}

// TestSearchFingerprintCoversEveryFilter enforces ADR 0023 I-4 structurally
// rather than by review: EVERY parameter that changes the search result set must
// be incorporated into the search cursor fingerprint.
//
// It walks SearchListOptions reflectively, so adding a filter field without
// adding it to searchFingerprint fails here. That failure mode is otherwise
// silent and severe: search paginates by bounded offset behind an opaque cursor,
// so a cursor minted under one filter set and replayed under another resumes at
// the same offset into a different result set and returns wrong-but-plausible
// results. The fingerprint check is what turns that into a clean 400
// invalid_cursor, and it only works if every filter is in it.
//
// A genuinely non-filtering field is declared in notFilterFields above, which
// makes the exemption a deliberate, reviewable act.
func TestSearchFingerprintCoversEveryFilter(t *testing.T) {
	baseline := searchFingerprint(store.SearchListOptions{})
	if baseline == "" {
		t.Fatal("baseline fingerprint is empty")
	}

	typ := reflect.TypeOf(store.SearchListOptions{})
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		if _, exempt := notFilterFields[field.Name]; exempt {
			continue
		}

		t.Run(field.Name, func(t *testing.T) {
			var opts store.SearchListOptions
			value := reflect.ValueOf(&opts).Elem().Field(i)
			value.Set(nonZeroValue(t, field.Type))

			if got := searchFingerprint(opts); got == baseline {
				t.Fatalf("filter %s does not affect the search fingerprint; ADR 0023 I-4 requires "+
					"every result-set-changing parameter to join it, or add it to notFilterFields "+
					"with a reason", field.Name)
			}
		})
	}
}

// TestSearchFingerprintStableWithoutNewFilters pins the serialization for the
// no-filter case (ADR 0023 I-5). Search cursors are opaque and long-lived, so a
// fingerprint whose bytes shift when a new filter is *absent* invalidates every
// cursor already in the wild. Every filter added to the payload must therefore
// carry omitempty; this value must not change when one does.
func TestSearchFingerprintStableWithoutNewFilters(t *testing.T) {
	// The fingerprint of {"q":"pooling","types":[]} — an unfiltered search.
	const pinned = "6cfbf796944a20ba"

	opts := store.SearchListOptions{Query: "pooling"}
	if got := searchFingerprint(opts); got != pinned {
		t.Fatalf("fingerprint for an unfiltered search changed\n got: %s\nwant: %s\n"+
			"Every cursor issued before that change stops resolving (ADR 0023 I-5). A new filter "+
			"must be omitempty so it serializes to nothing when absent.", got, pinned)
	}
}

// TestSearchFingerprintUnansweredDistinguishes is the concrete case ADR 0023's
// acceptance criteria name: two cursors minted under different `unanswered`
// values must not interchange.
func TestSearchFingerprintUnansweredDistinguishes(t *testing.T) {
	answered := searchFingerprint(store.SearchListOptions{Query: "pooling"})
	unanswered := searchFingerprint(store.SearchListOptions{Query: "pooling", Unanswered: true})
	if answered == unanswered {
		t.Fatal("unanswered=true produces the same fingerprint as its absence")
	}
}

// nonZeroValue builds a distinguishable non-zero value for a filter field, so
// the test needs no per-field table and a new filter of an existing type is
// covered automatically.
func nonZeroValue(t *testing.T, typ reflect.Type) reflect.Value {
	t.Helper()

	if typ == reflect.TypeOf(time.Time{}) {
		return reflect.ValueOf(time.Date(2026, 8, 11, 12, 0, 0, 0, time.UTC))
	}

	switch typ.Kind() {
	case reflect.Bool:
		return reflect.ValueOf(true)
	case reflect.Int:
		return reflect.ValueOf(7).Convert(typ)
	case reflect.String:
		return reflect.ValueOf("post").Convert(typ)
	case reflect.Array: // uuid.UUID
		value := reflect.New(typ).Elem()
		value.Index(0).Set(reflect.ValueOf(byte(1)).Convert(typ.Elem()))
		return value
	case reflect.Slice:
		slice := reflect.MakeSlice(typ, 1, 1)
		slice.Index(0).Set(nonZeroValue(t, typ.Elem()))
		return slice
	case reflect.Pointer:
		pointer := reflect.New(typ.Elem())
		pointer.Elem().Set(nonZeroValue(t, typ.Elem()))
		return pointer
	default:
		t.Fatalf("no non-zero value known for filter type %s; teach nonZeroValue about it", typ)
		return reflect.Value{}
	}
}
