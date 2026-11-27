package main

import (
	"sync"

	"github.com/egoist/mygo/ui"
)

// The icons of the app, drawn from Lucide's path data (ISC license): each is
// a line drawing in a 24×24 box, two units of stroke wide, which
// paintIcon scales into a button.
type icon uint8

const (
	iconSelect icon = iota
	iconRect
	iconEllipse
	iconArrow
	iconPen
	iconMarker
	iconText
	iconMosaic
	iconNumber
	iconEraser
	iconUndo
	iconRedo
	iconCopy
	iconSave
	iconPin
	iconRecognize
	iconClose
	iconRotate
	iconRounded
	iconSharp
	iconSnap
	iconSparkles
	iconLine
	iconPolyline
	iconBlur
	iconDimensions
	iconPrint
	iconCheck
	iconStar
	iconHeart
	iconWarning
	iconBubble
	iconWatermark
	iconPrivacy
	iconScroll
	iconCount
)

// iconData is the outline of each icon, as SVG path data in its 24×24 box,
// from https://lucide.dev — see lucide-static's ISC license.
var iconData = [iconCount]string{
	iconLine:       "M4 20L20 4",
	iconPolyline:   "M3 19L9 5L15 17L21 8",
	iconBlur:       "M12 3C9 7 5 11 5 15a7 7 0 0 0 14 0c0-4-4-8-7-12z M8 15h8 M10 18h4",
	iconDimensions: "M4 4h16v16H4z M8 4v4 M12 4v3 M16 4v4 M4 12h4 M4 16h3",
	iconPrint:      "M6 9V3h12v6 M6 17H3V9h18v8h-3 M6 14h12v7H6z M6 12h1",
	iconCheck:      "M4 12l5 5L20 6",
	iconStar:       "M12 2l3.1 6.3 6.9 1-5 4.9 1.2 6.8-6.2-3.2-6.2 3.2 1.2-6.8-5-4.9 6.9-1z",
	iconHeart:      "M12 21L4 13a5.7 5.7 0 1 1 8-8 5.7 5.7 0 1 1 8 8z",
	iconWarning:    "M12 3l10 17H2z M12 9v5 M12 17h.01",
	iconBubble:     "M3 5h18v12H10l-5 4v-4H3z M7 9h10 M7 13h7",
	iconWatermark:  "M8 3H4v18h16v-4 M8 16l3-8 3 8m-5-3h4 M19 4v6m-3-3h6",
	iconPrivacy:    "M12 21c-5-2-8-6-8-10V5l8-3 8 3v6c0 4-3 8-8 10z M9 10h6v5H9z M10 10V8a2 2 0 0 1 4 0v2",
	iconScroll:     "M4 4h16v16H4z M12 7v10 M9 10l3-3 3 3 M9 14l3 3 3-3",
	iconSelect:     "M4.037 4.688a.495.495 0 0 1 .651-.651l16 6.5a.5.5 0 0 1-.063.947l-6.124 1.58a2 2 0 0 0-1.438 1.435l-1.579 6.126a.5.5 0 0 1-.947.063z",                                                                                                                                                                                              // lucide/mouse-pointer-2
	iconRect:       "M 5 3 h 14 a 2 2 0 0 1 2 2 v 14 a 2 2 0 0 1 -2 2 h -14 a 2 2 0 0 1 -2 -2 v -14 a 2 2 0 0 1 2 -2 Z",                                                                                                                                                                                                                                 // lucide/square
	iconEllipse:    "M 2 12 a 10 10 0 1 0 20 0 a 10 10 0 1 0 -20 0 Z",                                                                                                                                                                                                                                                                                   // lucide/circle
	iconArrow:      "M13 5H19V11 M19 5L5 19",                                                                                                                                                                                                                                                                                                            // lucide/move-up-right
	iconPen:        "M21.174 6.812a1 1 0 0 0-3.986-3.987L3.842 16.174a2 2 0 0 0-.5.83l-1.321 4.352a.5.5 0 0 0 .623.622l4.353-1.32a2 2 0 0 0 .83-.497z M 15 5 l 4 4",                                                                                                                                                                                     // lucide/pencil
	iconMarker:     "M 9 11 l -6 6v3h9l3-3 M 22 12 l -4.6 4.6a2 2 0 0 1-2.8 0l-5.2-5.2a2 2 0 0 1 0-2.8L14 4",                                                                                                                                                                                                                                            // lucide/highlighter
	iconText:       "M12 4v16 M4 7V5a1 1 0 0 1 1-1h14a1 1 0 0 1 1 1v2 M9 20h6",                                                                                                                                                                                                                                                                          // lucide/type
	iconMosaic:     "M12 3v18 M3 12h18 M 5 3 h 14 a 2 2 0 0 1 2 2 v 14 a 2 2 0 0 1 -2 2 h -14 a 2 2 0 0 1 -2 -2 v -14 a 2 2 0 0 1 2 -2 Z",                                                                                                                                                                                                               // lucide/grid-2x2
	iconNumber:     "M11 5h10 M11 12h10 M11 19h10 M4 4h1v5 M4 9h2 M6.5 20H3.4c0-1 2.6-1.925 2.6-3.5a1.5 1.5 0 0 0-2.6-1.02",                                                                                                                                                                                                                             // lucide/list-ordered
	iconEraser:     "M21 21H8a2 2 0 0 1-1.42-.587l-3.994-3.999a2 2 0 0 1 0-2.828l10-10a2 2 0 0 1 2.829 0l5.999 6a2 2 0 0 1 0 2.828L12.834 21 M 5.082 11.09 l 8.828 8.828",                                                                                                                                                                               // lucide/eraser
	iconUndo:       "M9 14 4 9l5-5 M4 9h10.5a5.5 5.5 0 0 1 5.5 5.5a5.5 5.5 0 0 1-5.5 5.5H11",                                                                                                                                                                                                                                                            // lucide/undo-2
	iconRedo:       "M 15 14 l 5 -5 -5 -5 M20 9H9.5A5.5 5.5 0 0 0 4 14.5A5.5 5.5 0 0 0 9.5 20H13",                                                                                                                                                                                                                                                       // lucide/redo-2
	iconCopy:       "M 10 8 h 10 a 2 2 0 0 1 2 2 v 10 a 2 2 0 0 1 -2 2 h -10 a 2 2 0 0 1 -2 -2 v -10 a 2 2 0 0 1 2 -2 Z M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2",                                                                                                                                                                        // lucide/copy
	iconSave:       "M12 15V3 M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4 M 7 10 l 5 5 5 -5",                                                                                                                                                                                                                                                              // lucide/download
	iconPin:        "M12 17v5 M9 10.76a2 2 0 0 1-1.11 1.79l-1.78.9A2 2 0 0 0 5 15.24V16a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1v-.76a2 2 0 0 0-1.11-1.79l-1.78-.9A2 2 0 0 1 15 10.76V7a1 1 0 0 1 1-1 2 2 0 0 0 0-4H8a2 2 0 0 0 0 4 1 1 0 0 1 1 1z",                                                                                                               // lucide/pin
	iconRecognize:  "M3 7V5a2 2 0 0 1 2-2h2 M17 3h2a2 2 0 0 1 2 2v2 M21 17v2a2 2 0 0 1-2 2h-2 M7 21H5a2 2 0 0 1-2-2v-2 M7 8h8 M7 12h10 M7 16h6",                                                                                                                                                                                                         // lucide/scan-text
	iconClose:      "M18 6 6 18 M 6 6 l 12 12",                                                                                                                                                                                                                                                                                                          // lucide/x
	iconRotate:     "M21 12a9 9 0 1 1-9-9c2.52 0 4.93 1 6.74 2.74L21 8 M21 3v5h-5",                                                                                                                                                                                                                                                                      // lucide/rotate-cw
	iconRounded:    "M12 3c7.2 0 9 1.8 9 9s-1.8 9-9 9-9-1.8-9-9 1.8-9 9-9",                                                                                                                                                                                                                                                                              // lucide/squircle
	iconSharp:      "M 5 3 h 14 a 2 2 0 0 1 2 2 v 14 a 2 2 0 0 1 -2 2 h -14 a 2 2 0 0 1 -2 -2 v -14 a 2 2 0 0 1 2 -2 Z",                                                                                                                                                                                                                                 // lucide/square
	iconSnap:       "M 12 15 l 4 4 M2.352 10.648a1.205 1.205 0 0 0 0 1.704l2.296 2.296a1.205 1.205 0 0 0 1.704 0l6.029-6.029a1 1 0 1 1 3 3l-6.029 6.029a1.205 1.205 0 0 0 0 1.704l2.296 2.296a1.205 1.205 0 0 0 1.704 0l6.365-6.367A1 1 0 0 0 8.716 4.282z M 5 8 l 4 4",                                                                                 // lucide/magnet
	iconSparkles:   "M11.017 2.814a1 1 0 0 1 1.966 0l1.051 5.558a2 2 0 0 0 1.594 1.594l5.558 1.051a1 1 0 0 1 0 1.966l-5.558 1.051a2 2 0 0 0-1.594 1.594l-1.051 5.558a1 1 0 0 1-1.966 0l-1.051-5.558a2 2 0 0 0-1.594-1.594l-5.558-1.051a1 1 0 0 1 0-1.966l5.558-1.051a2 2 0 0 0 1.594-1.594z M20 2v4 M22 4h-4 M 2 20 a 2 2 0 1 0 4 0 a 2 2 0 1 0 -4 0 Z", // lucide/sparkles

}

// iconCache holds the icons parsed from their path data, once.
var iconCache struct {
	once  sync.Once
	paths [iconCount]*ui.Path
}

// path returns the outline of the icon, parsed the first time it is drawn.
func (i icon) path() *ui.Path {
	iconCache.once.Do(func() {
		for n, d := range iconData {
			if d == "" {
				continue
			}
			iconCache.paths[n] = ui.MustParsePath(d)
		}
	})
	if i >= iconCount {
		return nil
	}
	return iconCache.paths[i]
}

const (
	toolbarIconSide    = 20
	toolbarIconColumns = 6
	toolbarIconScale   = 2
)

var toolbarIcons = sync.OnceValue(func() *ui.Bitmap {
	width := toolbarIconSide * toolbarIconColumns
	height := toolbarIconSide * ((int(iconCount) + toolbarIconColumns - 1) / toolbarIconColumns)
	return ui.NewBitmap(ui.Render(func(c *ui.Context) {
		theme := *c.Theme()
		theme.Background = ui.Transparent
		c.SetTheme(&theme)
		ui.Box(c).Fill().Draw(func(p *ui.Painter, _ ui.Rect) {
			for glyph := icon(0); glyph < iconCount; glyph++ {
				cell := toolbarIconCell(glyph, 1)
				paintIconSized(p, cell, glyph, ui.RGB(255, 255, 255), 18)
			}
		})
	}, width, height, toolbarIconScale))
})

func toolbarIconCell(glyph icon, scale float32) ui.Rect {
	side := toolbarIconSide * scale
	return ui.Rect{X: float32(glyph%toolbarIconColumns) * side, Y: float32(glyph/toolbarIconColumns) * side, W: side, H: side}
}

func paintToolbarIcon(p *ui.Painter, rect ui.Rect, glyph icon, color ui.Color) {
	side := min(toolbarIconSide, rect.W, rect.H)
	dst := ui.Rect{X: rect.X + (rect.W-side)/2, Y: rect.Y + (rect.H-side)/2, W: side, H: side}
	p.ImageRegion(toolbarIcons(), toolbarIconCell(glyph, toolbarIconScale), dst, ui.ImageOptions{Tint: color})
}

// paintIcon draws an icon centered in r, grown to the smaller side of the
// box and stroked two units of its own grid wide, which is Lucide's weight
// at the sizes the toolbar uses.
func paintIcon(p *ui.Painter, r ui.Rect, i icon, c ui.Color) {
	path := i.path()
	if path == nil {
		return
	}
	size := min(r.W, r.H) * (17.0 / 24) // the drawing, less Lucide's margin
	s := size / 24
	p.Transform(ui.Scaling(s, s).Then(ui.Translation(r.X+(r.W-size)/2, r.Y+(r.H-size)/2)), 0, 0, func() {
		p.StrokePath(path, 2, c)
	})
}

// paintIconSized draws an icon at a size of its own, centered in r.
func paintIconSized(p *ui.Painter, r ui.Rect, i icon, c ui.Color, size float32) {
	path := i.path()
	if path == nil {
		return
	}
	s := size / 24
	p.Transform(ui.Scaling(s, s).Then(ui.Translation(r.X+(r.W-size)/2, r.Y+(r.H-size)/2)), 0, 0, func() {
		p.StrokePath(path, 2, c)
	})
}

// toolIcon returns the icon of a tool.
func toolIcon(t tool) icon {
	switch t {
	case toolRect:
		return iconRect
	case toolEllipse:
		return iconEllipse
	case toolArrow:
		return iconArrow
	case toolPen:
		return iconPen
	case toolMarker:
		return iconMarker
	case toolText:
		return iconText
	case toolMosaic:
		return iconMosaic
	case toolNumber:
		return iconNumber
	case toolEraser:
		return iconEraser
	case toolLine:
		return iconLine
	case toolPolyline:
		return iconPolyline
	case toolBlur:
		return iconBlur
	case toolLens:
		return iconEllipse
	case toolSticker:
		return iconStar
	case toolWatermark:
		return iconWatermark
	case toolRepair:
		return iconSparkles
	case toolRedact:
		return iconRect
	}
	return iconSelect
}

// toolKey returns the key that picks a tool, as the hint and the tooltips
// show it.
func toolKey(t tool) string {
	switch t {
	case toolRect:
		return "R"
	case toolEllipse:
		return "O"
	case toolArrow:
		return "⇧A"
	case toolPen:
		return "P"
	case toolMarker:
		return "H"
	case toolText:
		return "T"
	case toolMosaic:
		return "M"
	case toolNumber:
		return "N"
	case toolEraser:
		return "E"
	case toolLine:
		return "L"
	case toolPolyline:
		return "K"
	case toolBlur:
		return "G"
	case toolLens:
		return "J"
	case toolSticker:
		return "B"
	case toolWatermark:
		return "Y"
	case toolRepair:
		return "I"
	case toolRedact:
		return "⇧R"
	}
	return "Esc"
}
