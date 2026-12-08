// Package pikowlan reads PIKO SmartControl WLAN locomotive sets.
//
// The archive is a ZIP laid out like the SmartBox microSD card. The locomotive
// is Storage/LocoSets/<name>.dat, a JSON document. Its photo is Images/ plus
// path_image, usually Images/Custom/<name>.jpg. Each function key stores an
// icon id, not a text label. A companion .txt instruction, when present,
// supplies function names. Otherwise the name comes from the icon id.
package pikowlan

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/dcc-bigfred/proto/go/pkgs/locodumps/domain"
)

const (
	maxSet   = 1 << 20
	maxImage = 32 << 20
	maxText  = 1 << 20
)

var functionLine = regexp.MustCompile(`(?m)^[ \t]*F(\d+)[ \t]*:[ \t]*(.+?)[ \t]*$`)

// pikoIconNames is the BigFred icon slug for a PIKO function icon id.
// Used when the archive has no instruction line for that key.
var pikoIconNames = map[string]string{
	"3":  "light",
	"4":  "cab_light",
	"6":  "sound",
	"7":  "volume_up",
	"8":  "horn_high",
	"9":  "shunting_mode",
	"13": "pantograph",
	"14": "headlight",
	"16": "speaker",
	"17": "door",
	"23": "wheel_squeal",
	"40": "engine_room_light",
	"42": "side_lights",
	"50": "light",
	"51": "red_lights",
	"63": "compressor",
	"65": "mute_sounds",
	"84": "radio_command",
}

var (
	// ErrNoLocoSet means the archive has no .dat locomotive set.
	ErrNoLocoSet = errors.New("pikowlan: archive has no locomotive set")
	// ErrMultipleLocoSets means the archive has more than one .dat locomotive set.
	ErrMultipleLocoSets = errors.New("pikowlan: archive contains more than one locomotive set")
)

// Parser reads PIKO SmartControl WLAN locomotive sets.
type Parser struct{}

// CanParse reports whether file is a ZIP archive that contains a .dat locomotive set.
func (Parser) CanParse(file string) bool {
	r, err := zip.OpenReader(file)
	if err != nil {
		return false
	}
	defer r.Close()
	for _, f := range r.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if strings.HasSuffix(strings.ToLower(path.Base(f.Name)), ".dat") {
			return true
		}
	}
	return false
}

// ParseFile reads a PIKO WLAN locomotive ZIP from path.
func (Parser) ParseFile(path string) (domain.Loco, error) {
	return ParseFile(path)
}

// ParseFile reads a PIKO WLAN locomotive ZIP from path.
func ParseFile(path string) (domain.Loco, error) {
	f, err := os.Open(path)
	if err != nil {
		return domain.Loco{}, fmt.Errorf("pikowlan: open %s: %w", path, err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return domain.Loco{}, fmt.Errorf("pikowlan: stat %s: %w", path, err)
	}
	loco, err := Parse(f, st.Size())
	if err != nil {
		return domain.Loco{}, fmt.Errorf("%s: %w", path, err)
	}
	return loco, nil
}

// Parse reads a PIKO WLAN locomotive ZIP of the given size.
func Parse(r io.ReaderAt, size int64) (domain.Loco, error) {
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return domain.Loco{}, fmt.Errorf("pikowlan: read zip: %w", err)
	}
	return parseZip(zr)
}

func parseZip(zr *zip.Reader) (domain.Loco, error) {
	setFile, err := findSet(zr)
	if err != nil {
		return domain.Loco{}, err
	}
	raw, err := readMember(setFile, maxSet)
	if err != nil {
		return domain.Loco{}, fmt.Errorf("pikowlan: read %s: %w", setFile.Name, err)
	}
	var set locoSet
	if err := json.Unmarshal(raw, &set); err != nil {
		return domain.Loco{}, fmt.Errorf("pikowlan: %s: %w", path.Base(setFile.Name), err)
	}
	loco := set.toDomain()
	if loco.Name == "" {
		loco.Name = strings.TrimSuffix(path.Base(setFile.Name), path.Ext(setFile.Name))
	}
	names, err := instructionNames(zr)
	if err != nil {
		return domain.Loco{}, err
	}
	applyFunctionNames(&loco, names)
	if set.PathImage == "" {
		return loco, nil
	}
	img, err := findImage(zr, set.PathImage)
	if err != nil {
		return domain.Loco{}, err
	}
	if img == nil {
		return domain.Loco{}, fmt.Errorf("pikowlan: image %q is not in the archive", set.PathImage)
	}
	loco.Image, err = readMember(img, maxImage)
	if err != nil {
		return domain.Loco{}, fmt.Errorf("pikowlan: read image %s: %w", img.Name, err)
	}
	return loco, nil
}

type locoSet struct {
	Address   int    `json:"address"`
	PathImage string `json:"path_image"`
	IDs       struct {
		Railcom struct {
			Name string `json:"name"`
		} `json:"railcom"`
	} `json:"ids"`
	FunctionKeys []functionKey `json:"function_keys"`
}

type functionKey struct {
	Index    int  `json:"index"`
	ID       int  `json:"id"`
	MappedAs int  `json:"mapped_as"`
	IsMoment bool `json:"is_moment"`
}

func (s locoSet) toDomain() domain.Loco {
	loco := domain.Loco{
		Name:      s.IDs.Railcom.Name,
		Address:   s.Address,
		Active:    true,
		ImageName: path.Base(strings.ReplaceAll(s.PathImage, "\\", "/")),
	}
	fns := make([]domain.LocoFunction, 0, len(s.FunctionKeys))
	for _, key := range s.FunctionKeys {
		button := domain.ButtonLatch
		if key.IsMoment {
			button = domain.ButtonMomentary
		}
		fns = append(fns, domain.LocoFunction{
			Key:        key.MappedAs,
			Button:     button,
			Momentary:  button.Momentary(),
			Icon:       strconv.Itoa(key.ID),
			Position:   key.Index,
			Configured: key.ID != 0,
			ShowNumber: true,
		})
	}
	loco.Functions = fns
	return loco
}

func findSet(zr *zip.Reader) (*zip.File, error) {
	var found *zip.File
	for _, f := range zr.File {
		if f.FileInfo().IsDir() || !strings.HasSuffix(strings.ToLower(path.Base(f.Name)), ".dat") {
			continue
		}
		if found != nil {
			return nil, ErrMultipleLocoSets
		}
		found = f
	}
	if found == nil {
		return nil, ErrNoLocoSet
	}
	return found, nil
}

func findImage(zr *zip.Reader, pathImage string) (*zip.File, error) {
	want := normalize(pathImage)
	var exact, byName []*zip.File
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		name := normalize(f.Name)
		if name == want || name == "Images/"+want || strings.HasSuffix(name, "/"+want) {
			exact = append(exact, f)
			continue
		}
		if path.Base(name) == path.Base(want) {
			byName = append(byName, f)
		}
	}
	matches := exact
	if len(matches) == 0 {
		matches = byName
	}
	if len(matches) == 0 {
		return nil, nil
	}
	if len(matches) > 1 {
		return nil, fmt.Errorf("pikowlan: archive contains more than one %q", path.Base(want))
	}
	return matches[0], nil
}

func applyFunctionNames(loco *domain.Loco, fromInstruction map[int]string) {
	for i := range loco.Functions {
		fn := &loco.Functions[i]
		if name, ok := fromInstruction[fn.Key]; ok && name != "" {
			fn.Name = name
			continue
		}
		if fn.Name != "" {
			continue
		}
		fn.Name = pikoIconNames[fn.Icon]
	}
}

func instructionNames(zr *zip.Reader) (map[int]string, error) {
	names := map[int]string{}
	for _, f := range zr.File {
		if f.FileInfo().IsDir() || !strings.HasSuffix(strings.ToLower(path.Base(f.Name)), ".txt") {
			continue
		}
		raw, err := readMember(f, maxText)
		if err != nil {
			return nil, fmt.Errorf("pikowlan: read %s: %w", f.Name, err)
		}
		text := strings.ReplaceAll(string(raw), "\r\n", "\n")
		text = strings.ReplaceAll(text, "\r", "\n")
		for _, match := range functionLine.FindAllStringSubmatch(text, -1) {
			key, err := strconv.Atoi(match[1])
			if err != nil {
				continue
			}
			name := cleanFunctionName(match[2])
			if name == "" {
				continue
			}
			if prev, ok := names[key]; ok && prev != name {
				return nil, fmt.Errorf("pikowlan: function F%d has two names %q and %q", key, prev, name)
			}
			names[key] = name
		}
	}
	return names, nil
}

func cleanFunctionName(s string) string {
	if i := strings.Index(s, "(Ikona"); i >= 0 {
		s = s[:i]
	}
	s = strings.ReplaceAll(s, "[Chwilowa]", "")
	s = strings.ReplaceAll(s, "[Chwilowy]", "")
	return strings.TrimSpace(s)
}

func normalize(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	return strings.TrimPrefix(name, "/")
}

func readMember(f *zip.File, limit int64) ([]byte, error) {
	if f.UncompressedSize64 > uint64(limit) {
		return nil, fmt.Errorf("pikowlan: %s is larger than %d bytes", path.Base(f.Name), limit)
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
		return nil, fmt.Errorf("pikowlan: %s is larger than %d bytes", path.Base(f.Name), limit)
	}
	return buf, nil
}
