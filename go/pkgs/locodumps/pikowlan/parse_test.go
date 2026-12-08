package pikowlan

import (
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/dcc-bigfred/proto/go/pkgs/locodumps/domain"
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
	sample := resourcePath(t, "PIKO_WLAN_EP09-016.zip")
	photo, err := os.ReadFile(resourcePath(t, "EP09-016.png"))
	if err != nil {
		t.Fatal(err)
	}
	loco, err := ParseFile(sample)
	if err != nil {
		t.Fatal(err)
	}
	if loco.Name != "EP09-016" || loco.Address != 3 || !loco.Active {
		t.Fatalf("%+v", loco)
	}
	if loco.ImageName != "EP09-016.png" || !bytes.Equal(loco.Image, photo) {
		t.Fatalf("image name %q len %d", loco.ImageName, len(loco.Image))
	}
	fns := loco.Functions
	if len(fns) != 69 {
		t.Fatalf("functions %d", len(fns))
	}
	wantMomentary := map[int]bool{2: true, 3: true, 12: true, 13: true, 14: true, 15: true, 16: true}
	wantIcon := map[int]string{0: "3", 2: "8", 4: "40", 23: "65", 24: "0", 68: "0"}
	wantName := map[int]string{
		0:  "Światła białe i czerwone zmienne kierunkowo",
		2:  "Trąbka wysokotonowa",
		23: "Wyciszenie dźwięku (tryb tunelu)",
	}
	for i, fn := range fns {
		if fn.Key != i || fn.Position != i {
			t.Fatalf("F%d key %d position %d", i, fn.Key, fn.Position)
		}
		if fn.Momentary != wantMomentary[fn.Key] {
			t.Fatalf("F%d momentary %v", fn.Key, fn.Momentary)
		}
		if icon, ok := wantIcon[fn.Key]; ok && fn.Icon != icon {
			t.Fatalf("F%d icon %q", fn.Key, fn.Icon)
		}
		if name, ok := wantName[fn.Key]; ok && fn.Name != name {
			t.Fatalf("F%d name %q", fn.Key, fn.Name)
		}
		if fn.Key >= 24 && (fn.Configured || fn.Name != "" || fn.Icon != "0") {
			t.Fatalf("F%d configured %+v", fn.Key, fn)
		}
		if fn.Key <= 23 && !fn.Configured {
			t.Fatalf("F%d not configured", fn.Key)
		}
	}
}

func TestParseWithInstruction(t *testing.T) {
	loco := parseSM42(t, "PIKO_WLAN_with_instruction.zip")
	fns := loco.Functions
	if fns[0].Name != "light" {
		t.Fatalf("F0 fell back to %q", fns[0].Name)
	}
	if fns[1].Name != "Trąbka wysokotonowa" || !fns[1].Momentary {
		t.Fatalf("F2 %+v", fns[1])
	}
	if fns[2].Name != "" {
		t.Fatalf("F4 name %q", fns[2].Name)
	}
}

func TestParseWithoutInstruction(t *testing.T) {
	loco := parseSM42(t, "PIKO_WLAN_without_instruction.zip")
	fns := loco.Functions
	if fns[0].Name != "light" || fns[0].Icon != "3" || fns[0].Momentary {
		t.Fatalf("F0 %+v", fns[0])
	}
	if fns[1].Name != "horn_high" || !fns[1].Momentary || fns[1].Icon != "8" {
		t.Fatalf("F2 %+v", fns[1])
	}
	if fns[2].Name != "" || fns[2].Icon != "99" {
		t.Fatalf("F4 %+v", fns[2])
	}
}

func parseSM42(t *testing.T, name string) domain.Loco {
	t.Helper()
	loco, err := ParseFile(resourcePath(t, name))
	if err != nil {
		t.Fatal(err)
	}
	if loco.Name != "SM42" || loco.Address != 12 || loco.ImageName != "SM42.jpg" || string(loco.Image) != "\xff\xd8\xff\x01" {
		t.Fatalf("%+v image %x", loco, loco.Image)
	}
	if len(loco.Functions) != 3 || loco.Functions[1].Key != 2 || loco.Functions[1].Position != 1 || loco.Functions[2].Key != 4 {
		t.Fatalf("functions %+v", loco.Functions)
	}
	return loco
}

func TestParseRejects(t *testing.T) {
	empty := zipBytes(t, map[string][]byte{"readme.txt": []byte("nope")})
	_, err := Parse(bytes.NewReader(empty), int64(len(empty)))
	if !errors.Is(err, ErrNoLocoSet) {
		t.Fatalf("empty: %v", err)
	}

	two := zipBytes(t, map[string][]byte{
		"Storage/LocoSets/A.dat": []byte(`{"address":1,"ids":{"railcom":{"name":"A"}}}`),
		"Storage/LocoSets/B.dat": []byte(`{"address":2,"ids":{"railcom":{"name":"B"}}}`),
	})
	_, err = Parse(bytes.NewReader(two), int64(len(two)))
	if !errors.Is(err, ErrMultipleLocoSets) {
		t.Fatalf("two sets: %v", err)
	}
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
