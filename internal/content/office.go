package content

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"strings"

	"snipaste/internal/contentnative"
	"snipaste/internal/ocr"
)

const (
	xmlHeader = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`
	contentNS = `http://schemas.openxmlformats.org/package/2006/content-types`
	packageNS = `http://schemas.openxmlformats.org/package/2006/relationships`
	officeRel = `http://schemas.openxmlformats.org/officeDocument/2006/relationships`
	sheetNS   = `http://schemas.openxmlformats.org/spreadsheetml/2006/main`
	wordNS    = `http://schemas.openxmlformats.org/wordprocessingml/2006/main`
	maxCells  = 100_000
)

func TableFromRows(rows [][]string) contentnative.Table {
	table := contentnative.Table{Rows: len(rows)}
	for row, cells := range rows {
		table.Columns = max(table.Columns, len(cells))
		for col, text := range cells {
			if text != "" {
				table.Cells = append(table.Cells, contentnative.Cell{Row: row, Column: col, RowSpan: 1, ColumnSpan: 1, Text: text})
			}
		}
	}
	return table
}

// TableFromStructured converts an ocr.StructuredTable (with row/column spans)
// into a contentnative.Table ready for Excel (.xlsx), HTML, Markdown, and TSV
// output on all platforms.
func TableFromStructured(src ocr.StructuredTable) contentnative.Table {
	table := contentnative.Table{Rows: src.Rows, Columns: src.Columns, Cells: make([]contentnative.Cell, 0, len(src.Cells))}
	for _, cell := range src.Cells {
		rs, cs := max(1, cell.RowSpan), max(1, cell.ColumnSpan)
		table.Cells = append(table.Cells, contentnative.Cell{
			Row:        cell.Row,
			Column:     cell.Column,
			RowSpan:    rs,
			ColumnSpan: cs,
			Text:       cell.Text,
		})
	}
	return table
}

// Markdown formats table as a GitHub-Flavored Markdown pipe table.
func Markdown(table contentnative.Table) string {
	if !validTableSize(table) {
		return ""
	}
	rows := make([][]string, table.Rows)
	for r := range rows {
		rows[r] = make([]string, table.Columns)
	}
	for _, cell := range table.Cells {
		if validCell(table, cell) {
			text := strings.ReplaceAll(strings.ReplaceAll(cell.Text, "\r\n", "\n"), "\n", "<br>")
			text = strings.ReplaceAll(text, "|", `\|`)
			rows[cell.Row][cell.Column] = text
		}
	}
	var out strings.Builder
	writeRow := func(cols []string) {
		out.WriteString("| ")
		for i, c := range cols {
			if i > 0 {
				out.WriteString(" | ")
			}
			out.WriteString(c)
		}
		out.WriteString(" |\n")
	}
	writeRow(rows[0])
	out.WriteString("|")
	for i := 0; i < table.Columns; i++ {
		out.WriteString(" --- |")
	}
	out.WriteByte('\n')
	for r := 1; r < len(rows); r++ {
		writeRow(rows[r])
	}
	return strings.TrimSuffix(out.String(), "\n")
}

// HTMLTable renders table as an HTML <table> preserving rowspan and colspan so
// pasting into Excel, Numbers, Word, Feishu Docs, or Notion keeps full table
// structure on both macOS and Windows.
func HTMLTable(table contentnative.Table) string {
	if !validTableSize(table) {
		return ""
	}
	grid := make([]*contentnative.Cell, table.Rows*table.Columns)
	covered := make([]bool, len(grid))
	for i := range table.Cells {
		c := &table.Cells[i]
		if !validCell(table, *c) {
			continue
		}
		grid[c.Row*table.Columns+c.Column] = c
		for dr := 0; dr < c.RowSpan; dr++ {
			for dc := 0; dc < c.ColumnSpan; dc++ {
				if dr == 0 && dc == 0 {
					continue
				}
				covered[(c.Row+dr)*table.Columns+(c.Column+dc)] = true
			}
		}
	}
	var b strings.Builder
	b.WriteString("<table><tbody>")
	for r := 0; r < table.Rows; r++ {
		b.WriteString("<tr>")
		for c := 0; c < table.Columns; c++ {
			idx := r*table.Columns + c
			if covered[idx] {
				continue
			}
			cell := grid[idx]
			b.WriteString("<td")
			if cell != nil {
				if cell.RowSpan > 1 {
					fmt.Fprintf(&b, ` rowspan="%d"`, cell.RowSpan)
				}
				if cell.ColumnSpan > 1 {
					fmt.Fprintf(&b, ` colspan="%d"`, cell.ColumnSpan)
				}
			}
			b.WriteByte('>')
			if cell != nil && cell.Text != "" {
				escaped := html.EscapeString(cell.Text)
				escaped = strings.ReplaceAll(escaped, "\n", "<br>")
				b.WriteString(escaped)
			}
			b.WriteString("</td>")
		}
		b.WriteString("</tr>")
	}
	b.WriteString("</tbody></table>")
	return b.String()
}

func TSV(table contentnative.Table) string {
	if !validTableSize(table) {
		return ""
	}
	var text strings.Builder
	writer := csv.NewWriter(&text)
	writer.Comma = '\t'
	rows := make([][]string, table.Rows)
	for index := range rows {
		rows[index] = make([]string, table.Columns)
	}
	for _, cell := range table.Cells {
		if validCell(table, cell) {
			rows[cell.Row][cell.Column] = cell.Text
		}
	}
	_ = writer.WriteAll(rows)
	return strings.TrimSuffix(text.String(), "\n")
}

func ParseTSV(text string) (contentnative.Table, error) {
	if len(text) > 4<<20 || strings.TrimSpace(text) == "" {
		return contentnative.Table{}, errors.New("表格为空或文字超过 4 MiB")
	}
	reader := csv.NewReader(strings.NewReader(text))
	reader.Comma, reader.FieldsPerRecord = '\t', -1
	rows, err := reader.ReadAll()
	if err != nil {
		return contentnative.Table{}, errors.New("表格文本格式无效：请用制表符分列，含引号的单元格需要成对引用")
	}
	table := TableFromRows(rows)
	if !validTableSize(table) {
		return contentnative.Table{}, errors.New("表格超过可导出范围")
	}
	return table, nil
}

func validTableSize(table contentnative.Table) bool {
	return table.Rows > 0 && table.Rows <= 10000 && table.Columns > 0 && table.Columns <= 256 && table.Rows*table.Columns <= maxCells
}

func validCell(table contentnative.Table, cell contentnative.Cell) bool {
	return cell.Row >= 0 && cell.Row < table.Rows && cell.Column >= 0 && cell.Column < table.Columns &&
		cell.RowSpan > 0 && cell.RowSpan <= table.Rows-cell.Row && cell.ColumnSpan > 0 && cell.ColumnSpan <= table.Columns-cell.Column
}

func Excel(table contentnative.Table) ([]byte, error) {
	if !validTableSize(table) || len(table.Cells) == 0 || len(table.Cells) > maxCells {
		return nil, errors.New("表格为空或超过可导出范围")
	}
	grid := make([]*contentnative.Cell, table.Rows*table.Columns)
	occupied := make([]bool, len(grid))
	var merges []string
	for index := range table.Cells {
		cell := &table.Cells[index]
		if !validCell(table, *cell) {
			return nil, errors.New("表格包含越界单元格")
		}
		for row := cell.Row; row < cell.Row+cell.RowSpan; row++ {
			for col := cell.Column; col < cell.Column+cell.ColumnSpan; col++ {
				offset := row*table.Columns + col
				if occupied[offset] {
					return nil, errors.New("表格包含互相重叠的单元格")
				}
				occupied[offset] = true
			}
		}
		grid[cell.Row*table.Columns+cell.Column] = cell
		if cell.RowSpan > 1 || cell.ColumnSpan > 1 {
			merges = append(merges, cellRef(cell.Row, cell.Column)+":"+cellRef(cell.Row+cell.RowSpan-1, cell.Column+cell.ColumnSpan-1))
		}
	}
	var sheet strings.Builder
	fmt.Fprintf(&sheet, `<worksheet xmlns="%s"><dimension ref="A1:%s"/><sheetData>`, sheetNS, cellRef(table.Rows-1, table.Columns-1))
	for row := 0; row < table.Rows; row++ {
		fmt.Fprintf(&sheet, `<row r="%d">`, row+1)
		for col := 0; col < table.Columns; col++ {
			if cell := grid[row*table.Columns+col]; cell != nil {
				fmt.Fprintf(&sheet, `<c r="%s" t="inlineStr"><is><t xml:space="preserve">`, cellRef(row, col))
				_ = xml.EscapeText(&sheet, []byte(xmlText(cell.Text)))
				sheet.WriteString(`</t></is></c>`)
			}
		}
		sheet.WriteString(`</row>`)
	}
	sheet.WriteString(`</sheetData>`)
	if len(merges) > 0 {
		fmt.Fprintf(&sheet, `<mergeCells count="%d">`, len(merges))
		for _, merge := range merges {
			fmt.Fprintf(&sheet, `<mergeCell ref="%s"/>`, merge)
		}
		sheet.WriteString(`</mergeCells>`)
	}
	sheet.WriteString(`</worksheet>`)
	return officeArchive([]officePart{
		{"[Content_Types].xml", contentTypes(
			`<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>` +
				`<Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>`)},
		{"_rels/.rels", relationship("officeDocument", "xl/workbook.xml")},
		{"xl/workbook.xml", fmt.Sprintf(`<workbook xmlns="%s" xmlns:r="%s"><sheets><sheet name="识别表格" sheetId="1" r:id="rId1"/></sheets></workbook>`, sheetNS, officeRel)},
		{"xl/_rels/workbook.xml.rels", relationship("worksheet", "worksheets/sheet1.xml")},
		{"xl/worksheets/sheet1.xml", sheet.String()},
	})
}

func Word(text string) ([]byte, error) {
	if strings.TrimSpace(text) == "" || len(text) > 4<<20 {
		return nil, errors.New("文档为空或文字超过 4 MiB")
	}
	var doc strings.Builder
	fmt.Fprintf(&doc, `<w:document xmlns:w="%s"><w:body>`, wordNS)
	for line := range strings.SplitSeq(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		doc.WriteString(`<w:p><w:r>`)
		for index, fragment := range strings.Split(line, "\t") {
			if index > 0 {
				doc.WriteString(`<w:tab/>`)
			}
			doc.WriteString(`<w:t xml:space="preserve">`)
			_ = xml.EscapeText(&doc, []byte(xmlText(fragment)))
			doc.WriteString(`</w:t>`)
		}
		doc.WriteString(`</w:r></w:p>`)
	}
	doc.WriteString(`</w:body></w:document>`)
	return officeArchive([]officePart{
		{"[Content_Types].xml", contentTypes(`<Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/>`)},
		{"_rels/.rels", relationship("officeDocument", "word/document.xml")},
		{"word/document.xml", doc.String()},
	})
}

func cellRef(row, col int) string {
	var name string
	for number := col + 1; number > 0; number = (number - 1) / 26 {
		name = string(rune('A'+(number-1)%26)) + name
	}
	return fmt.Sprintf("%s%d", name, row+1)
}

func xmlText(text string) string {
	return strings.Map(func(char rune) rune {
		if char == '\t' || char == '\n' || char == '\r' || char >= 32 && char != '\ufffe' && char != '\uffff' {
			return char
		}
		return -1
	}, text)
}

func contentTypes(overrides string) string {
	return `<Types xmlns="` + contentNS + `"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
		`<Default Extension="xml" ContentType="application/xml"/>` + overrides + `</Types>`
}

func relationship(kind, target string) string {
	return fmt.Sprintf(`<Relationships xmlns="%s"><Relationship Id="rId1" Type="%s/%s" Target="%s"/></Relationships>`, packageNS, officeRel, kind, target)
}

type officePart struct{ name, body string }

func officeArchive(parts []officePart) ([]byte, error) {
	var data bytes.Buffer
	archive := zip.NewWriter(&data)
	for _, part := range parts {
		file, err := archive.Create(part.name)
		if err != nil {
			return nil, err
		}
		if _, err = fmt.Fprint(file, xmlHeader, part.body); err != nil {
			return nil, err
		}
	}
	if err := archive.Close(); err != nil {
		return nil, err
	}
	return data.Bytes(), nil
}
