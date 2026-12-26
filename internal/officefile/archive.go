// Package officefile reads the text of Word and Excel files in the Office Open
// XML formats (.docx and .xlsx), which are ZIP archives of XML documents.
package officefile

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
)

// maxPartSize limits how much a part of the archive may expand to. Files come
// from strangers, and a small archive can hide gigabytes.
var maxPartSize uint64 = 100 << 20

// oleHeader starts the files of Office 97-2003 and also encrypted ones.
var oleHeader = []byte{0xD0, 0xCF, 0x11, 0xE0}

type archive struct {
	*zip.ReadCloser
	parts map[string]*zip.File
}

type relationship struct {
	id, kind, target string
}

func openArchive(name string) (*archive, error) {
	reader, err := zip.OpenReader(name)
	if err != nil {
		if hasHeader(name, oleHeader) {
			return nil, errors.New("the file is password-protected or in the old .doc or .xls format: save it as .docx or .xlsx without a password")
		}
		return nil, fmt.Errorf("the file is damaged or is not an Office file: %w", err)
	}
	a := &archive{ReadCloser: reader, parts: make(map[string]*zip.File, len(reader.File))}
	for _, file := range reader.File {
		a.parts[partKey(file.Name)] = file
	}
	return a, nil
}

func hasHeader(name string, header []byte) bool {
	file, err := os.Open(name)
	if err != nil {
		return false
	}
	defer file.Close()
	start := make([]byte, len(header))
	_, err = io.ReadFull(file, start)
	return err == nil && bytes.Equal(start, header)
}

// partKey normalizes the name of a part, which is not case-sensitive.
func partKey(name string) string {
	return strings.ToLower(strings.TrimPrefix(name, "/"))
}

// walk calls visit with each XML token of a part.
func (a *archive) walk(ctx context.Context, name string, visit func(xml.Token) error) error {
	file, ok := a.parts[partKey(name)]
	if !ok {
		return fmt.Errorf("the file is damaged: %s is missing", name)
	}
	if file.UncompressedSize64 > maxPartSize {
		return fmt.Errorf("the file is too large: %s takes %d MB uncompressed", name, file.UncompressedSize64>>20)
	}
	content, err := file.Open()
	if err != nil {
		return fmt.Errorf("the file is damaged: %s: %w", name, err)
	}
	defer content.Close()

	decoder := xml.NewDecoder(contextReader{ctx, io.LimitReader(content, int64(maxPartSize))})
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("the file is damaged: %s: %w", name, err)
		}
		if err := visit(token); err != nil {
			return err
		}
	}
}

// contextReader stops a long read when the request is canceled.
type contextReader struct {
	ctx context.Context
	io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.Reader.Read(p)
}

// relationships returns the parts that a part refers to. The main part of the
// file is the one that the archive itself, with an empty name, refers to.
func (a *archive) relationships(ctx context.Context, name string) ([]relationship, error) {
	dir, base := path.Split(name)
	relsName := path.Join(dir, "_rels", base+".rels")
	if _, ok := a.parts[partKey(relsName)]; !ok {
		return nil, nil
	}
	var result []relationship
	err := a.walk(ctx, relsName, func(token xml.Token) error {
		element, ok := token.(xml.StartElement)
		if !ok || element.Name.Local != "Relationship" || attribute(element, "TargetMode") == "External" {
			return nil
		}
		target := attribute(element, "Target")
		if !strings.HasPrefix(target, "/") {
			target = path.Join(dir, target)
		}
		result = append(result, relationship{
			id:     attribute(element, "Id"),
			kind:   path.Base(attribute(element, "Type")),
			target: strings.TrimPrefix(target, "/"),
		})
		return nil
	})
	return result, err
}

func (a *archive) mainPart(ctx context.Context) (string, error) {
	rels, err := a.relationships(ctx, "")
	if err != nil {
		return "", err
	}
	if name := findPart(rels, "officeDocument"); name != "" {
		return name, nil
	}
	return "", errors.New("the file is not an Office file")
}

func findPart(rels []relationship, kind string) string {
	for _, rel := range rels {
		if rel.kind == kind {
			return rel.target
		}
	}
	return ""
}

func attribute(element xml.StartElement, name string) string {
	for _, attr := range element.Attr {
		if attr.Name.Local == name {
			return attr.Value
		}
	}
	return ""
}
