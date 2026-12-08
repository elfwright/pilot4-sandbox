package app

import (
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// fakeRow stands in for one row of creativeColumns, in that order.
type fakeRow []any

func (r fakeRow) FieldDescriptions() []pgconn.FieldDescription { return nil }
func (r fakeRow) Values() ([]any, error)                       { return r, nil }
func (r fakeRow) RawValues() [][]byte                          { return nil }

func (r fakeRow) Scan(dest ...any) error {
	if len(dest) != len(r) {
		return fmt.Errorf("scanned %d columns, the row has %d", len(dest), len(r))
	}
	for i, v := range r {
		switch d := dest[i].(type) {
		case *string:
			*d = v.(string)
		case **string:
			*d, _ = v.(*string)
		case *time.Time:
			*d = v.(time.Time)
		case **time.Time:
			*d, _ = v.(*time.Time)
		default:
			return fmt.Errorf("column %d: cannot scan into %T", i, dest[i])
		}
	}
	return nil
}

var _ pgx.CollectableRow = fakeRow{}

func TestScanCreativeTaggedAt(t *testing.T) {
	created := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	tag := "display-banner"
	kolkata := time.FixedZone("IST", 5*60*60+30*60)
	tagged := time.Date(2030, 1, 1, 5, 32, 0, 0, kolkata)

	c, err := scanCreative(fakeRow{"id", "name", "tagged", &tag, (*string)(nil), created, &tagged})
	if err != nil {
		t.Fatal(err)
	}
	if c.TaggedAt == nil || !c.TaggedAt.Equal(tagged) || c.TaggedAt.Location() != time.UTC {
		t.Fatalf("TaggedAt = %v, want %v in UTC", c.TaggedAt, tagged.UTC())
	}

	// A NULL tagged_at: pending, failed, or tagged before tagging times were recorded.
	c, err = scanCreative(fakeRow{"id", "name", "tagged", &tag, (*string)(nil), created, (*time.Time)(nil)})
	if err != nil {
		t.Fatal(err)
	}
	if c.TaggedAt != nil {
		t.Fatalf("TaggedAt = %v, want none", *c.TaggedAt)
	}
}
