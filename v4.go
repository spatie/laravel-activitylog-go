package activitylog

import (
	"context"
	"time"

	"go.laravel.com/db"
)

// V4Store saves and reads activities in the table of version 4 of the PHP package,
// for applications that share that table with a PHP app. Version 4 has no
// attribute_changes column: model changes live under the attributes and old keys
// of properties, and activities of a LogBatch share a batch_uuid. V4Store merges
// AttributeChanges into properties when saving and splits them out when reading.
// It reads batch_uuid into Extra and saves Extra["batch_uuid"] like any extra column.
type V4Store struct{ Table string }

func (s V4Store) table() string { return SQLStore(s).table() }

func (s V4Store) Save(ctx context.Context, a *Activity) (Record, error) {
	return save(ctx, s.table(), a, (*Activity).v4Values)
}

func (s V4Store) SaveBatch(ctx context.Context, activities []*Activity) error {
	return saveBatch(ctx, s.table(), activities, (*Activity).v4Values)
}

func (s V4Store) Clean(ctx context.Context, cutoff time.Time, log *string) (int64, error) {
	return clean(ctx, s.table(), cutoff, log)
}

type v4Activity struct {
	ID          int64
	LogName     *string
	Description string
	SubjectType *string
	SubjectID   *string
	CauserType  *string
	CauserID    *string
	Event       *string
	Properties  Attributes
	BatchUUID   *string
	CreatedAt   *time.Time
	UpdatedAt   *time.Time
}

func (s V4Store) Query(ctx context.Context, filter Filter) ([]Record, error) {
	var rows []v4Activity
	if err := filter.Apply(db.Table(s.table())).GetInto(ctx, &rows); err != nil {
		return nil, err
	}
	result := make([]Record, len(rows))
	for i, row := range rows {
		a := &Activity{ID: row.ID, Description: row.Description, SubjectType: row.SubjectType, SubjectID: row.SubjectID,
			CauserType: row.CauserType, CauserID: row.CauserID, Properties: Attributes{}, AttributeChanges: Attributes{}, Extra: Attributes{}}
		if row.LogName != nil {
			a.LogName = *row.LogName
		}
		if row.Event != nil {
			a.Event = *row.Event
		}
		if row.CreatedAt != nil {
			a.CreatedAt = *row.CreatedAt
		}
		if row.UpdatedAt != nil {
			a.UpdatedAt = *row.UpdatedAt
		}
		for key, value := range row.Properties {
			if key == "attributes" || key == "old" {
				a.AttributeChanges[key] = value
			} else {
				a.Properties[key] = value
			}
		}
		if row.BatchUUID != nil {
			a.Extra["batch_uuid"] = *row.BatchUUID
		}
		result[i] = a
	}
	return result, nil
}

func (a *Activity) v4Values() (db.Values, error) {
	values, err := a.values()
	if err != nil {
		return nil, err
	}
	properties := Attributes{}
	for key, value := range a.Properties {
		properties[key] = value
	}
	for key, value := range a.AttributeChanges {
		properties[key] = value
	}
	delete(values, "attribute_changes")
	values["properties"] = properties
	return values, nil
}
