package officefile

import (
	"context"
	"encoding/xml"
	"strconv"
	"strings"
)

// Paragraphs returns the text of a Word file: one item for each paragraph and
// table row that is not empty. Headings start with #, and list items with a
// dash. Notes, comments, headers and footers come after the text.
func Paragraphs(ctx context.Context, name string) ([]string, error) {
	a, err := openArchive(name)
	if err != nil {
		return nil, err
	}
	defer a.Close()
	document, err := a.mainPart(ctx)
	if err != nil {
		return nil, err
	}
	rels, err := a.relationships(ctx, document)
	if err != nil {
		return nil, err
	}
	prefixes, err := a.stylePrefixes(ctx, findPart(rels, "styles"))
	if err != nil {
		return nil, err
	}
	result, err := a.paragraphs(ctx, document, prefixes)
	if err != nil {
		return nil, err
	}

	seen := make(map[string]bool)
	for _, extra := range []struct{ kind, title string }{
		{"footnotes", "Footnotes"}, {"endnotes", "Endnotes"}, {"comments", "Comments"}, {"header", "Page header"}, {"footer", "Page footer"},
	} {
		for _, rel := range rels {
			if rel.kind != extra.kind {
				continue
			}
			lines, err := a.paragraphs(ctx, rel.target, prefixes)
			if err != nil {
				return nil, err
			}
			// Each section of a document usually repeats the same header.
			key := extra.kind + strings.Join(lines, "\n")
			if len(lines) == 0 || seen[key] {
				continue
			}
			seen[key] = true
			result = append(append(result, "--- "+extra.title+" ---"), lines...)
		}
	}
	return result, nil
}

// stylePrefixes returns what goes before the paragraphs of each style. The IDs
// of the styles depend on the language of Word, but their names do not.
func (a *archive) stylePrefixes(ctx context.Context, name string) (map[string]string, error) {
	prefixes := make(map[string]string)
	if name == "" {
		return prefixes, nil
	}
	id := ""
	err := a.walk(ctx, name, func(token xml.Token) error {
		element, ok := token.(xml.StartElement)
		if !ok {
			return nil
		}
		switch element.Name.Local {
		case "style":
			id = attribute(element, "styleId")
		case "name":
			style := strings.ToLower(attribute(element, "val"))
			if level, err := strconv.Atoi(strings.TrimPrefix(style, "heading ")); err == nil && level >= 1 && level <= 9 {
				prefixes[id] = strings.Repeat("#", level) + " "
			} else if style == "title" {
				prefixes[id] = "# "
			} else if strings.HasPrefix(style, "list bullet") || strings.HasPrefix(style, "list number") {
				prefixes[id] = "- "
			}
		}
		return nil
	})
	return prefixes, err
}

type paragraph struct {
	prefix string
	text   strings.Builder
}

type table struct {
	row  []string
	cell []string
}

// paragraphs reads a part with text. Paragraphs can be inside others, in text
// boxes, and tables can be inside the cells of others.
func (a *archive) paragraphs(ctx context.Context, name string, prefixes map[string]string) ([]string, error) {
	var (
		result     []string
		open       []*paragraph
		tables     []*table
		skipped    int // Depth inside an element to ignore.
		properties int // Depth inside the properties of a paragraph.
		inText     bool
	)
	add := func(line string) {
		if strings.TrimSpace(line) == "" {
			return
		}
		if len(tables) > 0 {
			current := tables[len(tables)-1]
			current.cell = append(current.cell, line)
			return
		}
		result = append(result, line)
	}
	write := func(text string) {
		if len(open) > 0 && properties == 0 {
			open[len(open)-1].text.WriteString(text)
		}
	}

	err := a.walk(ctx, name, func(token xml.Token) error {
		switch token := token.(type) {
		case xml.StartElement:
			if skipped > 0 {
				skipped++
				return nil
			}
			switch token.Name.Local {
			// Copies for old programs, and what tracked changes removed.
			case "Fallback", "pPrChange", "rPrChange", "moveFrom", "del":
				skipped = 1
			case "p":
				open = append(open, &paragraph{})
			case "pPr":
				properties++
			case "pStyle":
				if len(open) > 0 {
					open[len(open)-1].prefix = prefixes[attribute(token, "val")]
				}
			case "ilvl":
				if len(open) > 0 && !strings.HasPrefix(open[len(open)-1].prefix, "#") {
					level, _ := strconv.Atoi(attribute(token, "val"))
					open[len(open)-1].prefix = strings.Repeat("  ", max(0, min(level, 8))) + "- "
				}
			case "t":
				inText = true
			case "tab":
				write("\t")
			case "br", "cr":
				write("\n")
			case "noBreakHyphen":
				write("-")
			case "blip", "imagedata":
				write("[image]")
			case "tbl":
				tables = append(tables, &table{})
			case "tr":
				if len(tables) > 0 {
					tables[len(tables)-1].row = nil
				}
			case "tc":
				if len(tables) > 0 {
					tables[len(tables)-1].cell = nil
				}
			}

		case xml.CharData:
			if inText && skipped == 0 {
				write(string(token))
			}

		case xml.EndElement:
			if skipped > 0 {
				skipped--
				return nil
			}
			switch token.Name.Local {
			case "t":
				inText = false
			case "pPr":
				properties--
			case "p":
				if len(open) > 0 {
					done := open[len(open)-1]
					open = open[:len(open)-1]
					if text := strings.TrimSpace(done.text.String()); text != "" {
						add(done.prefix + text)
					}
				}
			case "tc":
				if len(tables) > 0 {
					current := tables[len(tables)-1]
					current.row = append(current.row, strings.Join(current.cell, " "))
				}
			case "tr":
				if len(tables) > 0 {
					row := tables[len(tables)-1].row
					if strings.Join(row, "") == "" {
						return nil
					}
					// The row belongs to whatever contains the table.
					inner := tables[len(tables)-1]
					tables = tables[:len(tables)-1]
					add(TableRow(row))
					tables = append(tables, inner)
				}
			case "tbl":
				if len(tables) > 0 {
					tables = tables[:len(tables)-1]
				}
			}
		}
		return nil
	})
	return result, err
}

// TableRow writes the cells of a table in a single line.
func TableRow(cells []string) string {
	clean := make([]string, len(cells))
	for i, cell := range cells {
		clean[i] = strings.ReplaceAll(strings.Join(strings.Fields(cell), " "), "|", `\|`)
	}
	return "| " + strings.Join(clean, " | ") + " |"
}
