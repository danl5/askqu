package githubsource

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
	"path"
	"strings"
)

type File struct {
	Path string
	Data []byte
}

// ReadMarkdownTarball extracts Markdown/MDX files from a GitHub repository
// tarball. GitHub's first path component is the generated archive prefix
// ("owner-repo-sha/..."), which is stripped. Symlinks, directories and
// non-text files are skipped.
func ReadMarkdownTarball(r io.Reader) ([]File, error) {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return nil, fmt.Errorf("github tarball: gzip: %w", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	var files []File
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("github tarball: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeRegA {
			continue
		}
		name := strings.TrimPrefix(path.Clean(hdr.Name), "./")
		if i := strings.IndexByte(name, '/'); i >= 0 {
			name = name[i+1:]
		}
		if name == "" || name == "." || strings.Contains(name, "\x00") {
			continue
		}
		if !isMarkdown(name) {
			continue
		}
		if hdr.Size > 4<<20 { // skip pathological files; 4 MiB per doc is well above normal
			continue
		}
		data, err := io.ReadAll(io.LimitReader(tr, 4<<20+1))
		if err != nil {
			return nil, err
		}
		if len(data) > 4<<20 {
			continue
		}
		files = append(files, File{Path: name, Data: data})
	}
	return files, nil
}

func isMarkdown(name string) bool {
	ext := strings.ToLower(path.Ext(name))
	return ext == ".md" || ext == ".mdx" || ext == ".markdown"
}
