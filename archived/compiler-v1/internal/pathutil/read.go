package pathutil

import "os"

// ReadFileBytes reads a whole file, returning nil on any error.
func ReadFileBytes(p string) []byte {
	b, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	return b
}
