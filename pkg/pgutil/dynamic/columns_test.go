package dynamic

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

type nested struct {
	Name string `json:"name"`
}

type embedded struct {
	ID string `db:"id"`
}

type row struct {
	embedded
	Name    string    `db:"name"`
	Ignored string    `db:"-"`
	Payload *nested   `db:"payload"`
	Tagged  string    `db:"user,omitempty"`
	When    time.Time `db:"when"`
	private string    `db:"private"`
}

func TestColumns(t *testing.T) {
	// The unexported field must not reach the column list.
	_ = row{private: ""}

	assert.Equal(t, []string{
		`"id"`, `"name"`, `"payload"`, `"user"`, `"when"`,
	}, columns[row]())
}

func TestColumnsUnwrapsPointer(t *testing.T) {
	assert.Equal(t, columns[row](), columns[*row]())
}

func TestColumnsReturnsCopy(t *testing.T) {
	first := columns[row]()
	first[0] = "tampered"

	assert.NotEqual(t, "tampered", columns[row]()[0])
}

func TestColumnsRejectsNonStruct(t *testing.T) {
	assert.Panics(t, func() { columns[string]() })
}

func TestColumnsRejectsUntaggedField(t *testing.T) {
	type untagged struct {
		Name string
	}

	assert.Panics(t, func() { columns[untagged]() })
}

func TestColumnsRejectsEmptyStruct(t *testing.T) {
	type empty struct{}

	assert.Panics(t, func() { columns[empty]() })
}
