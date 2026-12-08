package locodumps

import (
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/dcc-bigfred/proto/go/pkgs/locodumps/dcclocoexport"
	"github.com/dcc-bigfred/proto/go/pkgs/locodumps/domain"
	"github.com/dcc-bigfred/proto/go/pkgs/locodumps/pikowlan"
	"github.com/dcc-bigfred/proto/go/pkgs/locodumps/z21loco"
)

func resourcePath(t *testing.T, name string) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("locate test file")
	}
	return filepath.Join(filepath.Dir(file), "../../../resources", name)
}

func TestParseFileSamples(t *testing.T) {
	z21 := resourcePath(t, "Loco_EP09-016.z21loco")
	piko := resourcePath(t, "PIKO_WLAN_EP09-016.zip")

	z21Parser := z21loco.Parser{}
	pikoParser := pikowlan.Parser{}
	if !z21Parser.CanParse(z21) || pikoParser.CanParse(z21) {
		t.Fatalf("z21 detection z21=%v piko=%v", z21Parser.CanParse(z21), pikoParser.CanParse(z21))
	}
	if !pikoParser.CanParse(piko) || z21Parser.CanParse(piko) {
		t.Fatalf("piko detection piko=%v z21=%v", pikoParser.CanParse(piko), z21Parser.CanParse(piko))
	}

	z21Loco, err := ParseFile(z21)
	if err != nil {
		t.Fatal(err)
	}
	z21Fns := z21Loco.Functions
	if z21Loco.Name != "EP09-016" || z21Loco.Address != 3 || len(z21Fns) != 32 || z21Fns[2].Icon != "horn_high" {
		t.Fatalf("z21 %+v F2 %+v len %d", z21Loco, z21Fns[2], len(z21Fns))
	}

	pikoLoco, err := ParseFile(piko)
	if err != nil {
		t.Fatal(err)
	}
	pikoFns := pikoLoco.Functions
	if pikoLoco.Name != "EP09-016" || pikoLoco.Address != 3 || len(pikoFns) != 69 || pikoFns[2].Icon != "8" {
		t.Fatalf("piko %+v F2 %+v len %d", pikoLoco, pikoFns[2], len(pikoFns))
	}
	if pikoFns[2].Name != "Trąbka wysokotonowa" || !pikoFns[2].Momentary {
		t.Fatalf("piko F2 %+v", pikoFns[2])
	}
}

func TestParseFileDispatch(t *testing.T) {
	dir := t.TempDir()

	unknown := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(unknown, []byte("not a locomotive"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := ParseFile(unknown)
	if !errors.Is(err, ErrUnknownFormat) {
		t.Fatalf("unknown: %v", err)
	}

	emptyZip := filepath.Join(dir, "empty.zip")
	writeZip(t, emptyZip, map[string][]byte{"readme.txt": []byte("nope")})
	_, err = ParseFile(emptyZip)
	if !errors.Is(err, ErrUnknownFormat) {
		t.Fatalf("empty zip: %v", err)
	}

	both := filepath.Join(dir, "both.zip")
	writeZip(t, both, map[string][]byte{
		"export/X/Loco.sqlite":      []byte("sqlite"),
		"Storage/LocoSets/Loco.dat": []byte(`{"address":1}`),
	})
	if !(z21loco.Parser{}).CanParse(both) || !(pikowlan.Parser{}).CanParse(both) {
		t.Fatal("ambiguous archive was not recognized by both parsers")
	}
	_, err = ParseFile(both)
	if !errors.Is(err, ErrAmbiguousFormat) {
		t.Fatalf("ambiguous: %v", err)
	}

	_, err = ParseFile(filepath.Join(dir, "missing.z21loco"))
	if err == nil || errors.Is(err, ErrUnknownFormat) {
		t.Fatalf("missing: %v", err)
	}
}

func TestParseFileDLE(t *testing.T) {
	var buf bytes.Buffer
	png := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 9}
	err := dcclocoexport.Export(&buf, domain.Loco{
		Name:    "EP09-016",
		Address: 3,
		Image:   png,
		Functions: []domain.LocoFunction{{
			Key: 2, Name: "Horn", Button: domain.ButtonMomentary, Icon: "horn_high", Configured: true,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "loco.dle")
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	loco, err := ParseFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if loco.Name != "EP09-016" || loco.Address != 3 || len(loco.Functions) != 1 || loco.Functions[0].Icon != "horn_high" {
		t.Fatalf("%+v", loco)
	}
	if !bytes.Equal(loco.Image, png) {
		t.Fatalf("image %x", loco.Image)
	}
}

func writeZip(t *testing.T, path string, files map[string][]byte) {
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
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}
