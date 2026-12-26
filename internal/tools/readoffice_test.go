package tools

import (
	"archive/zip"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gotd/td/tg"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func officeFile(t *testing.T, parts map[string]string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "file")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	archive := zip.NewWriter(file)
	defer archive.Close()
	for name, content := range parts {
		writer, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprint(writer, content)
	}
	return path
}

func workbookFile(t *testing.T, first, second string) string {
	return officeFile(t, map[string]string{
		"_rels/.rels": `<Relationships><Relationship Type="x/officeDocument" Target="xl/workbook.xml"/></Relationships>`,
		"xl/workbook.xml": `<workbook xmlns:r="r"><sheets><sheet name="One" r:id="a"/><sheet name="Two" r:id="b"/>
			<sheet name="Secret" state="hidden" r:id="b"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<Relationships><Relationship Id="a" Type="x/worksheet" Target="one.xml"/><Relationship Id="b" Type="x/worksheet" Target="two.xml"/></Relationships>`,
		"xl/one.xml":                 "<worksheet><sheetData>" + first + "</sheetData></worksheet>",
		"xl/two.xml":                 "<worksheet><sheetData>" + second + "</sheetData></worksheet>",
	})
}

func inlineRow(number int, column, text string) string {
	return fmt.Sprintf(`<row r="%d"><c r="%s%d" t="inlineStr"><is><t>%s</t></is></c></row>`, number, column, number, text)
}

func TestReadExcel(t *testing.T) {
	path := workbookFile(t, inlineRow(2, "B", "first")+inlineRow(9, "AA", "last"), inlineRow(1, "A", "other"))
	read := func(sheet, lines string) *mcp.CallToolResult {
		t.Helper()
		content, err := readExcel(ctx, path, sheet, lines)
		if err != nil {
			return apiError("read file", err)
		}
		var text string
		for _, part := range content {
			text += part.(*mcp.TextContent).Text + "\n"
		}
		return textResult(text)
	}

	all := read("", "")
	wantText(t, all, `Sheets: "One", "Two", "Secret" (hidden)`, `Sheet "One": 9 row(s)`, "| row | B | AA |\n| 2 | first |  |\n| 9 |  | last |", "| 1 | other |")
	if text := resultText(all); strings.Contains(text, `Sheet "Secret"`) || strings.Contains(text, "read more") {
		t.Errorf("unexpected content: %s", text)
	}
	wantText(t, all, "[Hidden sheets are left out, but can be read")
	secret := read("Secret", "")
	wantText(t, secret, `Sheet "Secret"`)
	if text := resultText(secret); strings.Contains(text, "left out") {
		t.Errorf("unexpected notice: %s", text)
	}
	part := read("One", "1-5")
	wantText(t, part, "| row | B |\n| 2 | first |")
	if text := resultText(part); strings.Contains(text, "last") {
		t.Errorf("rows out of the range: %s", text)
	}
	wantText(t, read("One", "20-30"), "[no data]")
	wantError(t, read("Three", ""), `no sheet "Three"`)
	wantError(t, read("One", "5-2"), "invalid lines")
}

func TestReadExcel_LongSheet(t *testing.T) {
	var rows strings.Builder
	for i := range 1000 {
		rows.WriteString(inlineRow(i+1, "A", strings.Repeat("x", 100)))
	}
	path := workbookFile(t, rows.String(), inlineRow(1, "A", "other"))
	content, err := readExcel(ctx, path, "", "")
	if err != nil {
		t.Fatal(err)
	}
	shown := strings.Count(content[1].(*mcp.TextContent).Text, "xxx |")
	size := 0
	for _, part := range content {
		size += len(part.(*mcp.TextContent).Text)
	}
	if shown < 300 || size > maxResultText+500 {
		t.Errorf("shown %d rows in %d characters", shown, size)
	}
	wantText(t, &mcp.CallToolResult{Content: content[1:]}, fmt.Sprintf(`[Use sheet="One" and lines=%d-1000 to read more]`, shown+1))
	wantText(t, &mcp.CallToolResult{Content: content[2:]}, `[Not shown: "Two"`)
}

func TestReadWord(t *testing.T) {
	path := officeFile(t, map[string]string{
		"_rels/.rels":       `<Relationships><Relationship Type="x/officeDocument" Target="word/document.xml"/></Relationships>`,
		"word/document.xml": `<w:document xmlns:w="w">` + strings.Repeat(`<w:p><w:r><w:t>`+strings.Repeat("y", 999)+`</w:t></w:r></w:p>`, 50) + `</w:document>`,
	})
	content, err := readWord(ctx, path, "")
	if err != nil {
		t.Fatal(err)
	}
	wantText(t, &mcp.CallToolResult{Content: content}, "[Use lines=41-50 to read more]")
	content, err = readWord(ctx, path, "50-90")
	if err != nil || strings.Contains(content[0].(*mcp.TextContent).Text, "read more") {
		t.Errorf("content = %v, err = %v", content, err)
	}
	if _, err := readWord(ctx, path, "51"); err == nil {
		t.Error("expected an error for lines after the end")
	}
}

func TestFitText_CutsALongFirstLine(t *testing.T) {
	text, shown := fitText([]string{"ñañaña", "b"}, 4)
	if shown != 1 || !strings.HasPrefix(text, "ña\n[") {
		t.Errorf("fitText() = %q, %d", text, shown)
	}
}

func TestReadableKind(t *testing.T) {
	for name, want := range map[string]string{"a.PDF": "pdf", "a.docx": "word", "a.XLSX": "excel", "a.xlsm": "excel", "a.xls": "", "a.zip": ""} {
		doc := &tg.Document{MimeType: "application/octet-stream", Attributes: []tg.DocumentAttributeClass{&tg.DocumentAttributeFilename{FileName: name}}}
		if got := readableKind(doc); got != want {
			t.Errorf("readableKind(%s) = %q, want %q", name, got, want)
		}
	}
}
