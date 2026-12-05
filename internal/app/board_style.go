package app

import (
	"math"

	"github.com/egoist/mygo/ui"
)

// boardPattern is what a whiteboard's background is drawn with.
type boardPattern uint8

const (
	boardPlain boardPattern = iota
	boardGrid
	boardDots
)

// boardTheme is the paper color under a board's content.
type boardTheme uint8

const (
	boardWhite boardTheme = iota
	boardWarm
	boardTransparent
)

// boardBackground is a board's paper: a pattern and a color, chosen from
// the board's own background panel and kept with the project.
type boardBackground struct {
	Pattern boardPattern `json:"pattern"`
	Theme   boardTheme   `json:"theme"`
}

const boardPatternCell = 24

var (
	boardPaperWhite = ui.RGB(255, 255, 255)
	boardPaperWarm  = ui.RGB(243, 236, 205)
	boardGridInk    = ui.RGBA(15, 23, 42, 0.09)
	boardGridWarm   = ui.RGBA(116, 96, 38, 0.18)
	boardGridClear  = ui.RGBA(0, 0, 0, 0.13)
	boardCheckerA   = ui.RGB(244, 245, 247)
	boardCheckerB   = ui.RGB(229, 232, 237)
)

// fillColor returns the paper color, or false for a transparent board.
func (b boardBackground) fillColor() (ui.Color, bool) {
	switch b.Theme {
	case boardWarm:
		return boardPaperWarm, true
	case boardTransparent:
		return ui.Color{}, false
	default:
		return boardPaperWhite, true
	}
}

func (b boardBackground) inkColor() ui.Color {
	switch b.Theme {
	case boardWarm:
		return boardGridWarm
	case boardTransparent:
		return boardGridClear
	default:
		return boardGridInk
	}
}

func (b boardBackground) patternLabel() string {
	switch b.Pattern {
	case boardGrid:
		return "方格"
	case boardDots:
		return "点阵"
	}
	return "空白"
}

func (b boardBackground) themeLabel() string {
	switch b.Theme {
	case boardWarm:
		return "护眼黄"
	case boardTransparent:
		return "透明"
	}
	return "白色"
}

func validBoardBackground(bg *boardBackground) bool {
	return bg == nil || (bg.Pattern <= boardDots && bg.Theme <= boardTransparent)
}

// paintBoardBackground draws a board's paper in project points: the color
// over the whole board, and the pattern over the part on show. checker draws
// the transparency checker for a window, which an export leaves out.
func paintBoardBackground(p *ui.Painter, board, visible box, bg boardBackground, checker bool) {
	area := visible.intersected(board)
	if c, ok := bg.fillColor(); ok {
		p.Fill(board.rect(), c, 0)
	} else if checker {
		paintBoardChecker(p, area)
	}
	if area.empty() {
		return
	}
	ink := bg.inkColor()
	switch bg.Pattern {
	case boardGrid:
		paintBoardLines(p, area, ink)
	case boardDots:
		paintBoardDots(p, area, ink)
	}
}

// paintBoardChecker draws the light checker that stands for a transparent
// board in a window.
func paintBoardChecker(p *ui.Painter, area box) {
	if area.empty() {
		return
	}
	const cell = 16
	p.Fill(area.rect(), boardCheckerA, 0)
	startX := float32(math.Floor(float64(area.X/cell))) * cell
	startY := float32(math.Floor(float64(area.Y/cell))) * cell
	for row, top := 0, startY; top < area.maxY(); row, top = row+1, top+cell {
		if top < area.Y {
			continue
		}
		for col, left := 0, startX; left < area.maxX(); col, left = col+1, left+cell {
			if left < area.X || (row+col)%2 == 0 {
				continue
			}
			p.Fill(box{X: left, Y: top, W: min(cell, area.maxX()-left), H: min(cell, area.maxY()-top)}.rect(), boardCheckerB, 0)
		}
	}
}

// paintBoardLines draws the square grid of a board.
func paintBoardLines(p *ui.Painter, area box, ink ui.Color) {
	start := float32(math.Floor(float64(area.X/boardPatternCell))) * boardPatternCell
	for x := start; x <= area.maxX(); x += boardPatternCell {
		if x < area.X {
			continue
		}
		p.Fill(ui.Rect{X: x, Y: area.Y, W: 1.25, H: area.H}, ink, 0)
	}
	start = float32(math.Floor(float64(area.Y/boardPatternCell))) * boardPatternCell
	for y := start; y <= area.maxY(); y += boardPatternCell {
		if y < area.Y {
			continue
		}
		p.Fill(ui.Rect{X: area.X, Y: y, W: area.W, H: 1.25}, ink, 0)
	}
}

// paintBoardDots draws the dot grid of a board.
func paintBoardDots(p *ui.Painter, area box, ink ui.Color) {
	const dot = 3.0
	startX := float32(math.Floor(float64(area.X/boardPatternCell))) * boardPatternCell
	startY := float32(math.Floor(float64(area.Y/boardPatternCell))) * boardPatternCell
	for y := startY; y <= area.maxY(); y += boardPatternCell {
		if y < area.Y {
			continue
		}
		for x := startX; x <= area.maxX(); x += boardPatternCell {
			if x < area.X {
				continue
			}
			p.Fill(ui.Rect{X: x - dot/2, Y: y - dot/2, W: dot, H: dot}, ink, dot/2)
		}
	}
}

// buildBoardStyle draws the whiteboard's background panel: a small button
// at the top left, and the patterns and paper colors it opens.
func (o *overlay) buildBoardStyle(c *ui.Context) {
	if o.sess.project == nil || o.sess.project.Background == nil {
		return
	}
	bg := o.sess.project.Background
	ui.Button(c.Key("board-background"), "背景").Absolute().Left(12).Bottom(12).Size(62, 28).KeepFocus().
		OnClick(func() {
			o.boardStyleOpen = !o.boardStyleOpen
			o.sess.refresh(nil)
		})
	if o.boardAwayFromContent() && o.text == nil {
		ui.PrimaryButton(c.Key("board-reveal"), "回到内容").Absolute().Left(max((o.area().W-100)/2, 84)).Bottom(12).Size(100, 28).
			KeepFocus().OnClick(func() {
			o.sess.revealContent(o)
			o.sess.refresh(nil)
		})
	}
	if !o.boardStyleOpen || o.text != nil {
		return
	}
	ui.Column(c.Key("board-background-panel")).Absolute().Left(12).Bottom(48).Width(252).Padding(12).Gap(8).
		Background(ui.RGBA(31, 34, 42, 0.97)).Radius(10).Border(1, ui.RGBA(255, 255, 255, 0.14)).
		Children(func() {
			ui.Text(c, "白板背景").Bold().TextColor(ui.RGBA(255, 255, 255, 0.96))
			ui.Text(c, "图案").FontSize(11).TextColor(ui.RGBA(255, 255, 255, 0.62))
			pattern := int(bg.Pattern)
			ui.Segmented(c.Key("board-pattern"), &pattern, "空白", "方格", "点阵").FillEqually().KeepFocus().
				OnChange(func() {
					bg.Pattern = boardPattern(pattern)
					o.sess.refresh(nil)
				})
			ui.Text(c, "底色").FontSize(11).TextColor(ui.RGBA(255, 255, 255, 0.62))
			theme := int(bg.Theme)
			ui.Segmented(c.Key("board-theme"), &theme, "白色", "护眼黄", "透明").FillEqually().KeepFocus().
				OnChange(func() {
					bg.Theme = boardTheme(theme)
					o.sess.refresh(nil)
				})
			label := "无限画布 · 复制与保存取内容最大范围"
			ui.Text(c, label).FontSize(10.5).TextColor(ui.RGBA(255, 255, 255, 0.45))
		})
}
