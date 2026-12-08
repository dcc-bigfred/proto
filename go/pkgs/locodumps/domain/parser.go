package domain

// Parser reads one controller's locomotive export.
type Parser interface {
	// CanParse reports whether path is an export this parser understands.
	// It identifies the format. It does not decide that the contents are valid.
	CanParse(path string) bool
	// ParseFile reads the locomotive and its function keys from path.
	ParseFile(path string) (Loco, error)
}
