package content

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"io"
	"strings"
	"testing"

	"snipaste/internal/contentnative"
)

func archiveParts(t *testing.T, data []byte, err error) map[string]string {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	parts := make(map[string]string)
	for _, file := range archive.File {
		reader, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(reader)
		_ = reader.Close()
		if err != nil {
			t.Fatal(err)
		}
		decoder := xml.NewDecoder(bytes.NewReader(data))
		for {
			if _, err := decoder.Token(); err == io.EOF {
				break
			} else if err != nil {
				t.Fatalf("bad XML in %s: %v", file.Name, err)
			}
		}
		parts[file.Name] = string(data)
	}
	return parts
}

func TestExcelPreservesColumnsSpansAndLiteralValues(t *testing.T) {
	table := contentnative.Table{Rows: 4, Columns: 3, Cells: []contentnative.Cell{
		{RowSpan: 1, ColumnSpan: 3, Text: "报告 & 备注"},
		{Row: 1, RowSpan: 1, ColumnSpan: 1, Text: "0012"},
		{Row: 1, Column: 2, RowSpan: 1, ColumnSpan: 1, Text: "=1+1"},
		{Row: 3, Column: 2, RowSpan: 1, ColumnSpan: 1, Text: "tab\t&\nline"},
	}}
	original := TSV(table)
	roundtrip, err := ParseTSV(original)
	if err != nil || roundtrip.Rows != 4 || roundtrip.Columns != 3 || TSV(roundtrip) != original {
		t.Fatalf("TSV round-trip failed: %q, %+v, %v", original, roundtrip, err)
	}
	data, err := Excel(table)
	parts := archiveParts(t, data, err)
	sheet := parts["xl/worksheets/sheet1.xml"]
	for _, fragment := range []string{`ref="A1:C4"`, `<mergeCell ref="A1:C1"/>`, `r="C2" t="inlineStr"`, `>0012</t>`, `>=1+1</t>`, `报告 &amp; 备注`} {
		if !strings.Contains(sheet, fragment) {
			t.Fatalf("missing %q in worksheet: %s", fragment, sheet)
		}
	}
	if strings.Contains(sheet, "<f>") || !strings.Contains(parts["_rels/.rels"], `Target="xl/workbook.xml"`) {
		t.Fatalf("formula execution or missing workbook rel: %s", sheet)
	}
	table.Cells = append(table.Cells, contentnative.Cell{Column: 1, ColumnSpan: 1, RowSpan: 1, Text: "overlap"})
	if _, err := Excel(table); err == nil {
		t.Fatal("overlapping cells were accepted")
	}
}

func TestWordWritesEditableTextWithUnicodeAndTabs(t *testing.T) {
	data, err := Word("正文<&>\t123\n\n下一段\x00")
	parts := archiveParts(t, data, err)
	if doc := parts["word/document.xml"]; strings.Count(doc, "<w:p>") != 3 || !strings.Contains(doc, "正文&lt;&amp;&gt;") ||
		!strings.Contains(doc, "<w:tab/>") || !strings.Contains(doc, "下一段") || strings.Contains(doc, "\x00") {
		t.Fatalf("bad document: %s", doc)
	}
}

func TestFormula(t *testing.T) {
	result, err := LaTeX("β₁₂ + x² = √(α^12 + 4)\n∑_(i=1)^n i")
	if want := "\\beta _{12} + x^{2} = \\sqrt{\\alpha ^{12} + 4}\n\\sum _{i=1}^{n} i"; err != nil || result != want {
		t.Fatalf("got %q, %v; want %q", result, err, want)
	}
	if got := FormulaCandidates("Annual report\nx² + y² = 1\n含文字 x = 2\ny^("); got != "x² + y² = 1" {
		t.Fatalf("unexpected candidates: %q", got)
	}
	for _, text := range []string{"x^", `\input{file}`, "α^(y", "x = 表格"} {
		if _, err := LaTeX(text); err == nil {
			t.Fatalf("accepted invalid formula %q", text)
		}
	}
}

func TestTranslationValidatesSourceBeforeCallingSystem(t *testing.T) {
	for _, pair := range [][2]string{{"en-US", "en-US"}, {"", "ja-JP"}} {
		if _, err := Translate(context.Background(), "sample", pair[0], pair[1]); err == nil {
			t.Fatalf("accepted languages %v", pair)
		}
	}
}

func TestMarkdownAndHTMLTableOutput(t *testing.T) {
	table := contentnative.Table{Rows: 3, Columns: 3, Cells: []contentnative.Cell{
		{Row: 0, Column: 0, RowSpan: 1, ColumnSpan: 3, Text: "汇总 & 报表"},
		{Row: 1, Column: 0, RowSpan: 1, ColumnSpan: 1, Text: "字段|A"},
		{Row: 1, Column: 1, RowSpan: 1, ColumnSpan: 1, Text: "值"},
		{Row: 1, Column: 2, RowSpan: 1, ColumnSpan: 1, Text: "备注"},
		{Row: 2, Column: 0, RowSpan: 1, ColumnSpan: 1, Text: "第一行\n第二行"},
		{Row: 2, Column: 2, RowSpan: 1, ColumnSpan: 1, Text: "<ok>"},
	}}
	html := HTMLTable(table)
	for _, want := range []string{
		`<table><tbody>`,
		`<td colspan="3">汇总 &amp; 报表</td>`,
		`第一行<br>第二行`,
		`&lt;ok&gt;`,
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("HTMLTable missing %q: %s", want, html)
		}
	}
	md := Markdown(table)
	for _, want := range []string{
		`| 汇总 & 报表 |  |  |`,
		`| --- | --- | --- |`,
		`字段\|A`,
		`第一行<br>第二行`,
	} {
		if !strings.Contains(md, want) {
			t.Fatalf("Markdown missing %q:\n%s", want, md)
		}
	}
}
