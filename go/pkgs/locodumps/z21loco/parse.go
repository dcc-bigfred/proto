// Package z21loco reads Roco Z21 .z21loco locomotive exports.
//
// A .z21loco file is a ZIP archive. It contains Loco.sqlite, the Z21 app
// database, and the locomotive photo named by vehicles.image_name. Function
// icons are catalog keys in that database, not files in the archive.
package z21loco

import (
	"archive/zip"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strconv"
	"strings"

	"github.com/dcc-bigfred/proto/go/pkgs/locodumps/domain"
	_ "modernc.org/sqlite"
)

const (
	maxSQLite = 64 << 20
	maxImage  = 32 << 20
)

var (
	// ErrNoDatabase means the archive has no SQLite member.
	ErrNoDatabase = errors.New("z21loco: archive has no Loco.sqlite")
	// ErrMultipleDatabases means the archive has more than one SQLite member.
	ErrMultipleDatabases = errors.New("z21loco: archive contains more than one SQLite database")
	// ErrNoLoco means the database has no locomotive vehicle.
	ErrNoLoco = errors.New("z21loco: archive has no locomotive")
	// ErrMultipleLocos means the database has more than one locomotive.
	ErrMultipleLocos = errors.New("z21loco: archive contains more than one locomotive")
)

// Parser reads Roco Z21 .z21loco exports.
type Parser struct{}

// CanParse reports whether path is a ZIP archive containing Loco.sqlite.
func (Parser) CanParse(path string) bool {
	r, err := zip.OpenReader(path)
	if err != nil {
		return false
	}
	defer r.Close()
	for _, f := range r.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if isSQLiteName(f.Name) {
			return true
		}
	}
	return false
}

// ParseFile reads a .z21loco file from path.
func (Parser) ParseFile(path string) (domain.Loco, error) {
	return ParseFile(path)
}

// ParseFile reads a .z21loco file from path.
func ParseFile(path string) (domain.Loco, error) {
	f, err := os.Open(path)
	if err != nil {
		return domain.Loco{}, fmt.Errorf("z21loco: open %s: %w", path, err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return domain.Loco{}, fmt.Errorf("z21loco: stat %s: %w", path, err)
	}
	loco, err := Parse(f, st.Size())
	if err != nil {
		return domain.Loco{}, fmt.Errorf("%s: %w", path, err)
	}
	return loco, nil
}

// Parse reads a .z21loco archive of the given size.
func Parse(r io.ReaderAt, size int64) (domain.Loco, error) {
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return domain.Loco{}, fmt.Errorf("z21loco: read zip: %w", err)
	}
	return parseZip(zr)
}

func parseZip(zr *zip.Reader) (domain.Loco, error) {
	dbFile, err := findSQLite(zr)
	if err != nil {
		return domain.Loco{}, err
	}
	dbBytes, err := readMember(dbFile, maxSQLite)
	if err != nil {
		return domain.Loco{}, fmt.Errorf("z21loco: read %s: %w", dbFile.Name, err)
	}
	loco, err := parseSQLite(dbBytes)
	if err != nil {
		return domain.Loco{}, err
	}
	if loco.ImageName == "" {
		return loco, nil
	}
	img, err := findMember(zr, loco.ImageName)
	if err != nil {
		return domain.Loco{}, err
	}
	if img == nil {
		return domain.Loco{}, fmt.Errorf("z21loco: image %q is not in the archive", loco.ImageName)
	}
	loco.Image, err = readMember(img, maxImage)
	if err != nil {
		return domain.Loco{}, fmt.Errorf("z21loco: read image %s: %w", img.Name, err)
	}
	return loco, nil
}

func findSQLite(zr *zip.Reader) (*zip.File, error) {
	var found *zip.File
	for _, f := range zr.File {
		if f.FileInfo().IsDir() || !isSQLiteName(f.Name) {
			continue
		}
		if found != nil {
			return nil, ErrMultipleDatabases
		}
		found = f
	}
	if found == nil {
		return nil, ErrNoDatabase
	}
	return found, nil
}

func isSQLiteName(name string) bool {
	base := path.Base(name)
	return strings.EqualFold(base, "Loco.sqlite") || strings.HasSuffix(strings.ToLower(base), ".sqlite")
}

func findMember(zr *zip.Reader, name string) (*zip.File, error) {
	base := path.Base(name)
	var found *zip.File
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if f.Name != name && path.Base(f.Name) != base {
			continue
		}
		if found != nil {
			return nil, fmt.Errorf("z21loco: archive contains more than one %q", base)
		}
		found = f
	}
	return found, nil
}

func readMember(f *zip.File, limit int64) ([]byte, error) {
	if f.UncompressedSize64 > uint64(limit) {
		return nil, fmt.Errorf("z21loco: %s is larger than %d bytes", path.Base(f.Name), limit)
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	buf, err := io.ReadAll(io.LimitReader(rc, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(buf)) > limit {
		return nil, fmt.Errorf("z21loco: %s is larger than %d bytes", path.Base(f.Name), limit)
	}
	return buf, nil
}

func parseSQLite(data []byte) (domain.Loco, error) {
	tmp, err := os.CreateTemp("", "z21loco-*.sqlite")
	if err != nil {
		return domain.Loco{}, err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return domain.Loco{}, err
	}
	if err := tmp.Close(); err != nil {
		return domain.Loco{}, err
	}

	db, err := sql.Open("sqlite", sqliteDSN(name))
	if err != nil {
		return domain.Loco{}, fmt.Errorf("z21loco: open database: %w", err)
	}
	defer db.Close()
	if !hasTable(db, "vehicles") {
		return domain.Loco{}, ErrNoLoco
	}

	rows, err := queryMaps(db, vehicleQuery(db))
	if err != nil {
		return domain.Loco{}, err
	}
	if len(rows) == 0 {
		return domain.Loco{}, ErrNoLoco
	}
	if len(rows) > 1 {
		return domain.Loco{}, fmt.Errorf("%w: %d", ErrMultipleLocos, len(rows))
	}
	loco := locoFromRow(rows[0])
	fns, err := loadFunctions(db, rows[0])
	if err != nil {
		return domain.Loco{}, err
	}
	loco.Functions = fns
	return loco, nil
}

func sqliteDSN(file string) string {
	// modernc accepts a file URI. Three slashes keep an absolute path intact.
	return "file://" + file + "?mode=ro"
}

func vehicleQuery(db *sql.DB) string {
	if hasColumn(db, "vehicles", "type") {
		return `SELECT * FROM vehicles WHERE type = 0`
	}
	return `SELECT * FROM vehicles`
}

func loadFunctions(db *sql.DB, vehicle map[string]any) ([]domain.LocoFunction, error) {
	if !hasTable(db, "functions") {
		return []domain.LocoFunction{}, nil
	}
	q := `SELECT * FROM functions`
	var args []any
	if _, ok := vehicle["id"]; ok && hasColumn(db, "functions", "vehicle_id") {
		q += ` WHERE vehicle_id = ?`
		args = append(args, asInt(vehicle["id"]))
	}
	switch {
	case hasColumn(db, "functions", "function") && hasColumn(db, "functions", "id"):
		q += ` ORDER BY function, id`
	case hasColumn(db, "functions", "function"):
		q += ` ORDER BY function`
	case hasColumn(db, "functions", "position"):
		q += ` ORDER BY position`
	}
	rows, err := queryMaps(db, q, args...)
	if err != nil {
		return nil, err
	}
	out := make([]domain.LocoFunction, 0, len(rows))
	for _, row := range rows {
		out = append(out, functionFromRow(row))
	}
	return out, nil
}

func locoFromRow(row map[string]any) domain.Loco {
	return domain.Loco{
		Name:          asText(field(row, "name")),
		FullName:      asText(field(row, "full_name")),
		Address:       asInt(field(row, "address")),
		MaxSpeed:      asInt(field(row, "max_speed")),
		Active:        asInt(field(row, "active")) != 0,
		ArticleNumber: asText(field(row, "article_number")),
		DecoderType:   asText(field(row, "decoder_type")),
		Owner:         asText(field(row, "owner")),
		Description:   asText(field(row, "description")),
		ImageName:     asText(field(row, "image_name")),
	}
}

func functionFromRow(row map[string]any) domain.LocoFunction {
	button := domain.Button(asInt(field(row, "button_type")))
	configured := false
	if _, ok := lookup(row, "is_configured"); ok {
		configured = asInt(field(row, "is_configured")) != 0
	} else {
		icon := asText(field(row, "image_name"))
		configured = icon != "" && icon != "empty"
	}
	show := true
	if _, ok := lookup(row, "show_function_number"); ok {
		show = asInt(field(row, "show_function_number")) != 0
	}
	return domain.LocoFunction{
		Key:        asInt(field(row, "function")),
		Name:       asText(field(row, "shortcut")),
		Button:     button,
		Momentary:  button.Momentary(),
		Duration:   asText(field(row, "time")),
		Icon:       asText(field(row, "image_name")),
		Position:   asInt(field(row, "position")),
		Configured: configured,
		ShowNumber: show,
	}
}

func hasTable(db *sql.DB, name string) bool {
	var n string
	err := db.QueryRow(`SELECT name FROM sqlite_master WHERE type = 'table' AND name = ?`, name).Scan(&n)
	return err == nil && n == name
}

func hasColumn(db *sql.DB, table, column string) bool {
	rows, err := db.Query(fmt.Sprintf(`PRAGMA table_info(%s)`, quoteIdent(table)))
	if err != nil {
		return false
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, ctype string
		var notNull, pk int
		var dflt any
		if err := rows.Scan(&cid, &name, &ctype, &notNull, &dflt, &pk); err != nil {
			return false
		}
		if strings.EqualFold(name, column) {
			return true
		}
	}
	return false
}

func quoteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

func queryMaps(db *sql.DB, query string, args ...any) ([]map[string]any, error) {
	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("z21loco: %w", err)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, fmt.Errorf("z21loco: %w", err)
	}
	var out []map[string]any
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, fmt.Errorf("z21loco: %w", err)
		}
		row := make(map[string]any, len(cols))
		for i, col := range cols {
			row[col] = vals[i]
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("z21loco: %w", err)
	}
	return out, nil
}

func lookup(row map[string]any, name string) (any, bool) {
	if v, ok := row[name]; ok {
		return v, true
	}
	for k, v := range row {
		if strings.EqualFold(k, name) {
			return v, true
		}
	}
	return nil, false
}

func field(row map[string]any, name string) any {
	v, _ := lookup(row, name)
	return v
}

func asText(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case []byte:
		return string(t)
	case int64:
		return strconv.FormatInt(t, 10)
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	default:
		return fmt.Sprint(t)
	}
}

func asInt(v any) int {
	switch t := v.(type) {
	case nil:
		return 0
	case int64:
		return int(t)
	case int:
		return t
	case float64:
		return int(t)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(t))
		return n
	case []byte:
		n, _ := strconv.Atoi(strings.TrimSpace(string(t)))
		return n
	default:
		return 0
	}
}
