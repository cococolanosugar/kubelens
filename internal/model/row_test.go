package model

import (
	"testing"
	"time"
)

// A row keeps its cells in the order its schema names them, and the parts every
// row has are fields rather than cells: this is what makes ten thousand rows
// cost ten thousand short strings rather than ten thousand maps (DESIGN §10.1).
func TestACellsTextComesFromTheSchemaOrder(t *testing.T) {
	created := time.Now()
	schema := NewSchema(KeyAge, KeyReady, KeyNode)
	row := NewRow(schema, "zadig", "api-1", "Running", created, "5m", "2/2", "worker-1")

	for key, want := range map[string]string{
		KeyName:      "api-1",
		KeyNamespace: "zadig",
		KeyStatus:    "Running",
		KeyAge:       "5m",
		KeyReady:     "2/2",
		KeyNode:      "worker-1",
	} {
		if got := row.Value(key); got != want {
			t.Errorf("Value(%q) = %q, want %q", key, got, want)
		}
	}
	if got := row.Value(KeyRestarts); got != "" {
		t.Errorf("Value(%q) = %q, want the empty cell a schema without it has", KeyRestarts, got)
	}
}

// The parts every kind's row carries answer even when the schema does not name
// them, which is how a table sorts by name or filters by namespace.
func TestTheSharedPartsAreFieldsNotCells(t *testing.T) {
	row := NewRow(NewSchema(KeyAge), "team-01", "web", "Available", time.Now(), "3h")
	if got := row.Value(KeyName); got != "web" {
		t.Errorf("Value(KeyName) = %q, want web", got)
	}
	if got := row.Value(KeyNamespace); got != "team-01" {
		t.Errorf("Value(KeyNamespace) = %q, want team-01", got)
	}
	if got := row.Value(KeyStatus); got != "Available" {
		t.Errorf("Value(KeyStatus) = %q, want Available", got)
	}
}

// A zero row answers every key with nothing rather than panicking: a builder
// that fails to type an object returns one.
func TestAZeroRowHasNoCells(t *testing.T) {
	var row Row
	for _, key := range []string{KeyName, KeyAge, KeyReason} {
		if got := row.Value(key); got != "" {
			t.Errorf("Value(%q) of a zero row = %q, want empty", key, got)
		}
	}
}

// NewRowOf keeps every named value, the way a test builds a row: the schema it
// makes per call is the only reason production builders use NewRow instead.
func TestNewRowOfKeepsEveryValue(t *testing.T) {
	values := map[string]string{
		KeyAge:          "1h",
		KeyReady:        "3/3",
		KeyReason:       "Failed",
		KeyObject:       "Pod/api",
		KeyObjectKind:   "Pod",
		KeyObjectAPI:    "v1",
		KeyObjectName:   "api",
		KeyLastSchedule: "2m",
	}
	row := NewRowOf("default", "api", "Running", time.Now(), values)
	for key, want := range values {
		if got := row.Value(key); got != want {
			t.Errorf("Value(%q) = %q, want %q", key, got, want)
		}
	}
	if row.ID() != "default/api" {
		t.Errorf("ID() = %q, want default/api", row.ID())
	}
}
