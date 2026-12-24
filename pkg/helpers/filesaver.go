// Copyright (c) Microsoft Corporation. All rights reserved.
// Licensed under the MIT license.

package helpers

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/Azure/aks-engine-azurestack/pkg/i18n"
	"github.com/pkg/errors"
	log "github.com/sirupsen/logrus"
)

// FileSaver represents the object that save string or byte data to file
type FileSaver struct {
	Translator *i18n.Translator
}

// SaveFileString saves string to file
func (f *FileSaver) SaveFileString(dir string, file string, data string) error {
	return f.SaveFile(dir, file, []byte(data))
}

// SaveFile saves binary data to a file located directly under dir.
// It fails if file is not a plain file name, or if either dir or the target file is a symbolic link.
func (f *FileSaver) SaveFile(dir string, file string, data []byte) error {
	if err := ValidateOutputPath(dir, file); err != nil {
		return err
	}

	dir = filepath.Clean(dir)
	// don't blindly create directory
	if _, err := os.Lstat(dir); os.IsNotExist(err) {
		if e := os.MkdirAll(dir, 0700); e != nil {
			return f.Translator.Errorf("error creating directory '%s': %s", dir, e.Error())
		}
	}

	// os.Root guarantees that the write cannot leave dir, even if a link is planted after the validation above
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.WriteFile(file, data, 0600); err != nil {
		return err
	}

	log.Debugf("output: wrote %s", filepath.Join(dir, file))

	return nil
}

// UpdateFile overwrites a file explicitly designated by the operator, such as the --api-model file.
// Symbolic links are followed. Use SaveFile if any part of the path is derived from the api model.
func (f *FileSaver) UpdateFile(path string, data []byte) error {
	if err := os.WriteFile(path, data, 0600); err != nil {
		return err
	}

	log.Debugf("output: wrote %s", path)

	return nil
}

// ValidateOutputPath returns an error if SaveFile would refuse to write file under dir.
// Links in the parent directories of dir are allowed as those are not controlled by the api model.
func ValidateOutputPath(dir, file string) error {
	// Backslashes are rejected on every platform. IsLocal rejects volume, stream and reserved names on Windows
	if file == "." || strings.ContainsAny(file, "/\\\x00") || !filepath.IsLocal(file) {
		return errors.Errorf("invalid output file name %q: it must be a file name without path elements", file)
	}

	// Clean removes trailing separators, otherwise Lstat would follow the link
	dir = filepath.Clean(dir)
	info, err := os.Lstat(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	// Windows junctions are reported as irregular files rather than as symbolic links
	if !info.IsDir() {
		return errors.Errorf("refusing to write to output directory %q: it is a link or it is not a directory", dir)
	}

	target := filepath.Join(dir, file)
	info, err = os.Lstat(target)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return errors.Errorf("refusing to write to output file %q: it is a symbolic link", target)
	}
	return nil
}
