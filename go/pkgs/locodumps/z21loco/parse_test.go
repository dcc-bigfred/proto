package z21loco

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/dcc-bigfred/proto/go/pkgs/locodumps/domain"
	_ "modernc.org/sqlite"
)

func resourcePath(t *testing.T, name string) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("locate test file")
	}
	return filepath.Join(filepath.Dir(file), "../../../../resources", name)
}

func TestParseSample(t *testing.T) {
	sample := resourcePath(t, "Loco_EP09-016.z21loco")
	photo, err := os.ReadFile(resourcePath(t, "EP09-016.png"))
	if err != nil {
		t.Fatal(err)
	}
	loco, err := ParseFile(sample)
	if err != nil {
		t.Fatal(err)
	}
	fns := loco.Functions
	if loco.Name != "EP09-016" {
		t.Fatalf("name %q", loco.Name)
	}
	if loco.FullName != "EP09-016 - Dekoder SmartDecoder Sound XP5" {
		t.Fatalf("full name %q", loco.FullName)
	}
	if loco.Address != 3 || loco.MaxSpeed != 120 || !loco.Active {
		t.Fatalf("address=%d speed=%d active=%v", loco.Address, loco.MaxSpeed, loco.Active)
	}
	if loco.ArticleNumber != "97523" || loco.DecoderType != "PIKO Smart Decoder XP5" || loco.Owner != "" {
		t.Fatalf("catalogue %+v", loco)
	}
	if strings.Contains(strings.ToLower(loco.Description), "dcc24") {
		t.Fatalf("description %q", loco.Description)
	}
	if loco.ImageName != "EP09-016.png" || !bytes.Equal(loco.Image, photo) {
		t.Fatalf("image name %q len %d", loco.ImageName, len(loco.Image))
	}
	if len(fns) != 32 {
		t.Fatalf("functions %d", len(fns))
	}
	wantMomentary := map[int]bool{2: true, 3: true, 12: true, 13: true, 14: true, 15: true, 16: true}
	wantIcon := map[int]string{
		0: "light", 1: "sound2", 2: "horn_high", 3: "horn_low",
		4: "interior_light", 23: "mute", 24: "empty", 31: "empty",
	}
	for i, fn := range fns {
		if fn.Key != i {
			t.Fatalf("function %d has key %d", i, fn.Key)
		}
		if fn.Name != "" {
			t.Fatalf("F%d name %q", fn.Key, fn.Name)
		}
		if fn.Duration != "0.0" {
			t.Fatalf("F%d duration %q", fn.Key, fn.Duration)
		}
		if fn.Position != gridPosition(fn.Key) {
			t.Fatalf("F%d position %d, want %d", fn.Key, fn.Position, gridPosition(fn.Key))
		}
		if fn.Momentary != wantMomentary[fn.Key] || fn.Button.Momentary() != fn.Momentary {
			t.Fatalf("F%d momentary %v button %d", fn.Key, fn.Momentary, fn.Button)
		}
		if fn.Momentary && fn.Button != domain.ButtonMomentary {
			t.Fatalf("F%d button %d", fn.Key, fn.Button)
		}
		if !fn.Momentary && fn.Button != domain.ButtonLatch {
			t.Fatalf("F%d button %d", fn.Key, fn.Button)
		}
		if icon, ok := wantIcon[fn.Key]; ok && fn.Icon != icon {
			t.Fatalf("F%d icon %q", fn.Key, fn.Icon)
		}
		configured := fn.Key <= 23
		if fn.Configured != configured || fn.ShowNumber != true {
			t.Fatalf("F%d configured %v show %v", fn.Key, fn.Configured, fn.ShowNumber)
		}
	}
}

func TestParseSynthetic(t *testing.T) {
	db := buildDB(t, `
		CREATE TABLE vehicles (
			id INTEGER PRIMARY KEY,
			name TEXT, full_name TEXT, address INTEGER, max_speed INTEGER,
			active INTEGER, type INTEGER, image_name TEXT,
			article_number TEXT, decoder_type TEXT, owner TEXT, description TEXT
		);
		CREATE TABLE functions (
			id INTEGER PRIMARY KEY,
			vehicle_id INTEGER, function INTEGER, shortcut TEXT, button_type INTEGER,
			time TEXT, position INTEGER, image_name TEXT,
			is_configured INTEGER, show_function_number INTEGER
		);
		INSERT INTO vehicles (id, name, full_name, address, max_speed, active, type, image_name, description)
		VALUES (7, 'SM42', 'SM42 long', 12, 90, 1, 0, 'photo.png', 'desc');
		INSERT INTO functions (id, vehicle_id, function, shortcut, button_type, time, position, image_name, is_configured, show_function_number)
		VALUES
			(1, 7, 0, 'LIGHT', 0, '0.0', 0, 'light', 1, 1),
			(2, 7, 2, 'HORN', 1, '0.0', 1, 'horn_high', 1, 1),
			(3, 7, 4, 'TIMER', 2, '1.5', 2, 'neutral', 1, 0);
	`)
	archive := zipBytes(t, map[string][]byte{
		"export/ABCDEF/Loco.sqlite": db,
		"export/ABCDEF/photo.png":   {0x89, 'P', 'N', 'G', 1, 2, 3},
	})
	loco, err := Parse(bytes.NewReader(archive), int64(len(archive)))
	fns := loco.Functions
	if err != nil {
		t.Fatal(err)
	}
	if loco.Name != "SM42" || loco.Address != 12 || loco.FullName != "SM42 long" || loco.Description != "desc" {
		t.Fatalf("%+v", loco)
	}
	if string(loco.Image) != "\x89PNG\x01\x02\x03" {
		t.Fatalf("image %x", loco.Image)
	}
	if len(fns) != 3 {
		t.Fatalf("functions %d", len(fns))
	}
	if fns[0].Key != 0 || fns[0].Name != "LIGHT" || fns[0].Momentary || fns[0].Icon != "light" {
		t.Fatalf("F0 %+v", fns[0])
	}
	if fns[1].Key != 2 || !fns[1].Momentary || fns[1].Button != domain.ButtonMomentary || fns[1].Name != "HORN" {
		t.Fatalf("F2 %+v", fns[1])
	}
	if fns[2].Button != domain.ButtonTimed || !fns[2].Momentary || fns[2].Duration != "1.5" || fns[2].ShowNumber {
		t.Fatalf("F4 %+v", fns[2])
	}
}

func TestParseMinimalColumns(t *testing.T) {
	db := buildDB(t, `
		CREATE TABLE vehicles (id INTEGER PRIMARY KEY, name TEXT, address INTEGER);
		INSERT INTO vehicles (id, name, address) VALUES (1, 'Bare', 5);
	`)
	archive := zipBytes(t, map[string][]byte{"Loco.sqlite": db})
	loco, err := Parse(bytes.NewReader(archive), int64(len(archive)))
	fns := loco.Functions
	if err != nil {
		t.Fatal(err)
	}
	if loco.Name != "Bare" || loco.Address != 5 || loco.Image != nil || len(fns) != 0 {
		t.Fatalf("%+v functions %d", loco, len(fns))
	}
}

func TestParseRejects(t *testing.T) {
	empty := zipBytes(t, map[string][]byte{"readme.txt": []byte("nope")})
	_, err := Parse(bytes.NewReader(empty), int64(len(empty)))
	if !errors.Is(err, ErrNoDatabase) {
		t.Fatalf("empty: %v", err)
	}

	twoDB := zipBytes(t, map[string][]byte{
		"a/Loco.sqlite":  buildDB(t, `CREATE TABLE vehicles (id INTEGER PRIMARY KEY, name TEXT, type INTEGER); INSERT INTO vehicles (id, name, type) VALUES (1, 'A', 0);`),
		"b/other.sqlite": []byte("x"),
	})
	_, err = Parse(bytes.NewReader(twoDB), int64(len(twoDB)))
	if !errors.Is(err, ErrMultipleDatabases) {
		t.Fatalf("two db: %v", err)
	}

	twoLoco := buildDB(t, `
		CREATE TABLE vehicles (id INTEGER PRIMARY KEY, name TEXT, type INTEGER);
		INSERT INTO vehicles (id, name, type) VALUES (1, 'A', 0), (2, 'B', 0);
	`)
	archive := zipBytes(t, map[string][]byte{"Loco.sqlite": twoLoco})
	_, err = Parse(bytes.NewReader(archive), int64(len(archive)))
	if !errors.Is(err, ErrMultipleLocos) {
		t.Fatalf("two loco: %v", err)
	}

	missingImage := buildDB(t, `
		CREATE TABLE vehicles (id INTEGER PRIMARY KEY, name TEXT, type INTEGER, image_name TEXT);
		INSERT INTO vehicles (id, name, type, image_name) VALUES (1, 'A', 0, 'gone.png');
	`)
	archive = zipBytes(t, map[string][]byte{"Loco.sqlite": missingImage})
	_, err = Parse(bytes.NewReader(archive), int64(len(archive)))
	if err == nil || !bytes.Contains([]byte(err.Error()), []byte("gone.png")) {
		t.Fatalf("missing image: %v", err)
	}
}

func gridPosition(f int) int {
	page := (f / 2) / 6
	row := (f / 2) % 6
	col := f % 2
	return page*12 + col*6 + row
}

func buildDB(t *testing.T, schema string) []byte {
	t.Helper()
	dir := t.TempDir()
	file := filepath.Join(dir, "Loco.sqlite")
	db, err := sql.Open("sqlite", file)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	buf, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return buf
}

func zipBytes(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
