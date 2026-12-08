// Package locodumps reads locomotive exports from controller files.
//
// ParseFile looks at the archive and hands it to the parser that recognizes
// the format. Each parser implements domain.Parser.
package locodumps

import (
	"errors"
	"fmt"
	"os"

	"github.com/dcc-bigfred/proto/go/pkgs/locodumps/dcclocoexport"
	"github.com/dcc-bigfred/proto/go/pkgs/locodumps/domain"
	"github.com/dcc-bigfred/proto/go/pkgs/locodumps/pikowlan"
	"github.com/dcc-bigfred/proto/go/pkgs/locodumps/z21loco"
)

var parsers = []domain.Parser{
	z21loco.Parser{},
	pikowlan.Parser{},
	dcclocoexport.Parser{},
}

var (
	// ErrUnknownFormat means no parser recognized the file.
	ErrUnknownFormat = errors.New("locodumps: unknown locomotive file")
	// ErrAmbiguousFormat means more than one parser recognized the file.
	ErrAmbiguousFormat = errors.New("locodumps: locomotive file matches more than one format")
)

// ParseFile detects the locomotive export at path and reads it with that parser.
func ParseFile(path string) (domain.Loco, error) {
	if _, err := os.Stat(path); err != nil {
		return domain.Loco{}, fmt.Errorf("locodumps: open %s: %w", path, err)
	}
	var matched []domain.Parser
	for _, parser := range parsers {
		if parser.CanParse(path) {
			matched = append(matched, parser)
		}
	}
	switch len(matched) {
	case 0:
		return domain.Loco{}, fmt.Errorf("%w: %s", ErrUnknownFormat, path)
	case 1:
		return matched[0].ParseFile(path)
	default:
		return domain.Loco{}, fmt.Errorf("%w: %s", ErrAmbiguousFormat, path)
	}
}
