// Package activitylog records application activity and native Laravel model events.
package activitylog

import (
	"bytes"
	"context"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

// Attributes holds JSON-compatible values and maps directly to a native JSON column.
// Decoded numbers are json.Number so large integer identifiers do not lose precision.
// Empty attributes are stored as [], and a JSON list is read with its indexes as keys,
// as the PHP package's collection casts write and read them.
type Attributes map[string]any

func (a Attributes) Value() (driver.Value, error) {
	if len(a) == 0 {
		return "[]", nil
	}
	data, err := json.Marshal(a)
	return string(data), err
}

func (a *Attributes) Scan(src any) error {
	var data []byte
	switch value := src.(type) {
	case string:
		data = []byte(value)
	case []byte:
		data = value
	case nil:
		*a = nil
		return nil
	default:
		return fmt.Errorf("activitylog: cannot scan JSON from %T", src)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if trimmed := bytes.TrimSpace(data); len(trimmed) == 0 || trimmed[0] != '[' {
		return decoder.Decode(a)
	}
	var list []any
	if err := decoder.Decode(&list); err != nil {
		return err
	}
	*a = make(Attributes, len(list))
	for i, value := range list {
		(*a)[strconv.Itoa(i)] = value
	}
	return nil
}

const (
	Created  = "created"
	Updated  = "updated"
	Deleted  = "deleted"
	Restored = "restored"
)

// Reference identifies a polymorphic model. IDs are text to preserve UUIDs and leading zeros.
type Reference struct {
	Type       string     `json:"type"`
	ID         string     `json:"id"`
	Attributes Attributes `json:"-"`
}

// Record is implemented by Activity and application-defined activity models.
type Record interface{ ActivityData() *Activity }

// Activity is the default native model. Application-specific columns belong in Extra.
type Activity struct {
	ID               int64      `json:"id"`
	LogName          string     `json:"log_name"`
	Description      string     `json:"description"`
	SubjectType      *string    `json:"subject_type"`
	SubjectID        *string    `json:"subject_id"`
	CauserType       *string    `json:"causer_type"`
	CauserID         *string    `json:"causer_id"`
	Event            string     `json:"event"`
	AttributeChanges Attributes `json:"attribute_changes"`
	Properties       Attributes `json:"properties"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
	Extra            Attributes `json:"-" db:"-"`
}

func (Activity) TableName() string          { return "activity_log" }
func (a *Activity) ActivityData() *Activity { return a }

// Property returns a dot-separated property, or fallback if it is missing.
func (a *Activity) Property(path string, fallback any) any {
	if value, ok := getPath(a.Properties, path); ok {
		return value
	}
	return fallback
}

// Filter combines log, subject, causer and event constraints with AND.
type Filter struct {
	Logs    []string
	Subject *Reference
	Causer  *Reference
	Event   *string
	Limit   int
}

// Apply adds constraints to a native query, including both polymorphic identity columns.
func (f Filter) Apply(q *db.Query) *db.Query {
	if len(f.Logs) > 0 {
		q = q.WhereIn("log_name", f.Logs)
	}
	if f.Subject != nil {
		q = q.WhereEq("subject_type", f.Subject.Type).WhereEq("subject_id", f.Subject.ID)
	}
	if f.Causer != nil {
		q = q.WhereEq("causer_type", f.Causer.Type).WhereEq("causer_id", f.Causer.ID)
	}
	if f.Event != nil {
		q = q.WhereEq("event", *f.Event)
	}
	if f.Limit > 0 {
		q = q.Limit(f.Limit)
	}
	return q.OrderBy("id")
}

// Store replaces the activity model across saving, retrieval, buffering and cleanup.
// Save must use the supplied context so buffered writes participate in its transaction.
type Store interface {
	Save(context.Context, *Activity) (Record, error)
	Query(context.Context, Filter) ([]Record, error)
	Clean(context.Context, time.Time, *string) (int64, error)
}

// BatchStore optionally inserts buffered records in bulk, within Flush's transaction.
type BatchStore interface {
	SaveBatch(context.Context, []*Activity) error
}

// SQLStore persists the standard columns and custom Extra columns using Laravel's query builder.
// A custom native model may instead implement Store using model.Create and model.Query.
type SQLStore struct{ Table string }

func (s SQLStore) table() string {
	if s.Table == "" {
		return "activity_log"
	}
	return s.Table
}

func (s SQLStore) Save(ctx context.Context, a *Activity) (Record, error) {
	return save(ctx, s.table(), a, (*Activity).values)
}

func save(ctx context.Context, table string, a *Activity, values func(*Activity) (db.Values, error)) (Record, error) {
	v, err := values(a)
	if err != nil {
		return nil, err
	}
	id, err := db.Table(table).InsertGetID(ctx, v)
	if err != nil {
		return nil, err
	}
	a.ID = id
	return a, nil
}

func (a *Activity) values() (db.Values, error) {
	v := db.Values{"log_name": a.LogName, "description": a.Description, "subject_type": a.SubjectType,
		"subject_id": a.SubjectID, "causer_type": a.CauserType, "causer_id": a.CauserID, "event": a.Event,
		"attribute_changes": a.AttributeChanges, "properties": a.Properties, "created_at": a.CreatedAt, "updated_at": a.UpdatedAt}
	for key, value := range a.Extra {
		if _, exists := v[key]; exists || key == "id" {
			return nil, fmt.Errorf("activitylog: reserved extra column %q", key)
		}
		v[key] = value
	}
	return v, nil
}

func (s SQLStore) SaveBatch(ctx context.Context, activities []*Activity) error {
	return saveBatch(ctx, s.table(), activities, (*Activity).values)
}

func saveBatch(ctx context.Context, table string, activities []*Activity, toValues func(*Activity) (db.Values, error)) error {
	var rows []db.Values
	var previous []string
	for _, a := range activities {
		values, err := toValues(a)
		if err != nil {
			return err
		}
		keys := make([]string, 0, len(values))
		for key := range values {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		// Bound query size and keep consecutive records with the same columns together.
		if len(rows) > 0 && (!slices.Equal(keys, previous) || len(rows)*len(keys) > 500) {
			if err := db.Table(table).Insert(ctx, rows...); err != nil {
				return err
			}
			rows = nil
		}
		rows = append(rows, values)
		previous = keys
	}
	if len(rows) == 0 {
		return nil
	}
	return db.Table(table).Insert(ctx, rows...)
}

func (s SQLStore) Query(ctx context.Context, filter Filter) ([]Record, error) {
	var activities []Activity
	if err := filter.Apply(db.Table(s.table())).GetInto(ctx, &activities); err != nil {
		return nil, err
	}
	result := make([]Record, len(activities))
	for i := range activities {
		result[i] = &activities[i]
	}
	return result, nil
}

func (s SQLStore) Clean(ctx context.Context, cutoff time.Time, log *string) (int64, error) {
	return clean(ctx, s.table(), cutoff, log)
}

func clean(ctx context.Context, table string, cutoff time.Time, log *string) (int64, error) {
	q := db.Table(table).WhereLt("created_at", cutoff)
	if log != nil {
		q = q.WhereEq("log_name", *log)
	}
	return q.Delete(ctx)
}

// Migrations creates the default schema. Custom destinations own their migrations.
func Migrations() []db.Migration {
	return []db.Migration{{Name: "2026_12_02_000001_create_activity_log", Run: func(ctx context.Context) error {
		return schema.Create(ctx, "activity_log", func(t *schema.Blueprint) {
			t.ID()
			t.String("log_name").Index()
			t.Text("description")
			t.String("subject_type").Nullable()
			t.String("subject_id").Nullable()
			t.String("causer_type").Nullable()
			t.String("causer_id").Nullable()
			t.String("event")
			t.JSON("attribute_changes")
			t.JSON("properties")
			t.Timestamps()
			t.Index("subject_type", "subject_id")
			t.Index("causer_type", "causer_id")
			t.Index("created_at")
		})
	}}}
}

func getPath(values Attributes, path string) (any, bool) {
	if v, ok := values[path]; ok {
		return v, true
	}
	var value any = values
	for _, key := range strings.Split(path, ".") {
		var m map[string]any
		switch v := value.(type) {
		case Attributes:
			m = v
		case map[string]any:
			m = v
		default:
			return nil, false
		}
		var ok bool
		value, ok = m[key]
		if !ok {
			return nil, false
		}
	}
	return value, true
}
