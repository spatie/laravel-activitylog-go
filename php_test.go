package activitylog_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"

	al "github.com/spatie/laravel-activitylog-go"
	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/laraveltest"
)

// phpApp opens a Go application on a SQLite file whose activity_log table was created by the PHP package.
func phpApp(t *testing.T, path string) context.Context {
	t.Helper()
	client := laraveltest.New(t, laravel.Options{Drivers: []db.Driver{sqlite.Driver}, Packages: []laravel.Package{al.New(func(c *al.Config) { c.SkipMigrations = true })}},
		laraveltest.Env(map[string]string{"DATABASE_URL": "sqlite://" + filepath.ToSlash(path)}))
	return client.Context()
}

// phpFixture loads rows the PHP package wrote, as testdata/php/activitylog.php fixture printed them, into a PHP-shaped table.
func phpFixture(t *testing.T) context.Context {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "php", "activity_log.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Schema string
		Rows   []map[string]any
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&fixture); err != nil {
		t.Fatal(err)
	}
	ctx := phpApp(t, filepath.Join(t.TempDir(), "php.sqlite"))
	if _, err := db.From(ctx).Exec(ctx, fixture.Schema); err != nil {
		t.Fatal(err)
	}
	for _, row := range fixture.Rows {
		values := db.Values{}
		for column, value := range row {
			if number, ok := value.(json.Number); ok {
				value, err = strconv.ParseInt(number.String(), 10, 64)
				if err != nil {
					t.Fatal(err)
				}
			}
			values[column] = value
		}
		if err := db.Table("activity_log").Insert(ctx, values); err != nil {
			t.Fatal(err)
		}
	}
	return ctx
}

// php runs testdata/php/activitylog.php against a SQLite file. It skips unless
// composer install has been run in testdata/php, or fails when ACTIVITYLOG_PHP is "required".
func php(t *testing.T, path, mode string) []byte {
	t.Helper()
	dir := filepath.Join("testdata", "php")
	if _, err := os.Stat(filepath.Join(dir, "vendor", "autoload.php")); err != nil {
		if os.Getenv("ACTIVITYLOG_PHP") == "required" {
			t.Fatal("run composer install in testdata/php")
		}
		t.Skip("run composer install in testdata/php to test against the PHP package")
	}
	command := exec.CommandContext(t.Context(), "php", "activitylog.php", path, mode)
	command.Dir = dir
	var stderr bytes.Buffer
	command.Stderr = &stderr
	out, err := command.Output()
	if err != nil {
		t.Fatalf("php %s: %v\n%s", mode, err, stderr.String())
	}
	return out
}

// phpDatabase returns a SQLite file migrated and written by the PHP package.
func phpDatabase(t *testing.T) string {
	t.Helper()
	path, err := filepath.Abs(filepath.Join(t.TempDir(), "php.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	php(t, path, "migrate")
	php(t, path, "write")
	return path
}

type phpActivity struct {
	ID                  int64   `json:"id"`
	LogName             *string `json:"log_name"`
	Description         string  `json:"description"`
	Event               *string `json:"event"`
	SubjectType         *string `json:"subject_type"`
	SubjectID           *int64  `json:"subject_id"`
	CauserType          *string `json:"causer_type"`
	CauserID            *int64  `json:"causer_id"`
	Causer              *int64  `json:"causer"`
	Properties          any     `json:"properties"`
	AttributeChanges    any     `json:"attribute_changes"`
	RawProperties       *string `json:"raw_properties"`
	RawAttributeChanges *string `json:"raw_attribute_changes"`
}

// phpRead returns every activity as the PHP package's Activity model reads it.
func phpRead(t *testing.T, path string) map[int64]phpActivity {
	t.Helper()
	var rows []phpActivity
	if err := json.Unmarshal(php(t, path, "read"), &rows); err != nil {
		t.Fatal(err)
	}
	result := map[int64]phpActivity{}
	for _, row := range rows {
		result[row.ID] = row
	}
	return result
}
