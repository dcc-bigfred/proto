package dcclocoexport

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/dcc-bigfred/proto/go/pkgs/locodumps/domain"
)

func TestRoundTrip(t *testing.T) {
	png := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 1, 2, 3}
	externalID := "cat-9"
	templateID := uint(7)
	revised := time.Date(2007, 6, 1, 0, 0, 0, 0, time.UTC)
	detached := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	in := domain.Loco{
		ID:                      "V-1",
		ExternalID:              &externalID,
		Source:                  "local",
		Name:                    "EP09-016",
		FullName:                "not exported",
		Address:                 3,
		MaxSpeed:                120,
		Active:                  true,
		ArticleNumber:           "97523",
		DecoderType:             "PIKO Smart Decoder XP5",
		Owner:                   "someone",
		Description:             "not exported",
		Kind:                    "loco",
		Number:                  "EP09-016",
		Carrier:                 "PKP",
		Assignment:              "MD Warszawa",
		RevisionDate:            &revised,
		Epoch:                   "V",
		Rp1Function:             2,
		EmergencyLightsFunction: 0,
		DeadManSwitchOption:     "stop_horn",
		TemplateID:              &templateID,
		FunctionsDetachedAt:     &detached,
		ImageName:               "ignored.png",
		Image:                   png,
		Functions: []domain.LocoFunction{
			{ID: 10, Key: 0, Name: "Lights", Button: domain.ButtonLatch, Momentary: false, Icon: "light", Position: 0, Configured: true, ShowNumber: true},
			{ID: 11, Key: 2, Name: "Horn", Button: domain.ButtonMomentary, Momentary: true, Icon: "not-a-slug", Position: 1, Configured: true, ShowNumber: true},
			{Key: 4, Name: "Timer", Button: domain.ButtonTimed, Momentary: true, Duration: "1.5", Icon: "horn_high", Position: 2, ShowNumber: false},
		},
	}
	var buf bytes.Buffer
	if err := Export(&buf, in); err != nil {
		t.Fatal(err)
	}
	got, err := Parse(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != in.Name || got.Address != 3 || got.ID != in.ID || got.Source != in.Source || got.Kind != in.Kind || got.Number != in.Number {
		t.Fatalf("loco %+v", got)
	}
	if got.Carrier != in.Carrier || got.Assignment != in.Assignment || got.Epoch != in.Epoch || got.DeadManSwitchOption != in.DeadManSwitchOption {
		t.Fatalf("catalogue %+v", got)
	}
	if got.Rp1Function != 2 || got.EmergencyLightsFunction != 0 {
		t.Fatalf("deadman %+v", got)
	}
	if got.ExternalID == nil || *got.ExternalID != externalID || got.TemplateID == nil || *got.TemplateID != templateID {
		t.Fatalf("ids %+v", got)
	}
	if got.RevisionDate == nil || !got.RevisionDate.Equal(revised) || got.FunctionsDetachedAt == nil || !got.FunctionsDetachedAt.Equal(detached) {
		t.Fatalf("times %+v", got)
	}
	if got.Description != "" || got.FullName != "" || got.MaxSpeed != 0 || got.Active || got.ArticleNumber != "" || got.DecoderType != "" || got.Owner != "" {
		t.Fatalf("dropped fields were kept: %+v", got)
	}
	if got.ImageName != iconName || !bytes.Equal(got.Image, png) {
		t.Fatalf("image %q %x", got.ImageName, got.Image)
	}
	if len(got.Functions) != 3 {
		t.Fatalf("functions %d", len(got.Functions))
	}
	if got.Functions[0].ID != 0 || got.Functions[0].VehicleID != nil || got.Functions[0].TemplateID != nil || got.Functions[0].Icon != "light" || got.Functions[0].Momentary {
		t.Fatalf("F0 %+v", got.Functions[0])
	}
	if got.Functions[1].VehicleID != nil || got.Functions[1].TemplateID != nil || got.Functions[1].Icon != "not-a-slug" || !got.Functions[1].Momentary {
		t.Fatalf("unknown icon %+v", got.Functions[1])
	}
	if !got.Functions[2].Momentary || got.Functions[2].Duration != "1.5" || got.Functions[2].Button != 0 || got.Functions[2].Configured || got.Functions[2].ShowNumber {
		t.Fatalf("timer %+v", got.Functions[2])
	}
}

func TestExportWithoutImage(t *testing.T) {
	var buf bytes.Buffer
	if err := Export(&buf, domain.Loco{Name: "Bare", Address: 5}); err != nil {
		t.Fatal(err)
	}
	got, err := Parse(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Bare" || got.Address != 5 || got.Image != nil || got.ImageName != "" || len(got.Functions) != 0 {
		t.Fatalf("%+v", got)
	}
}

func TestCanParseRejectsZ21(t *testing.T) {
	sample := filepath.Join(resourceDir(t), "Loco_EP09-016.z21loco")
	parser := Parser{}
	if parser.CanParse(sample) {
		t.Fatal("z21 archive recognized as DLE")
	}
	var buf bytes.Buffer
	if err := Export(&buf, domain.Loco{Name: "EP09-016", Address: 3, Image: []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "loco.dle")
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if !parser.CanParse(path) {
		t.Fatal("DLE file not recognized")
	}
	got, err := ParseFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "EP09-016" || got.ImageName != iconName {
		t.Fatalf("%+v", got)
	}
}

func TestParseRejectsBadMetadata(t *testing.T) {
	var buf bytes.Buffer
	if err := Export(&buf, domain.Loco{Name: "A"}); err != nil {
		t.Fatal(err)
	}
	raw := bytes.Replace(buf.Bytes(), []byte(`"formatVersion": 1`), []byte(`"formatVersion": 2`), 1)
	_, err := Parse(bytes.NewReader(raw))
	if !errors.Is(err, ErrMetadata) {
		t.Fatalf("version: %v", err)
	}
}

func resourceDir(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("locate test file")
	}
	return filepath.Join(filepath.Dir(file), "../../../../resources")
}
