package app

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
	iconCheck
	iconStar
	iconHeart
	iconWarning
	iconBubble
	iconWatermark
	iconPrivacy
	iconScroll
	iconZoomIn
	iconEyeOff
	iconWandSparkles
	iconFolderDown
	iconEllipsis
	iconSticker
	iconCheckCheck
	iconArrowUp
	iconArrowDown
	iconImage
	iconMaximize
	iconImageSparkles
	iconCount
)

// iconData is the outline of each icon, as SVG path data in its 24×24 box,
// from https://lucide.dev — see lucide-static's ISC license.
var iconData = [iconCount]string{
	iconLine:          "M22 2L2 22",                                                                                                                                                                                                                                                                                                                                                                   // lucide/slash
	iconPolyline:      "M22 12h-2.48a2 2 0 0 0-1.93 1.46l-2.35 8.36a.25.25 0 0 1-.48 0L9.24 2.18a.25.25 0 0 0-.48 0l-2.35 8.36A2 2 0 0 1 4.49 12H2",                                                                                                                                                                                                                                                   // lucide/activity
	iconBlur:          "M8 9a7 7 0 1 0 14 0a7 7 0 1 0-14 0Z M2 15a7 7 0 1 0 14 0a7 7 0 1 0-14 0Z",                                                                                                                                                                                                                                                                                                     // lucide/blend
	iconDimensions:    "M12 3H5a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2v-7 M14 15H9v-5 M16 3h5v5 M21 3L9 15",                                                                                                                                                                                                                                                                                  // lucide/scaling
	iconCheck:         "M20 6L9 17l-5-5",                                                                                                                                                                                                                                                                                                                                                              // lucide/check
	iconStar:          "M11.525 2.295a.53.53 0 0 1 .95 0l2.31 4.679a2.123 2.123 0 0 0 1.595 1.16l5.166.756a.53.53 0 0 1 .294.904l-3.736 3.638a2.123 2.123 0 0 0-.611 1.878l.882 5.14a.53.53 0 0 1-.771.56l-4.618-2.428a2.122 2.122 0 0 0-1.973 0L6.396 21.01a.53.53 0 0 1-.77-.56l.881-5.139a2.122 2.122 0 0 0-.611-1.879L2.16 9.795a.53.53 0 0 1 .294-.906l5.165-.755a2.122 2.122 0 0 0 1.597-1.16z", // lucide/star
	iconHeart:         "M2 9.5a5.5 5.5 0 0 1 9.591-3.676.56.56 0 0 0 .818 0A5.49 5.49 0 0 1 22 9.5c0 2.29-1.5 4-3 5.5l-5.492 5.313a2 2 0 0 1-3 .019L5 15c-1.5-1.5-3-3.2-3-5.5",                                                                                                                                                                                                                        // lucide/heart
	iconWarning:       "M21.73 18l-8-14a2 2 0 0 0-3.48 0l-8 14A2 2 0 0 0 4 21h16a2 2 0 0 0 1.73-3 M12 9v4 M12 17h.01",                                                                                                                                                                                                                                                                                 // lucide/triangle-alert
	iconBubble:        "M22 17a2 2 0 0 1-2 2H6.828a2 2 0 0 0-1.414.586l-2.202 2.202A.71.71 0 0 1 2 21.286V5a2 2 0 0 1 2-2h16a2 2 0 0 1 2 2z M7 11h10 M7 15h6 M7 7h8",                                                                                                                                                                                                                                  // lucide/message-square-text
	iconWatermark:     "M14 13V8.5C14 7 15 7 15 5a3 3 0 0 0-6 0c0 2 1 2 1 3.5V13 M20 15.5a2.5 2.5 0 0 0-2.5-2.5h-11A2.5 2.5 0 0 0 4 15.5V17a1 1 0 0 0 1 1h14a1 1 0 0 0 1-1z M5 22h14",                                                                                                                                                                                                                 // lucide/stamp
	iconPrivacy:       "M20 13c0 5-3.5 7.5-7.66 8.95a1 1 0 0 1-.67-.01C7.5 20.5 4 18 4 13V6a1 1 0 0 1 1-1c2 0 4.5-1.2 6.24-2.72a1.17 1.17 0 0 1 1.52 0C14.51 3.81 17 5 19 5a1 1 0 0 1 1 1z M9 12l2 2 4-4",                                                                                                                                                                                             // lucide/shield-check
	iconScroll:        "M15 12h-5 M15 8h-5 M19 17V5a2 2 0 0 0-2-2H4 M8 21h12a2 2 0 0 0 2-2v-1a1 1 0 0 0-1-1H11a1 1 0 0 0-1 1v1a2 2 0 1 1-4 0V5a2 2 0 1 0-4 0v2a1 1 0 0 0 1 1h3",                                                                                                                                                                                                                       // lucide/scroll-text
	iconZoomIn:        "M3 11a8 8 0 1 0 16 0a8 8 0 1 0-16 0Z M21 21L16.65 16.65 M11 8v6 M8 11h6",                                                                                                                                                                                                                                                                                                      // lucide/zoom-in
	iconEyeOff:        "M10.733 5.076a10.744 10.744 0 0 1 11.205 6.575 1 1 0 0 1 0 .696 10.747 10.747 0 0 1-1.444 2.49 M14.084 14.158a3 3 0 0 1-4.242-4.242 M17.479 17.499a10.75 10.75 0 0 1-15.417-5.151 1 1 0 0 1 0-.696 10.75 10.75 0 0 1 4.446-5.143 M2 2l20 20",                                                                                                                                  // lucide/eye-off
	iconWandSparkles:  "M21.64 3.64l-1.28-1.28a1.21 1.21 0 0 0-1.72 0L2.36 18.64a1.21 1.21 0 0 0 0 1.72l1.28 1.28a1.2 1.2 0 0 0 1.72 0L21.64 5.36a1.2 1.2 0 0 0 0-1.72 M14 7l3 3 M5 6v4 M19 14v4 M10 2v2 M7 8H3 M21 16h-4 M11 3H9",                                                                                                                                                                    // lucide/wand-sparkles
	iconFolderDown:    "M20 20a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.9a2 2 0 0 1-1.69-.9L9.6 3.9A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2Z M12 10v6 M15 13l-3 3-3-3",                                                                                                                                                                                                                              // lucide/folder-down
	iconEllipsis:      "M11 12a1 1 0 1 0 2 0a1 1 0 1 0-2 0Z M18 12a1 1 0 1 0 2 0a1 1 0 1 0-2 0Z M4 12a1 1 0 1 0 2 0a1 1 0 1 0-2 0Z",                                                                                                                                                                                                                                                                   // lucide/ellipsis
	iconSticker:       "M21 9a2.4 2.4 0 0 0-.706-1.706l-3.588-3.588A2.4 2.4 0 0 0 15 3H5a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2z M15 3v5a1 1 0 0 0 1 1h5 M8 13h.01 M16 13h.01 M10 16s.8 1 2 1c1.3 0 2-1 2-1",                                                                                                                                                                                 // lucide/sticker
	iconCheckCheck:    "M18 6L7 17l-5-5 M22 10l-7.5 7.5L13 16",                                                                                                                                                                                                                                                                                                                                        // lucide/check-check
	iconArrowUp:       "M5 12l7-7 7 7 M12 19V5",                                                                                                                                                                                                                                                                                                                                                       // lucide/arrow-up
	iconArrowDown:     "M12 5v14 M19 12l-7 7-7-7",                                                                                                                                                                                                                                                                                                                                                     // lucide/arrow-down
	iconImage:         "M5 3h14a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2Z M9 7a2 2 0 1 0 0 4a2 2 0 1 0 0-4Z M21 15l-3.086-3.086a2 2 0 0 0-2.828 0L6 21",                                                                                                                                                                                                                         // lucide/image
	iconMaximize:      "M8 3H5a2 2 0 0 0-2 2v3 M21 8V5a2 2 0 0 0-2-2h-3 M3 16v3a2 2 0 0 0 2 2h3 M16 21h3a2 2 0 0 0 2-2v-3",                                                                                                                                                                                                                                                                            // lucide/maximize
	iconImageSparkles: "M13 3h2 M14 2v2 M18 6h4 M20 4v4 M21 11.873V19a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4 M6 21l9.086-9.086a2 2 0 0 1 2.828 0L21 15 M9 7a2 2 0 1 0 0 4a2 2 0 1 0 0-4Z",                                                                                                                                                                                                    // lucide/image-sparkles
	iconSelect:        "M4.037 4.688a.495.495 0 0 1 .651-.651l16 6.5a.5.5 0 0 1-.063.947l-6.124 1.58a2 2 0 0 0-1.438 1.435l-1.579 6.126a.5.5 0 0 1-.947.063z",                                                                                                                                                                                                                                         // lucide/mouse-pointer-2
	iconRect:          "M 5 3 h 14 a 2 2 0 0 1 2 2 v 14 a 2 2 0 0 1 -2 2 h -14 a 2 2 0 0 1 -2 -2 v -14 a 2 2 0 0 1 2 -2 Z",                                                                                                                                                                                                                                                                            // lucide/square
	iconEllipse:       "M 2 12 a 10 10 0 1 0 20 0 a 10 10 0 1 0 -20 0 Z",                                                                                                                                                                                                                                                                                                                              // lucide/circle
	iconArrow:         "M13 5H19V11 M19 5L5 19",                                                                                                                                                                                                                                                                                                                                                       // lucide/move-up-right
	iconPen:           "M21.174 6.812a1 1 0 0 0-3.986-3.987L3.842 16.174a2 2 0 0 0-.5.83l-1.321 4.352a.5.5 0 0 0 .623.622l4.353-1.32a2 2 0 0 0 .83-.497z M 15 5 l 4 4",                                                                                                                                                                                                                                // lucide/pencil
	iconMarker:        "M 9 11 l -6 6v3h9l3-3 M 22 12 l -4.6 4.6a2 2 0 0 1-2.8 0l-5.2-5.2a2 2 0 0 1 0-2.8L14 4",                                                                                                                                                                                                                                                                                       // lucide/highlighter
	iconText:          "M12 4v16 M4 7V5a1 1 0 0 1 1-1h14a1 1 0 0 1 1 1v2 M9 20h6",                                                                                                                                                                                                                                                                                                                     // lucide/type
	iconMosaic:        "M12 3v18 M3 12h18 M 5 3 h 14 a 2 2 0 0 1 2 2 v 14 a 2 2 0 0 1 -2 2 h -14 a 2 2 0 0 1 -2 -2 v -14 a 2 2 0 0 1 2 -2 Z",                                                                                                                                                                                                                                                          // lucide/grid-2x2
	iconNumber:        "M11 5h10 M11 12h10 M11 19h10 M4 4h1v5 M4 9h2 M6.5 20H3.4c0-1 2.6-1.925 2.6-3.5a1.5 1.5 0 0 0-2.6-1.02",                                                                                                                                                                                                                                                                        // lucide/list-ordered
	iconEraser:        "M21 21H8a2 2 0 0 1-1.42-.587l-3.994-3.999a2 2 0 0 1 0-2.828l10-10a2 2 0 0 1 2.829 0l5.999 6a2 2 0 0 1 0 2.828L12.834 21 M 5.082 11.09 l 8.828 8.828",                                                                                                                                                                                                                          // lucide/eraser
	iconUndo:          "M9 14 4 9l5-5 M4 9h10.5a5.5 5.5 0 0 1 5.5 5.5a5.5 5.5 0 0 1-5.5 5.5H11",                                                                                                                                                                                                                                                                                                       // lucide/undo-2
	iconRedo:          "M 15 14 l 5 -5 -5 -5 M20 9H9.5A5.5 5.5 0 0 0 4 14.5A5.5 5.5 0 0 0 9.5 20H13",                                                                                                                                                                                                                                                                                                  // lucide/redo-2
	iconCopy:          "M 10 8 h 10 a 2 2 0 0 1 2 2 v 10 a 2 2 0 0 1 -2 2 h -10 a 2 2 0 0 1 -2 -2 v -10 a 2 2 0 0 1 2 -2 Z M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2",                                                                                                                                                                                                                   // lucide/copy
	iconSave:          "M12 15V3 M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4 M 7 10 l 5 5 5 -5",                                                                                                                                                                                                                                                                                                         // lucide/download
	iconPin:           "M12 17v5 M9 10.76a2 2 0 0 1-1.11 1.79l-1.78.9A2 2 0 0 0 5 15.24V16a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1v-.76a2 2 0 0 0-1.11-1.79l-1.78-.9A2 2 0 0 1 15 10.76V7a1 1 0 0 1 1-1 2 2 0 0 0 0-4H8a2 2 0 0 0 0 4 1 1 0 0 1 1 1z",                                                                                                                                                          // lucide/pin
	iconRecognize:     "M3 7V5a2 2 0 0 1 2-2h2 M17 3h2a2 2 0 0 1 2 2v2 M21 17v2a2 2 0 0 1-2 2h-2 M7 21H5a2 2 0 0 1-2-2v-2 M7 8h8 M7 12h10 M7 16h6",                                                                                                                                                                                                                                                    // lucide/scan-text
	iconClose:         "M18 6 6 18 M 6 6 l 12 12",                                                                                                                                                                                                                                                                                                                                                     // lucide/x
	iconRotate:        "M21 12a9 9 0 1 1-9-9c2.52 0 4.93 1 6.74 2.74L21 8 M21 3v5h-5",                                                                                                                                                                                                                                                                                                                 // lucide/rotate-cw
	iconRounded:       "M12 3c7.2 0 9 1.8 9 9s-1.8 9-9 9-9-1.8-9-9 1.8-9 9-9",                                                                                                                                                                                                                                                                                                                         // lucide/squircle
	iconSharp:         "M 5 3 h 14 a 2 2 0 0 1 2 2 v 14 a 2 2 0 0 1 -2 2 h -14 a 2 2 0 0 1 -2 -2 v -14 a 2 2 0 0 1 2 -2 Z",                                                                                                                                                                                                                                                                            // lucide/square
	iconSnap:          "M 12 15 l 4 4 M2.352 10.648a1.205 1.205 0 0 0 0 1.704l2.296 2.296a1.205 1.205 0 0 0 1.704 0l6.029-6.029a1 1 0 1 1 3 3l-6.029 6.029a1.205 1.205 0 0 0 0 1.704l2.296 2.296a1.205 1.205 0 0 0 1.704 0l6.365-6.367A1 1 0 0 0 8.716 4.282z M 5 8 l 4 4",                                                                                                                            // lucide/magnet
	iconSparkles:      "M11.017 2.814a1 1 0 0 1 1.966 0l1.051 5.558a2 2 0 0 0 1.594 1.594l5.558 1.051a1 1 0 0 1 0 1.966l-5.558 1.051a2 2 0 0 0-1.594 1.594l-1.051 5.558a1 1 0 0 1-1.966 0l-1.051-5.558a2 2 0 0 0-1.594-1.594l-5.558-1.051a1 1 0 0 1 0-1.966l5.558-1.051a2 2 0 0 0 1.594-1.594z M20 2v4 M22 4h-4 M 2 20 a 2 2 0 1 0 4 0 a 2 2 0 1 0 -4 0 Z",                                            // lucide/sparkles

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
		return iconZoomIn
	case toolSticker:
		return iconSticker
	case toolWatermark:
		return iconWatermark
	case toolRepair:
		return iconWandSparkles
	case toolRedact:
		return iconEyeOff
	}
	return iconSelect
}
