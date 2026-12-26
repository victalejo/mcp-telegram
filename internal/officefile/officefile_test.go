package officefile

import (
	"archive/zip"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const officeRels = `<Relationships><Relationship Id="rId1" Type="http://x/officeDocument" Target="%s"/></Relationships>`

func writeArchive(t *testing.T, parts map[string]string) string {
	t.Helper()
	name := filepath.Join(t.TempDir(), "file")
	file, err := os.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	archive := zip.NewWriter(file)
	for part, content := range parts {
		writer, err := archive.Create(part)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return name
}

func TestParagraphs(t *testing.T) {
	name := writeArchive(t, map[string]string{
		"_rels/.rels": fmt.Sprintf(officeRels, "/word/document2.xml"),
		"word/_rels/document2.xml.rels": `<Relationships>
			<Relationship Id="a" Type="http://x/styles" Target="styles.xml"/>
			<Relationship Id="b" Type="http://x/header" Target="header1.xml"/>
			<Relationship Id="c" Type="http://x/header" Target="header2.xml"/>
			<Relationship Id="d" Type="http://x/footnotes" Target="footnotes.xml"/>
			<Relationship Id="e" Type="http://x/hyperlink" Target="https://example.com" TargetMode="External"/></Relationships>`,
		"word/styles.xml":    `<w:styles xmlns:w="w"><w:style w:styleId="Ttulo2"><w:name w:val="heading 2"/></w:style></w:styles>`,
		"word/header1.xml":   `<w:hdr xmlns:w="w"><w:p><w:r><w:t>ACME</w:t></w:r></w:p></w:hdr>`,
		"word/header2.xml":   `<w:hdr xmlns:w="w"><w:p><w:r><w:t>ACME</w:t></w:r></w:p></w:hdr>`,
		"word/footnotes.xml": `<w:footnotes xmlns:w="w"><w:footnote><w:p><w:r><w:t>See annex</w:t></w:r></w:p></w:footnote></w:footnotes>`,
		"word/document2.xml": `<w:document xmlns:w="w" xmlns:mc="mc" xmlns:a="a"><w:body>
			<w:p><w:pPr><w:pStyle w:val="Ttulo2"/><w:pPrChange><w:pPr><w:pStyle w:val="Other"/></w:pPr></w:pPrChange></w:pPr><w:r><w:t>Scope</w:t></w:r></w:p>
			<w:p><w:pPr><w:tabs><w:tab w:val="left"/></w:tabs></w:pPr><w:r><w:t xml:space="preserve">Pay </w:t></w:r><w:del><w:r><w:delText>10</w:delText></w:r></w:del><w:ins><w:r><w:t>20</w:t><w:tab/><w:t>USD</w:t></w:r></w:ins></w:p>
			<w:p/>
			<w:p><w:pPr><w:numPr><w:ilvl w:val="1"/><w:numId w:val="1"/></w:numPr></w:pPr><w:r><w:t>Nested item</w:t></w:r></w:p>
			<w:tbl><w:tr><w:tc><w:p><w:r><w:t>Name</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>a|b</w:t></w:r></w:p><w:p><w:r><w:t>c</w:t></w:r></w:p></w:tc></w:tr>
				<w:tr><w:tc><w:tbl><w:tr><w:tc><w:p><w:r><w:t>inner</w:t></w:r></w:p></w:tc></w:tr></w:tbl><w:p/></w:tc><w:tc><w:p/></w:tc></w:tr></w:tbl>
			<w:p><w:r><mc:AlternateContent><mc:Choice><w:txbxContent><w:p><w:r><w:t>In a box</w:t></w:r></w:p></w:txbxContent></mc:Choice><mc:Fallback><w:p><w:r><w:t>In a box</w:t></w:r></w:p></mc:Fallback></mc:AlternateContent></w:r><w:r><w:t>Around it</w:t></w:r><w:r><w:drawing><a:blip/></w:drawing></w:r></w:p>
		</w:body></w:document>`,
	})
	got, err := Paragraphs(context.Background(), name)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"## Scope", "Pay 20\tUSD", "  - Nested item", `| Name | a\|b c |`, `| \| inner \| |  |`, "In a box", "Around it[image]",
		"--- Footnotes ---", "See annex", "--- Page header ---", "ACME",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got:\n%s\n\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestWorkbook(t *testing.T) {
	name := writeArchive(t, map[string]string{
		"_rels/.rels": fmt.Sprintf(officeRels, "xl/workbook.xml"),
		"xl/workbook.xml": `<workbook xmlns:r="r"><sheets><sheet name="Sales" sheetId="1" r:id="rId7"/>
			<sheet name="Notes" sheetId="2" state="hidden" r:id="rId8"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<Relationships><Relationship Id="rId7" Type="http://x/worksheet" Target="worksheets/sheet1.xml"/>
			<Relationship Id="rId8" Type="http://x/worksheet" Target="/xl/worksheets/sheet2.xml"/>
			<Relationship Id="rId1" Type="http://x/sharedStrings" Target="SharedStrings.xml"/>
			<Relationship Id="rId2" Type="http://x/styles" Target="styles.xml"/></Relationships>`,
		"xl/sharedStrings.xml": `<sst><si><t>Plain</t></si><si><r><t>Two </t></r><r><t>formats</t></r><rPh><t>guide</t></rPh></si></sst>`,
		"xl/styles.xml": `<styleSheet><numFmts><numFmt numFmtId="164" formatCode="[$-240A]d &quot;de&quot; mmmm;@"/><numFmt numFmtId="165" formatCode="[h]:mm:ss"/>
			<numFmt numFmtId="166" formatCode="&quot;days&quot; #,##0\d"/></numFmts><cellStyleXfs><xf numFmtId="14"/></cellStyleXfs>
			<cellXfs><xf numFmtId="0"/><xf numFmtId="14"/><xf numFmtId="164"/><xf numFmtId="165"/><xf numFmtId="10"/><xf numFmtId="22"/><xf numFmtId="20"/><xf numFmtId="166"/></cellXfs></styleSheet>`,
		"xl/worksheets/sheet1.xml": `<worksheet><sheetData>
			<row r="2"><c r="A2" t="s"><v>0</v></c><c r="C2" t="s"><v>1</v></c><c r="AB2" t="inlineStr"><is><t>Inline</t></is></c></row>
			<row r="3"><c r="A3" s="1"/></row>
			<row r="5"><c s="1"><v>46382</v></c><c s="2"><v>46382</v></c><c s="3"><v>1.5</v></c><c s="4"><v>0.19</v></c><c s="5"><v>46382.71527777778</v></c><c s="6"><v>0.375</v></c><c s="7"><v>3</v></c></row>
			<row><c><v>0.30000000000000004</v></c><c><v>573001234567</v></c><c t="b"><v>1</v></c><c t="e"><v>#N/A</v></c><c><f>SUM(A1:A2)</f><v>7</v></c><c><f>SUM(A1:A2)</f><v></v></c><c t="str"><f>A1</f><v>text</v></c><c t="s"><v>99</v></c></row>
		</sheetData></worksheet>`,
		"xl/worksheets/sheet2.xml": `<worksheet><sheetData/></worksheet>`,
	})
	workbook, err := OpenWorkbook(context.Background(), name)
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	if len(workbook.Sheets) != 2 || workbook.Sheets[0].Hidden || !workbook.Sheets[1].Hidden {
		t.Fatalf("sheets = %+v", workbook.Sheets)
	}
	var got []string
	if err := workbook.Rows(context.Background(), workbook.Sheets[0], func(row int, cells []Cell) error {
		line := fmt.Sprint(row)
		for _, cell := range cells {
			line += fmt.Sprintf(" %s=%s", ColumnName(cell.Column), cell.Text)
		}
		got = append(got, line)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"2 A=Plain C=Two formats AB=Inline",
		"5 A=2026-12-26 B=2026-12-26 C=36:00:00 D=19% E=2026-12-26 17:10 F=9:00:00 G=3",
		"6 A=0.3 B=573001234567 C=TRUE D=#N/A E=7 F==SUM(A1:A2) G=text",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got:\n%s\n\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if err := workbook.Rows(context.Background(), workbook.Sheets[1], func(int, []Cell) error { t.Error("empty sheet has rows"); return nil }); err != nil {
		t.Error(err)
	}
}

func TestOldDates(t *testing.T) {
	for _, tt := range []struct {
		number   float64
		date1904 bool
		want     string
	}{{1, false, "1900-01-01"}, {59, false, "1900-02-28"}, {61, false, "1900-03-01"}, {0, true, "1904-01-01"}, {-5, false, "-5"}} {
		w := &Workbook{date1904: tt.date1904}
		if got := w.numberText(tt.number, numberFormat{date: true}); got != tt.want {
			t.Errorf("numberText(%v) = %q, want %q", tt.number, got, tt.want)
		}
	}
}

func TestInvalidFiles(t *testing.T) {
	encrypted := filepath.Join(t.TempDir(), "old.xls")
	if err := os.WriteFile(encrypted, append(slices.Clone(oleHeader), make([]byte, 600)...), 0600); err != nil {
		t.Fatal(err)
	}
	defer func(size uint64) { maxPartSize = size }(maxPartSize)
	maxPartSize = 1000

	for want, name := range map[string]string{
		"password-protected": encrypted,
		"not an Office file": writeArchive(t, map[string]string{"a.txt": "hello"}),
		"is missing":         writeArchive(t, map[string]string{"_rels/.rels": fmt.Sprintf(officeRels, "../../etc/passwd")}),
		"is damaged":         writeArchive(t, map[string]string{"_rels/.rels": fmt.Sprintf(officeRels, "d.xml"), "d.xml": "<a><b></a>"}),
		"too large":          writeArchive(t, map[string]string{"_rels/.rels": fmt.Sprintf(officeRels, "d.xml"), "d.xml": strings.Repeat(" ", 2000)}),
	} {
		if _, err := Paragraphs(context.Background(), name); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want %q", err, want)
		}
		if _, err := OpenWorkbook(context.Background(), name); err == nil {
			t.Errorf("%s: opened as a workbook", want)
		}
	}
}
