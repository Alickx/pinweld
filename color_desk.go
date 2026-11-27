package main

import (
	"fmt"
	"image"
	"math"
	"path/filepath"
	"slices"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const colorHistoryLimit = 24
const colorHistoryFile = "picked-colors.json"

type colorDesk struct {
	app            *app
	win            *mygo.Window
	selected       ui.Color
	format, status string
}

func (a *app) colorDeskItem() *mygo.MenuItem {
	return &mygo.MenuItem{Label: "独立取色器…", Click: func(*mygo.MenuItem, *mygo.Window) { a.openColorDesk() }}
}

func (a *app) openColorDesk() *colorDesk {
	if desk := a.colorDesk; desk != nil && desk.win != nil {
		desk.win.Show()
		desk.win.Focus()
		return desk
	}
	desk := &colorDesk{app: a, selected: palette[0], format: "HEX"}
	if len(a.colorsPicked) > 0 {
		desk.selected = a.colorsPicked[0]
	}
	a.colorDesk = desk
	desk.win = mygo.NewWindow(mygo.WindowOptions{Title: "独立取色器", Width: 440, Height: 340, MinWidth: 420, MinHeight: 320, Content: ui.View(desk.view)})
	desk.win.OnClosed(func() {
		desk.win = nil
		if a.colorDesk == desk {
			a.colorDesk = nil
		}
	})
	return desk
}

func (s *session) takeColor(o *overlay) {
	if o.shot == nil || !o.ptrKnown {
		return
	}
	px := (o.ptr.X + o.pos.X) * float32(o.shot.Display.Scale)
	py := (o.ptr.Y + o.pos.Y) * float32(o.shot.Display.Scale)
	at := image.Pt(int(math.Floor(float64(px))), int(math.Floor(float64(py))))
	if !at.In(o.shot.Image.Bounds()) {
		return
	}
	pixel := o.shot.Image.RGBAAt(at.X, at.Y)
	color := ui.RGB(pixel.R, pixel.G, pixel.B)
	a := s.app
	s.close()
	a.colorsPicked = append([]ui.Color{color}, slices.DeleteFunc(slices.Clone(a.colorsPicked), func(item ui.Color) bool { return item == color })...)
	a.colorsPicked = a.colorsPicked[:min(len(a.colorsPicked), colorHistoryLimit)]
	if a.lastRegionPath != "" {
		a.pickedWrite.save(&a.historyJobs, filepath.Join(filepath.Dir(a.lastRegionPath), colorHistoryFile), a.colorsPicked)
	}
	desk := a.openColorDesk()
	desk.selected = color
	desk.copy()
	desk.win.Invalidate()
}

func colorCode(c ui.Color, format string) string {
	switch format {
	case "RGB":
		return fmt.Sprintf("rgb(%d, %d, %d)", c.R, c.G, c.B)
	case "HSL":
		red, green, blue := float64(c.R)/255, float64(c.G)/255, float64(c.B)/255
		lo, hi := min(red, green, blue), max(red, green, blue)
		lightness, hue, saturation := (lo+hi)/2, 0.0, 0.0
		if delta := hi - lo; delta > 0 {
			saturation = delta / (1 - math.Abs(2*lightness-1))
			switch hi {
			case red:
				hue = (green - blue) / delta
			case green:
				hue = (blue-red)/delta + 2
			default:
				hue = (red-green)/delta + 4
			}
		}
		return fmt.Sprintf("hsl(%d, %d%%, %d%%)", int(math.Round(hue*60+360))%360, int(math.Round(saturation*100)), int(math.Round(lightness*100)))
	default:
		return "#" + hex2(c.R) + hex2(c.G) + hex2(c.B)
	}
}

func (d *colorDesk) copy() {
	value := colorCode(d.selected, d.format)
	mygo.Clipboard.WriteText(value)
	go mygo.Clipboard.Flush()
	d.status = "已复制 " + value
}

func (d *colorDesk) swatches(c *ui.Context, list []ui.Color, key string) {
	for start := 0; start < len(list); start += 8 {
		row := list[start:min(start+8, len(list))]
		ui.Row(c.Key(key + itoa(start))).Gap(7).Children(func() {
			for index, swatch := range row {
				label := colorCode(swatch, "HEX")
				ui.Button(c.Key(index), "").Size(36, 26).Label(label).Background(swatch).
					Border(1, c.Theme().Border).OnClick(func() { d.selected, d.status = swatch, "" })
			}
		})
	}
}

func (d *colorDesk) view(c *ui.Context) {
	ui.Column(c).Fill().Padding(14).Gap(7).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.PrimaryButton(c.Key("color-pick"), "屏幕取色").OnClick(d.app.startColorPick)
			ui.Select(c.Key("color-format"), &d.format, []string{"HEX", "RGB", "HSL"}).Width(90)
			ui.Button(c.Key("color-copy"), "复制").OnClick(d.copy)
			ui.Button(c.Key("color-pin"), "色卡贴图").OnClick(d.pin)
		})
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(56, 36).Background(d.selected).Border(1, c.Theme().Border).Radius(5)
			ui.Text(c, colorCode(d.selected, d.format)).Selectable().Bold()
		})
		ui.Text(c, "色卡").Bold()
		d.swatches(c, palette[:], "color-palette")
		ui.Text(c, "最近取色（仅本机）").Bold()
		d.swatches(c, d.app.colorsPicked, "color-history")
		ui.Text(c, d.status).FontSize(12).TextColor(c.Theme().TextMuted)
	})
}

func (d *colorDesk) pin() {
	at := mygo.Screen.CursorScreenPoint()
	scale := max(mygo.Screen.DisplayNearestPoint(at).ScaleFactor, 1)
	value, app := colorCode(d.selected, "HEX"), d.app
	go func() {
		img := renderPinText(value, float32(scale))
		mygo.RunOnMain(func() {
			if pinned := app.pinImage(img, image.Pt(at.X, at.Y), scale); pinned != nil {
				pinned.text = value
			}
		})
	}()
}
