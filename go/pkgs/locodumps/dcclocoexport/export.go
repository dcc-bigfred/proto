package dcclocoexport

import (
	"archive/tar"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/dcc-bigfred/proto/go/pkgs/locodumps/domain"
)

type fileMetadata struct {
	FormatVersion           int         `json:"formatVersion"`
	ID                      string      `json:"id"`
	ExternalID              *string     `json:"externalId"`
	Source                  string      `json:"source"`
	Name                    string      `json:"name"`
	Address                 int         `json:"address"`
	Kind                    string      `json:"kind"`
	Number                  string      `json:"number"`
	Carrier                 string      `json:"carrier"`
	Assignment              string      `json:"assignment"`
	RevisionDate            *time.Time  `json:"revisionDate"`
	Epoch                   string      `json:"epoch"`
	Rp1Function             uint8       `json:"rp1Function"`
	EmergencyLightsFunction uint8       `json:"emergencyLightsFunction"`
	DeadManSwitchOption     string      `json:"deadManSwitchOption"`
	TemplateID              *uint       `json:"templateId"`
	FunctionsDetachedAt     *time.Time  `json:"functionsDetachedAt"`
	Functions               functionMap `json:"functions"`
}

// functionMap is metadata.json "functions": keys are F0, F1, F2, and so on.
type functionMap map[string]fileFunction

type fileFunction struct {
	Name      string `json:"name"`
	Momentary bool   `json:"momentary"`
	Duration  string `json:"duration"`
	Icon      string `json:"icon"`
	Position  int    `json:"position"`
}

// MarshalJSON writes keys in function-number order. F10 follows F9, not F1.
func (m functionMap) MarshalJSON() ([]byte, error) {
	if m == nil {
		return []byte("{}"), nil
	}
	labels := make([]string, 0, len(m))
	for label := range m {
		if _, err := parseFunctionKey(label); err != nil {
			return nil, err
		}
		labels = append(labels, label)
	}
	sort.Slice(labels, func(i, j int) bool {
		ni, _ := parseFunctionKey(labels[i])
		nj, _ := parseFunctionKey(labels[j])
		return ni < nj
	})
	buf := []byte{'{'}
	for i, label := range labels {
		if i > 0 {
			buf = append(buf, ',')
		}
		key, err := json.Marshal(label)
		if err != nil {
			return nil, err
		}
		body, err := json.Marshal(m[label])
		if err != nil {
			return nil, err
		}
		buf = append(buf, key...)
		buf = append(buf, ':')
		buf = append(buf, body...)
	}
	buf = append(buf, '}')
	return buf, nil
}

func parseFunctionKey(label string) (int, error) {
	rest, ok := strings.CutPrefix(label, "F")
	if !ok || rest == "" || (len(rest) > 1 && rest[0] == '0') {
		return 0, fmt.Errorf("%w: function key %q", ErrMetadata, label)
	}
	n, err := strconv.Atoi(rest)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("%w: function key %q", ErrMetadata, label)
	}
	return n, nil
}

// Export writes loco as a DLE tar archive.
// metadata.json is first. icon-small.png follows only when loco.Image is non-empty.
func Export(w io.Writer, loco domain.Loco) error {
	meta, err := metadataFrom(loco)
	if err != nil {
		return err
	}
	body, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return fmt.Errorf("dcclocoexport: encode metadata: %w", err)
	}
	body = append(body, '\n')
	tw := tar.NewWriter(w)
	if err := writeFile(tw, metadataName, body); err != nil {
		return err
	}
	if len(loco.Image) > 0 {
		if err := writeFile(tw, iconName, loco.Image); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return fmt.Errorf("dcclocoexport: close archive: %w", err)
	}
	return nil
}

func metadataFrom(loco domain.Loco) (fileMetadata, error) {
	fns := make(functionMap, len(loco.Functions))
	for _, fn := range loco.Functions {
		if fn.Key < 0 {
			return fileMetadata{}, fmt.Errorf("%w: function key %d", ErrMetadata, fn.Key)
		}
		label := fmt.Sprintf("F%d", fn.Key)
		if _, ok := fns[label]; ok {
			return fileMetadata{}, fmt.Errorf("%w: duplicate %s", ErrMetadata, label)
		}
		fns[label] = fileFunction{
			Name:      fn.Name,
			Momentary: fn.Momentary,
			Duration:  fn.Duration,
			Icon:      fn.Icon,
			Position:  fn.Position,
		}
	}
	return fileMetadata{
		FormatVersion:           formatVersion,
		ID:                      loco.ID,
		ExternalID:              loco.ExternalID,
		Source:                  loco.Source,
		Name:                    loco.Name,
		Address:                 loco.Address,
		Kind:                    loco.Kind,
		Number:                  loco.Number,
		Carrier:                 loco.Carrier,
		Assignment:              loco.Assignment,
		RevisionDate:            loco.RevisionDate,
		Epoch:                   loco.Epoch,
		Rp1Function:             loco.Rp1Function,
		EmergencyLightsFunction: loco.EmergencyLightsFunction,
		DeadManSwitchOption:     loco.DeadManSwitchOption,
		TemplateID:              loco.TemplateID,
		FunctionsDetachedAt:     loco.FunctionsDetachedAt,
		Functions:               fns,
	}, nil
}

func writeFile(tw *tar.Writer, name string, body []byte) error {
	hdr := &tar.Header{
		Name:     name,
		Mode:     0o644,
		Size:     int64(len(body)),
		Typeflag: tar.TypeReg,
		Format:   tar.FormatUSTAR,
	}
	if err := tw.WriteHeader(hdr); err != nil {
		return fmt.Errorf("dcclocoexport: write %s: %w", name, err)
	}
	if _, err := tw.Write(body); err != nil {
		return fmt.Errorf("dcclocoexport: write %s: %w", name, err)
	}
	return nil
}
