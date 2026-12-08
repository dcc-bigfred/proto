package dcclocoexport

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/dcc-bigfred/proto/go/pkgs/locodumps/domain"
)

// Parser reads DCC Loco Export files.
type Parser struct{}

// CanParse reports whether path is a tar archive whose first entry is metadata.json.
func (Parser) CanParse(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	hdr, err := tar.NewReader(f).Next()
	if err != nil {
		return false
	}
	return hdr.Name == metadataName && hdr.Typeflag == tar.TypeReg
}

// ParseFile reads a DLE file from path.
func (Parser) ParseFile(path string) (domain.Loco, error) {
	return ParseFile(path)
}

// ParseFile reads a DLE file from path.
func ParseFile(path string) (domain.Loco, error) {
	f, err := os.Open(path)
	if err != nil {
		return domain.Loco{}, fmt.Errorf("dcclocoexport: open %s: %w", path, err)
	}
	defer f.Close()
	loco, err := Parse(f)
	if err != nil {
		return domain.Loco{}, fmt.Errorf("%s: %w", path, err)
	}
	return loco, nil
}

// Parse reads a DLE archive from r. The reader is consumed in order and is not seeked.
func Parse(r io.Reader) (domain.Loco, error) {
	tr := tar.NewReader(r)
	var meta []byte
	var image []byte
	var sawMeta, sawImage bool
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return domain.Loco{}, fmt.Errorf("dcclocoexport: read archive: %w", err)
		}
		if strings.Contains(hdr.Name, "..") {
			return domain.Loco{}, fmt.Errorf("dcclocoexport: invalid path %q", hdr.Name)
		}
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeRegA {
			return domain.Loco{}, fmt.Errorf("dcclocoexport: %q is not a regular file", hdr.Name)
		}
		switch hdr.Name {
		case metadataName:
			if sawMeta {
				return domain.Loco{}, fmt.Errorf("%w: duplicate %s", ErrMetadata, metadataName)
			}
			meta, err = readEntry(tr, hdr.Size, maxMetadata, metadataName)
			if err != nil {
				return domain.Loco{}, err
			}
			sawMeta = true
		case iconName:
			if sawImage {
				return domain.Loco{}, fmt.Errorf("%w: duplicate %s", ErrImage, iconName)
			}
			image, err = readEntry(tr, hdr.Size, maxImage, iconName)
			if err != nil {
				return domain.Loco{}, err
			}
			if !bytes.HasPrefix(image, pngMagic) {
				return domain.Loco{}, fmt.Errorf("%w: not a PNG", ErrImage)
			}
			sawImage = true
		default:
			if _, err := io.Copy(io.Discard, tr); err != nil {
				return domain.Loco{}, fmt.Errorf("dcclocoexport: skip %s: %w", hdr.Name, err)
			}
		}
	}
	if !sawMeta {
		return domain.Loco{}, fmt.Errorf("%w: missing %s", ErrMetadata, metadataName)
	}
	return locoFromMetadata(meta, image)
}

func readEntry(tr *tar.Reader, size, limit int64, name string) ([]byte, error) {
	if size > limit {
		return nil, fmt.Errorf("dcclocoexport: %s is larger than %d bytes", name, limit)
	}
	buf, err := io.ReadAll(io.LimitReader(tr, limit+1))
	if err != nil {
		return nil, fmt.Errorf("dcclocoexport: read %s: %w", name, err)
	}
	if int64(len(buf)) > limit {
		return nil, fmt.Errorf("dcclocoexport: %s is larger than %d bytes", name, limit)
	}
	return buf, nil
}

func locoFromMetadata(raw, image []byte) (domain.Loco, error) {
	var meta fileMetadata
	if err := json.Unmarshal(raw, &meta); err != nil {
		return domain.Loco{}, fmt.Errorf("%w: %v", ErrMetadata, err)
	}
	if meta.FormatVersion != formatVersion {
		return domain.Loco{}, fmt.Errorf("%w: formatVersion %d", ErrMetadata, meta.FormatVersion)
	}
	labels := make([]string, 0, len(meta.Functions))
	for label := range meta.Functions {
		labels = append(labels, label)
	}
	sort.Slice(labels, func(i, j int) bool {
		ni, _ := parseFunctionKey(labels[i])
		nj, _ := parseFunctionKey(labels[j])
		return ni < nj
	})
	fns := make([]domain.LocoFunction, 0, len(labels))
	for _, label := range labels {
		key, err := parseFunctionKey(label)
		if err != nil {
			return domain.Loco{}, err
		}
		fn := meta.Functions[label]
		fns = append(fns, domain.LocoFunction{
			Key:       key,
			Name:      fn.Name,
			Momentary: fn.Momentary,
			Duration:  fn.Duration,
			Icon:      fn.Icon,
			Position:  fn.Position,
		})
	}
	loco := domain.Loco{
		ID:                      meta.ID,
		ExternalID:              meta.ExternalID,
		Source:                  meta.Source,
		Name:                    meta.Name,
		Address:                 meta.Address,
		Kind:                    meta.Kind,
		Number:                  meta.Number,
		Carrier:                 meta.Carrier,
		Assignment:              meta.Assignment,
		RevisionDate:            meta.RevisionDate,
		Epoch:                   meta.Epoch,
		Rp1Function:             meta.Rp1Function,
		EmergencyLightsFunction: meta.EmergencyLightsFunction,
		DeadManSwitchOption:     meta.DeadManSwitchOption,
		TemplateID:              meta.TemplateID,
		FunctionsDetachedAt:     meta.FunctionsDetachedAt,
		Functions:               fns,
	}
	if len(image) > 0 {
		loco.ImageName = iconName
		loco.Image = image
	}
	return loco, nil
}
