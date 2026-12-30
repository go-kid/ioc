package loader

import (
	"github.com/pkg/errors"
	"os"
)

type FileLoader string

func (c FileLoader) Priority() {
}

func (c FileLoader) Order() int {
	return 0
}

// String returns the file path, used to identify the loader in errors.
func (c FileLoader) String() string {
	return string(c)
}

func NewFileLoader(file string) FileLoader {
	return FileLoader(file)
}

func (c FileLoader) LoadConfig() ([]byte, error) {
	bytes, err := os.ReadFile(string(c))
	if err != nil {
		return nil, errors.Wrapf(err, "read file: %s", string(c))
	}
	return bytes, nil
}
