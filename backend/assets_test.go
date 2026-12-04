package main

import (
	"io/fs"
	"os"
	"testing"
)

func TestBuiltAssetsAreEmbedded(t *testing.T) {
	const dir = "dist/assets"
	err := fs.WalkDir(os.DirFS("."), dir, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			if _, err := fs.Stat(site, path); err != nil {
				t.Errorf("built asset missing from embedded site: %s", path)
			}
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
