package tools

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/Prgebish/mcp-telegram/internal/officefile"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	maxOfficeFileSize = 50 << 20
	maxSheetColumns   = 500
	officeTimeout     = time.Minute
)

func readWord(ctx context.Context, path, lines string) ([]mcp.Content, error) {
	ctx, cancel := context.WithTimeout(ctx, officeTimeout)
	defer cancel()
	first, last, err := parseLines(lines)
	if err != nil {
		return nil, err
	}
	paragraphs, err := officefile.Paragraphs(ctx, path)
	if err != nil {
		return nil, err
	}
	if len(paragraphs) == 0 {
		return textContent("[the document has no text]"), nil
	}
	if first > len(paragraphs) {
		return nil, fmt.Errorf("invalid lines: the document has %d", len(paragraphs))
	}
	last = min(last, len(paragraphs))
	text, shown := fitText(paragraphs[first-1:last], maxResultText)
	if next := first + shown; next <= len(paragraphs) {
		text += fmt.Sprintf("\n\n[Use lines=%d-%d to read more]", next, len(paragraphs))
	}
	return textContent(text), nil
}

// readExcel returns a table for each sheet, with the letters of the columns and
// the numbers of the rows as Excel shows them.
func readExcel(ctx context.Context, path, sheetName, lines string) ([]mcp.Content, error) {
	ctx, cancel := context.WithTimeout(ctx, officeTimeout)
	defer cancel()
	first, last, err := parseLines(lines)
	if err != nil {
		return nil, err
	}
	workbook, err := officefile.OpenWorkbook(ctx, path)
	if err != nil {
		return nil, err
	}
	defer workbook.Close()

	var sheets []officefile.Sheet
	var names []string
	hidden := false
	for _, sheet := range workbook.Sheets {
		name := fmt.Sprintf("%q", sheet.Name)
		if sheet.Hidden {
			name += " (hidden)"
			hidden = true
		}
		names = append(names, name)
		if sheet.Name == sheetName || sheetName == "" && !sheet.Hidden {
			sheets = append(sheets, sheet)
		}
	}
	if len(sheets) == 0 {
		return nil, fmt.Errorf("there is no sheet %q to show; the file has: %s", sheetName, strings.Join(names, ", "))
	}

	summary := "Sheets: " + strings.Join(names, ", ")
	if hidden && sheetName == "" {
		summary += "\n[Hidden sheets are left out, but can be read: use sheet with the name of one]"
	}
	content := textContent(summary)
	left := maxResultText
	for i, sheet := range sheets {
		if left <= 0 {
			var pending []string
			for _, sheet := range sheets[i:] {
				pending = append(pending, fmt.Sprintf("%q", sheet.Name))
			}
			content = append(content, textContent("[Not shown: "+strings.Join(pending, ", ")+". Use sheet to read them]")...)
			break
		}
		table, err := sheetTable(ctx, workbook, sheet, first, last, left)
		if err != nil {
			return nil, err
		}
		left -= len(table)
		content = append(content, textContent(table)...)
	}
	return content, nil
}

type sheetRow struct {
	number int
	cells  []officefile.Cell
}

func sheetTable(ctx context.Context, workbook *officefile.Workbook, sheet officefile.Sheet, first, last, limit int) (string, error) {
	var rows []sheetRow
	total, size, cut := 0, 0, false
	err := workbook.Rows(ctx, sheet, func(number int, cells []officefile.Cell) error {
		total = max(total, number)
		// What does not fit is still counted, to know where the sheet ends.
		if number < first || number > last {
			return nil
		}
		if size > limit {
			cut = true
			return nil
		}
		for _, cell := range cells {
			size += len(cell.Text)
		}
		rows = append(rows, sheetRow{number, cells})
		return nil
	})
	if err != nil {
		return "", err
	}
	title := fmt.Sprintf("--- Sheet %q: %d row(s) ---", sheet.Name, total)
	if len(rows) == 0 {
		return title + "\n[no data]", nil
	}

	// Columns without data in these rows are left out.
	var columns []int
	for _, row := range rows {
		for _, cell := range row.cells {
			columns = append(columns, cell.Column)
		}
	}
	slices.Sort(columns)
	columns = slices.Compact(columns)
	if len(columns) > maxSheetColumns {
		columns = columns[:maxSheetColumns]
		title += fmt.Sprintf("\n[Only the first %d columns with data are shown]", maxSheetColumns)
	}
	header := []string{"row"}
	for _, column := range columns {
		header = append(header, officefile.ColumnName(column))
	}

	// Tables with many empty cells are much longer than their data.
	var table []string
	for length := 0; len(table) < len(rows) && length <= limit; length += len(table[len(table)-1]) {
		row := rows[len(table)]
		line := make([]string, len(columns)+1)
		line[0] = fmt.Sprint(row.number)
		for _, cell := range row.cells {
			if i, ok := slices.BinarySearch(columns, cell.Column); ok {
				line[i+1] = cell.Text
			}
		}
		table = append(table, officefile.TableRow(line))
	}
	text, shown := fitText(table, limit)
	text = title + "\n" + officefile.TableRow(header) + "\n" + text
	if cut || shown < len(rows) {
		text += fmt.Sprintf("\n[Use sheet=%q and lines=%d-%d to read more]", sheet.Name, rows[shown-1].number+1, total)
	}
	return text, nil
}

// fitText joins the lines that fit in the limit and returns how many they are.
// There is always at least one, cut if necessary.
func fitText(lines []string, limit int) (string, int) {
	size := 0
	for i, line := range lines {
		size += len(line) + 1
		if size <= limit {
			continue
		}
		if i == 0 {
			return strings.ToValidUTF8(line[:max(0, min(limit, len(line)))], "") + "\n[the rest of this line is too long to show]", 1
		}
		return strings.Join(lines[:i], "\n"), i
	}
	return strings.Join(lines, "\n"), len(lines)
}

func parseLines(lines string) (first, last int, err error) {
	if lines == "" {
		return 1, math.MaxInt, nil
	}
	first, last, ok := parseRange(lines)
	if !ok {
		return 0, 0, errors.New("invalid lines: use a line or a range, such as 3 or 201-400")
	}
	return first, last, nil
}

func textContent(text string) []mcp.Content {
	return []mcp.Content{&mcp.TextContent{Text: text}}
}
