package docs

import (
	"regexp"
	"strings"
)

// A table never shows a column no row fills: whatever renderer wrote the
// table, a column whose every body cell is empty is left out, its heading
// and its col with it.

var (
	tableRe  = regexp.MustCompile(`(?s)<table\b[^>]*>.*?</table>`)
	rowRe    = regexp.MustCompile(`(?s)<tr\b[^>]*>.*?</tr>`)
	cellRe   = regexp.MustCompile(`(?s)<(td|th)\b[^>]*>(.*?)</(?:td|th)>`)
	colRe    = regexp.MustCompile(`<col\b[^>]*>`)
	anyTagRe = regexp.MustCompile(`<[^>]*>`)
)

// dropEmptyColumns leaves out of every table in h the columns whose body
// cells are all empty. A table with a spanning cell or a nested table is
// left as it is.
func dropEmptyColumns(h string) string {
	if !strings.Contains(h, "<table") {
		return h
	}
	return tableRe.ReplaceAllStringFunc(h, func(t string) string {
		if strings.Contains(t, "colspan") || strings.Contains(t, "rowspan") || strings.Count(t, "<table") > 1 {
			return t
		}
		rows := rowRe.FindAllStringIndex(t, -1)
		if len(rows) == 0 {
			return t
		}
		width := -1
		filled := []bool{}
		body := 0
		for _, r := range rows {
			cells := cellRe.FindAllStringSubmatch(t[r[0]:r[1]], -1)
			if width == -1 {
				width = len(cells)
				filled = make([]bool, width)
			}
			if len(cells) != width {
				return t
			}
			if cells[0][1] == "th" && strings.Contains(t[:r[0]], "<thead") && !strings.Contains(t[:r[0]], "</thead>") {
				continue
			}
			body++
			for i, c := range cells {
				if c[1] == "th" || strings.TrimSpace(anyTagRe.ReplaceAllString(c[2], "")) != "" || strings.Contains(c[2], "<img") || strings.Contains(c[2], "<svg") {
					filled[i] = true
				}
			}
		}
		drop := 0
		for _, f := range filled {
			if !f {
				drop++
			}
		}
		if body == 0 || drop == 0 || drop == width {
			return t
		}
		var b strings.Builder
		last := 0
		for _, r := range rows {
			b.WriteString(t[last:r[0]])
			row := t[r[0]:r[1]]
			i := 0
			b.WriteString(cellRe.ReplaceAllStringFunc(row, func(c string) string {
				keep := filled[i]
				i++
				if keep {
					return c
				}
				return ""
			}))
			last = r[1]
		}
		b.WriteString(t[last:])
		out := b.String()
		if cols := colRe.FindAllStringIndex(out, -1); len(cols) == width {
			var cb strings.Builder
			last = 0
			for i, c := range cols {
				cb.WriteString(out[last:c[0]])
				if filled[i] {
					cb.WriteString(out[c[0]:c[1]])
				}
				last = c[1]
			}
			cb.WriteString(out[last:])
			out = cb.String()
		}
		return out
	})
}
