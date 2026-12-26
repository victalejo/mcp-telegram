package tools

import (
	"fmt"
	"strings"

	"github.com/gotd/td/tg"
)

// richMessageText flattens a rich message into Markdown-like plain text.
//
// Rich messages carry their content as a tree of page blocks. The official
// clients ignore the regular message text when a rich message is present, so
// this tree is the only reliable source of the content.
func richMessageText(msg tg.RichMessage) string {
	return blocksText(msg.Blocks)
}

func blocksText(blocks []tg.PageBlockClass) string {
	parts := make([]string, 0, len(blocks))
	for _, block := range blocks {
		if text := blockText(block); text != "" {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, "\n")
}

func blockText(block tg.PageBlockClass) string {
	switch b := block.(type) {
	case *tg.PageBlockTitle:
		return headingText(1, b.Text)
	case *tg.PageBlockHeader:
		return headingText(1, b.Text)
	case *tg.PageBlockSubheader:
		return headingText(2, b.Text)
	case *tg.PageBlockHeading1:
		return headingText(1, b.Text)
	case *tg.PageBlockHeading2:
		return headingText(2, b.Text)
	case *tg.PageBlockHeading3:
		return headingText(3, b.Text)
	case *tg.PageBlockHeading4:
		return headingText(4, b.Text)
	case *tg.PageBlockHeading5:
		return headingText(5, b.Text)
	case *tg.PageBlockHeading6:
		return headingText(6, b.Text)
	case *tg.PageBlockAuthorDate:
		return inlineText(b.Author)
	case *tg.PageBlockPreformatted:
		return fmt.Sprintf("```%s\n%s\n```", b.Language, inlineText(b.Text))
	case *tg.PageBlockMath:
		return "$$" + b.Source + "$$"
	case *tg.PageBlockDivider:
		return "---"
	case *tg.PageBlockAnchor:
		return ""
	case *tg.PageBlockList:
		return listText(b)
	case *tg.PageBlockOrderedList:
		return orderedListText(b)
	case *tg.PageBlockBlockquote:
		return quoteText(joinNonEmpty("\n", inlineText(b.Text), inlineText(b.Caption)))
	case *tg.PageBlockPullquote:
		return quoteText(joinNonEmpty("\n", inlineText(b.Text), inlineText(b.Caption)))
	case *tg.PageBlockBlockquoteBlocks:
		return quoteText(joinNonEmpty("\n", blocksText(b.Blocks), inlineText(b.Caption)))
	case *tg.PageBlockDetails:
		return joinNonEmpty("\n", inlineText(b.Title), blocksText(b.Blocks))
	case *tg.PageBlockTable:
		return tableText(b)
	case *tg.PageBlockPhoto:
		return captioned("photo", b.Caption)
	case *tg.PageBlockVideo:
		return captioned("video", b.Caption)
	case *tg.PageBlockAudio:
		return captioned("audio", b.Caption)
	case *tg.PageBlockDocument:
		return captioned("document", b.Caption)
	case *tg.PageBlockMap:
		return captioned("map", b.Caption)
	case *tg.PageBlockCover:
		return blockText(b.Cover)
	case *tg.PageBlockCollage:
		return joinNonEmpty("\n", blocksText(b.Items), inlineText(b.Caption.Text))
	case *tg.PageBlockSlideshow:
		return joinNonEmpty("\n", blocksText(b.Items), inlineText(b.Caption.Text))
	case *tg.PageBlockEmbed:
		return joinNonEmpty(" ", "[embed]", b.URL, inlineText(b.Caption.Text))
	case *tg.PageBlockEmbedPost:
		return joinNonEmpty("\n", joinNonEmpty(" ", "[post]", b.Author, b.URL), blocksText(b.Blocks))
	case *tg.PageBlockRelatedArticles:
		lines := []string{inlineText(b.Title)}
		for _, article := range b.Articles {
			lines = append(lines, "- "+joinNonEmpty(" ", article.Title, article.URL))
		}
		return joinNonEmpty("\n", lines...)
	case *tg.PageBlockButtonRow:
		buttons := make([]string, 0, len(b.Buttons))
		for _, button := range b.Buttons {
			buttons = append(buttons, buttonText(button.Text))
		}
		return strings.Join(buttons, " ")
	case nil:
		return ""
	}

	// The remaining text blocks (paragraph, footer, kicker, ...) need no markup.
	if b, ok := block.(interface{ GetText() tg.RichTextClass }); ok {
		return inlineText(b.GetText())
	}
	return "[unsupported block]"
}

func inlineText(text tg.RichTextClass) string {
	switch t := text.(type) {
	case nil:
		return ""
	case *tg.TextEmpty:
		return ""
	case *tg.TextPlain:
		return t.Text
	case *tg.TextConcat:
		var sb strings.Builder
		for _, part := range t.Texts {
			sb.WriteString(inlineText(part))
		}
		return sb.String()
	case *tg.TextURL:
		label := inlineText(t.Text)
		if label == "" || label == t.URL {
			return t.URL
		}
		return fmt.Sprintf("[%s](%s)", label, t.URL)
	case *tg.TextFixed:
		return "`" + inlineText(t.Text) + "`"
	case *tg.TextSpoiler:
		return "||" + inlineText(t.Text) + "||"
	case *tg.TextMath:
		return "$" + t.Source + "$"
	case *tg.TextCustomEmoji:
		return t.Alt
	case *tg.TextImage:
		return "[image]"
	case *tg.TextButton:
		return buttonText(t.Text)
	}

	// Purely visual styles (bold, italic, mentions, ...) are dropped, as they
	// are for regular messages.
	if t, ok := text.(interface{ GetText() tg.RichTextClass }); ok {
		return inlineText(t.GetText())
	}
	return ""
}

func headingText(level int, text tg.RichTextClass) string {
	content := inlineText(text)
	if content == "" {
		return ""
	}
	return strings.Repeat("#", level) + " " + content
}

func buttonText(text tg.RichTextClass) string {
	return "[button: " + inlineText(text) + "]"
}

func quoteText(text string) string {
	if text == "" {
		return ""
	}
	return "> " + strings.ReplaceAll(text, "\n", "\n> ")
}

func captioned(kind string, caption tg.PageCaption) string {
	return joinNonEmpty(" ", "["+kind+"]", inlineText(caption.Text))
}

func listText(list *tg.PageBlockList) string {
	lines := make([]string, 0, len(list.Items))
	for _, item := range list.Items {
		switch i := item.(type) {
		case *tg.PageListItemText:
			lines = append(lines, listItemText("-", i.Checkbox, i.Checked, inlineText(i.Text)))
		case *tg.PageListItemBlocks:
			lines = append(lines, listItemText("-", i.Checkbox, i.Checked, blocksText(i.Blocks)))
		}
	}
	return strings.Join(lines, "\n")
}

func orderedListText(list *tg.PageBlockOrderedList) string {
	start := 1
	if value, ok := list.GetStart(); ok {
		start = value
	}
	step := 1
	if list.Reversed {
		step = -1
	}

	lines := make([]string, 0, len(list.Items))
	for index, item := range list.Items {
		marker := fmt.Sprintf("%d.", start+index*step)
		switch i := item.(type) {
		case *tg.PageListOrderedItemText:
			if i.Num != "" {
				marker = strings.TrimSuffix(i.Num, ".") + "."
			}
			lines = append(lines, listItemText(marker, i.Checkbox, i.Checked, inlineText(i.Text)))
		case *tg.PageListOrderedItemBlocks:
			if i.Num != "" {
				marker = strings.TrimSuffix(i.Num, ".") + "."
			}
			lines = append(lines, listItemText(marker, i.Checkbox, i.Checked, blocksText(i.Blocks)))
		}
	}
	return strings.Join(lines, "\n")
}

func listItemText(marker string, checkbox, checked bool, text string) string {
	if checkbox {
		marker += " " + checkmark(checked)
	}
	return marker + " " + strings.ReplaceAll(text, "\n", "\n  ")
}

func checkmark(checked bool) string {
	if checked {
		return "[x]"
	}
	return "[ ]"
}

func tableText(table *tg.PageBlockTable) string {
	lines := []string{inlineText(table.Title)}
	for _, row := range table.Rows {
		cells := make([]string, 0, len(row.Cells))
		for _, cell := range row.Cells {
			cells = append(cells, inlineText(cell.Text))
		}
		lines = append(lines, "| "+strings.Join(cells, " | ")+" |")
	}
	return joinNonEmpty("\n", lines...)
}

func joinNonEmpty(sep string, parts ...string) string {
	kept := make([]string, 0, len(parts))
	for _, part := range parts {
		if part != "" {
			kept = append(kept, part)
		}
	}
	return strings.Join(kept, sep)
}
