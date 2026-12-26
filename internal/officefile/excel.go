package officefile

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

const maxColumns = 16384

// Workbook is an open Excel file.
type Workbook struct {
	Sheets []Sheet

	archive  *archive
	strings  []string
	formats  []numberFormat // By cell style.
	date1904 bool
}

type Sheet struct {
	Name   string
	Hidden bool
	part   string
}

type Cell struct {
	Column int // The first column is 1.
	Text   string
}

type numberFormat struct {
	percent, date, clock, elapsed bool
}

func OpenWorkbook(ctx context.Context, name string) (_ *Workbook, err error) {
	a, err := openArchive(name)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			a.Close()
		}
	}()
	main, err := a.mainPart(ctx)
	if err != nil {
		return nil, err
	}
	rels, err := a.relationships(ctx, main)
	if err != nil {
		return nil, err
	}
	targets := make(map[string]string, len(rels))
	for _, rel := range rels {
		targets[rel.id] = rel.target
	}

	w := &Workbook{archive: a}
	err = a.walk(ctx, main, func(token xml.Token) error {
		element, ok := token.(xml.StartElement)
		if !ok {
			return nil
		}
		switch element.Name.Local {
		case "workbookPr":
			w.date1904 = isTrue(attribute(element, "date1904"))
		case "sheet":
			state := attribute(element, "state")
			w.Sheets = append(w.Sheets, Sheet{
				Name:   attribute(element, "name"),
				Hidden: state == "hidden" || state == "veryHidden",
				part:   targets[attribute(element, "id")],
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(w.Sheets) == 0 {
		return nil, errors.New("the file has no sheets")
	}
	if part := findPart(rels, "sharedStrings"); part != "" {
		if err := w.readStrings(ctx, part); err != nil {
			return nil, err
		}
	}
	if part := findPart(rels, "styles"); part != "" {
		if err := w.readFormats(ctx, part); err != nil {
			return nil, err
		}
	}
	return w, nil
}

func (w *Workbook) Close() error { return w.archive.Close() }

// readStrings reads the texts of the cells, which are stored once in a list.
func (w *Workbook) readStrings(ctx context.Context, part string) error {
	var text richText
	return w.archive.walk(ctx, part, func(token xml.Token) error {
		text.visit(token)
		if end, ok := token.(xml.EndElement); ok && end.Name.Local == "si" {
			w.strings = append(w.strings, text.take())
		}
		return nil
	})
}

// richText joins the parts of a text with several formats, without the guides
// to pronounce it that Japanese files include.
type richText struct {
	text     strings.Builder
	inText   bool
	phonetic bool
}

func (r *richText) visit(token xml.Token) {
	switch token := token.(type) {
	case xml.StartElement:
		switch token.Name.Local {
		case "t":
			r.inText = true
		case "rPh":
			r.phonetic = true
		}
	case xml.EndElement:
		switch token.Name.Local {
		case "t":
			r.inText = false
		case "rPh":
			r.phonetic = false
		}
	case xml.CharData:
		if r.inText && !r.phonetic {
			r.text.Write(token)
		}
	}
}

func (r *richText) take() string {
	text := strings.ReplaceAll(r.text.String(), "_x000D_", "")
	r.text.Reset()
	return text
}

func (w *Workbook) readFormats(ctx context.Context, part string) error {
	custom := make(map[int]string)
	inCellFormats := false
	return w.archive.walk(ctx, part, func(token xml.Token) error {
		switch token := token.(type) {
		case xml.StartElement:
			id, _ := strconv.Atoi(attribute(token, "numFmtId"))
			switch token.Name.Local {
			case "numFmt":
				custom[id] = attribute(token, "formatCode")
			case "cellXfs":
				inCellFormats = true
			case "xf":
				if !inCellFormats {
					return nil
				}
				if code, ok := custom[id]; ok {
					w.formats = append(w.formats, parseFormat(code))
				} else {
					w.formats = append(w.formats, builtinFormat(id))
				}
			}
		case xml.EndElement:
			if token.Name.Local == "cellXfs" {
				inCellFormats = false
			}
		}
		return nil
	})
}

// builtinFormat returns the formats that files refer to without defining them.
func builtinFormat(id int) numberFormat {
	switch {
	case id == 9 || id == 10:
		return numberFormat{percent: true}
	case id >= 14 && id <= 17, id >= 27 && id <= 31, id == 36, id >= 50 && id <= 58:
		return numberFormat{date: true}
	case id >= 18 && id <= 21, id >= 32 && id <= 35, id == 45, id == 47:
		return numberFormat{clock: true}
	case id == 22:
		return numberFormat{date: true, clock: true}
	case id == 46:
		return numberFormat{clock: true, elapsed: true}
	}
	return numberFormat{}
}

// parseFormat finds out whether a format such as dd/mm/yyyy or 0.00% shows a
// date, a time or a percentage.
func parseFormat(code string) numberFormat {
	var format numberFormat
	if strings.EqualFold(code, "General") {
		return format
	}
	months := false
	runes := []rune(strings.ToLower(code))
	for i := 0; i < len(runes); i++ {
		switch runes[i] {
		case ';': // The other sections are for negative numbers and texts.
			i = len(runes)
		case '\\', '_', '*':
			i++
		case '"':
			for i++; i < len(runes) && runes[i] != '"'; i++ {
			}
		case '[':
			start := i + 1
			for i < len(runes) && runes[i] != ']' {
				i++
			}
			if inside := string(runes[start:min(i, len(runes))]); inside != "" && strings.Trim(inside, "hms") == "" {
				format.clock, format.elapsed = true, true
			}
		case '%':
			format.percent = true
		case 'y', 'd':
			format.date = true
		case 'h', 's':
			format.clock = true
		case 'm':
			months = true
		}
	}
	// An m alone is a month, but next to hours or seconds it means minutes.
	format.date = format.date || months && !format.clock
	return format
}

// Rows calls visit with each row that has content. The first row is 1.
func (w *Workbook) Rows(ctx context.Context, sheet Sheet, visit func(row int, cells []Cell) error) error {
	if sheet.part == "" {
		return errors.New("the file is damaged: the sheet has no content")
	}
	var (
		row, column                int
		cells                      []Cell
		kind, value, formula       string
		style                      int
		inCell, inValue, inFormula bool
		hasFormula                 bool
		text                       richText
	)
	return w.archive.walk(ctx, sheet.part, func(token xml.Token) error {
		if inCell {
			text.visit(token)
		}
		switch token := token.(type) {
		case xml.StartElement:
			switch token.Name.Local {
			case "row":
				row++
				if number, err := strconv.Atoi(attribute(token, "r")); err == nil && number > 0 {
					row = number
				}
				column, cells = 0, nil
			case "c":
				column++
				if number := columnNumber(attribute(token, "r")); number > 0 {
					column = number
				}
				kind, value, formula = attribute(token, "t"), "", ""
				style, _ = strconv.Atoi(attribute(token, "s"))
				inCell, hasFormula = true, false
			case "v":
				inValue = inCell
			case "f":
				inFormula, hasFormula = inCell, inCell
			}
		case xml.CharData:
			if inValue {
				value += string(token)
			} else if inFormula {
				formula += string(token)
			}
		case xml.EndElement:
			switch token.Name.Local {
			case "v":
				inValue = false
			case "f":
				inFormula = false
			case "c":
				inCell = false
				content := text.take()
				if kind != "inlineStr" {
					content = w.cellText(kind, value, style)
				}
				// Programs that do not calculate leave formulas without a result.
				if content == "" && hasFormula && kind != "str" {
					content = "=" + formula
				}
				if strings.TrimSpace(content) != "" && column <= maxColumns {
					cells = append(cells, Cell{Column: column, Text: content})
				}
			case "row":
				if len(cells) > 0 {
					return visit(row, cells)
				}
			}
		}
		return nil
	})
}

func (w *Workbook) cellText(kind, value string, style int) string {
	switch kind {
	case "s":
		index, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || index < 0 || index >= len(w.strings) {
			return ""
		}
		return w.strings[index]
	case "b":
		if isTrue(value) {
			return "TRUE"
		}
		return "FALSE"
	case "", "n":
		number, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
		if err != nil {
			return value
		}
		var format numberFormat
		if style >= 0 && style < len(w.formats) {
			format = w.formats[style]
		}
		return w.numberText(number, format)
	default: // Texts of formulas, errors and ISO dates.
		return strings.ReplaceAll(value, "_x000D_", "")
	}
}

func (w *Workbook) numberText(number float64, format numberFormat) string {
	const lastDay = 2958466 // The day after December 31, 9999.
	switch {
	case (format.date || format.clock) && number >= 0 && number < lastDay:
		return w.dateText(number, format)
	case format.percent:
		return plainNumber(number*100) + "%"
	}
	return plainNumber(number)
}

// dateText writes a date, which is stored as a number of days.
func (w *Workbook) dateText(number float64, format numberFormat) string {
	seconds := int64(math.Round(number * 24 * 60 * 60))
	if format.elapsed || format.clock && !format.date && number < 1 {
		return fmt.Sprintf("%d:%02d:%02d", seconds/3600, seconds/60%60, seconds%60)
	}
	start := time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)
	if w.date1904 {
		start = time.Date(1904, 1, 1, 0, 0, 0, 0, time.UTC)
	} else if number < 60 {
		// Excel believes that 1900 was a leap year.
		start = start.AddDate(0, 0, 1)
	}
	date := start.AddDate(0, 0, int(seconds/86400)).Add(time.Duration(seconds%86400) * time.Second)
	switch {
	case seconds%86400 == 0 && format.date:
		return date.Format("2006-01-02")
	case date.Second() == 0:
		return date.Format("2006-01-02 15:04")
	}
	return date.Format("2006-01-02 15:04:05")
}

// plainNumber writes a number with the 15 digits that Excel works with, which
// removes endings such as 0.30000000000000004.
func plainNumber(number float64) string {
	rounded, err := strconv.ParseFloat(strconv.FormatFloat(number, 'g', 15, 64), 64)
	if err != nil || math.Abs(rounded) >= 1e21 {
		return strconv.FormatFloat(number, 'g', 15, 64)
	}
	return strconv.FormatFloat(rounded, 'f', -1, 64)
}

// columnNumber returns the column of a reference such as AB12.
func columnNumber(reference string) int {
	number := 0
	for _, r := range reference {
		if r < 'A' || r > 'Z' || number > maxColumns {
			break
		}
		number = number*26 + int(r-'A') + 1
	}
	return number
}

// ColumnName returns the letters of a column. The first column is 1.
func ColumnName(column int) string {
	name := ""
	for ; column > 0; column = (column - 1) / 26 {
		name = string(rune('A'+(column-1)%26)) + name
	}
	return name
}

func isTrue(value string) bool { return value == "1" || value == "true" }
