package hosts

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// Pack writes the files under dir as a .tar.gz: the build a host unpacks and
// runs. The same files always pack to the same bytes, so the same build
// always has the same SHA-256. Only plain files and folders are packed: a
// link is refused here, because a host would refuse it later.
func Pack(dir string, out io.Writer) error {
	zipped := gzip.NewWriter(out)
	packed := tar.NewWriter(zipped)
	// WalkDir visits names in order, which is what makes the result repeatable.
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name, err := filepath.Rel(dir, path)
		if err != nil || name == "." {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		header := &tar.Header{Name: filepath.ToSlash(name), ModTime: time.Unix(0, 0), Mode: 0o644, Format: tar.FormatPAX}
		switch {
		case entry.IsDir():
			header.Typeflag, header.Name, header.Mode = tar.TypeDir, header.Name+"/", 0o755
			return packed.WriteHeader(header)
		case !info.Mode().IsRegular():
			return fmt.Errorf("%s is not a plain file or folder, and a host won't unpack it", name)
		}
		if info.Mode().Perm()&0o111 != 0 {
			header.Mode = 0o755
		}
		header.Typeflag, header.Size = tar.TypeReg, info.Size()
		if err := packed.WriteHeader(header); err != nil {
			return err
		}
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		defer file.Close()
		_, err = io.Copy(packed, file)
		return err
	})
	if err != nil {
		return fmt.Errorf("pack %s: %w", dir, err)
	}
	if err := packed.Close(); err != nil {
		return err
	}
	return zipped.Close()
}
