package app

import (
	"slices"

	"pinweld/internal/platform"
)

// toolbarID stably identifies a configurable capture toolbar item in prefs.json.
type toolbarID string

const (
	tbiSelect    toolbarID = "tool.select"
	tbiRect      toolbarID = "tool.rect"
	tbiEllipse   toolbarID = "tool.ellipse"
	tbiArrow     toolbarID = "tool.arrow"
	tbiLine      toolbarID = "tool.line"
	tbiPolyline  toolbarID = "tool.polyline"
	tbiPen       toolbarID = "tool.pen"
	tbiMarker    toolbarID = "tool.marker"
	tbiText      toolbarID = "tool.text"
	tbiMosaic    toolbarID = "tool.mosaic"
	tbiBlur      toolbarID = "tool.blur"
	tbiLens      toolbarID = "tool.lens"
	tbiNumber    toolbarID = "tool.number"
	tbiEraser    toolbarID = "tool.eraser"
	tbiSticker   toolbarID = "tool.sticker"
	tbiWatermark toolbarID = "tool.watermark"
	tbiRepair    toolbarID = "tool.repair"
	tbiRedact    toolbarID = "tool.redact"

	tbiInsertImage toolbarID = "board.insert-image"
	tbiFitBoard    toolbarID = "board.fit"

	tbiUndo    toolbarID = "edit.undo"
	tbiRedo    toolbarID = "edit.redo"
	tbiSnap    toolbarID = "edit.snap"
	tbiPrivacy toolbarID = "edit.privacy"

	tbiDimensions toolbarID = "output.dimensions"
	tbiScroll     toolbarID = "output.scroll"
	tbiRecognize  toolbarID = "output.recognize"
	tbiPin        toolbarID = "output.pin"
	tbiSave       toolbarID = "output.save"
	tbiQuickSave  toolbarID = "output.quick-save"
	tbiPrint      toolbarID = "output.print"
	tbiRounded    toolbarID = "output.rounded"
	tbiCopy       toolbarID = "output.copy"
	tbiApply      toolbarID = "output.apply-project"
)

type toolbarGroup uint8

const (
	tbGroupTools toolbarGroup = iota
	tbGroupEdit
	tbGroupPrivacy
	tbGroupCapture
	tbGroupOutput
	tbGroupPrimary
)

// retiredToolbarIDs are toolbar IDs an earlier build saved that this one no
// longer offers; they are dropped from prefs instead of being kept as
// unknown IDs of a future build.
var retiredToolbarIDs = map[toolbarID]bool{
	"action.close": true,
}

type toolbarEntry struct {
	id        toolbarID
	tool      tool
	action    tbAction
	group     toolbarGroup
	defaultOn bool
	mandatory bool
	settings  bool
}

type toolbarContext struct {
	pinned     bool
	project    bool
	whiteboard bool
}

// toolbarCatalog lists every capture toolbar item in its canonical display order.
var toolbarCatalog = [...]toolbarEntry{
	{id: tbiSelect, tool: toolSelect, action: actTool, group: tbGroupTools, defaultOn: true, mandatory: true, settings: true},
	{id: tbiRect, tool: toolRect, action: actTool, group: tbGroupTools, defaultOn: true, settings: true},
	{id: tbiEllipse, tool: toolEllipse, action: actTool, group: tbGroupTools, defaultOn: true, settings: true},
	{id: tbiArrow, tool: toolArrow, action: actTool, group: tbGroupTools, defaultOn: true, settings: true},
	{id: tbiLine, tool: toolLine, action: actTool, group: tbGroupTools, settings: true},
	{id: tbiPolyline, tool: toolPolyline, action: actTool, group: tbGroupTools, settings: true},
	{id: tbiPen, tool: toolPen, action: actTool, group: tbGroupTools, defaultOn: true, settings: true},
	{id: tbiMarker, tool: toolMarker, action: actTool, group: tbGroupTools, defaultOn: true, settings: true},
	{id: tbiText, tool: toolText, action: actTool, group: tbGroupTools, defaultOn: true, settings: true},
	{id: tbiMosaic, tool: toolMosaic, action: actTool, group: tbGroupTools, defaultOn: true, settings: true},
	{id: tbiBlur, tool: toolBlur, action: actTool, group: tbGroupTools, settings: true},
	{id: tbiLens, tool: toolLens, action: actTool, group: tbGroupTools, settings: true},
	{id: tbiNumber, tool: toolNumber, action: actTool, group: tbGroupTools, settings: true},
	{id: tbiEraser, tool: toolEraser, action: actTool, group: tbGroupTools, defaultOn: true, settings: true},
	{id: tbiSticker, tool: toolSticker, action: actTool, group: tbGroupTools, settings: true},
	{id: tbiWatermark, tool: toolWatermark, action: actTool, group: tbGroupTools, settings: true},
	{id: tbiRepair, tool: toolRepair, action: actTool, group: tbGroupTools, settings: true},
	{id: tbiRedact, tool: toolRedact, action: actTool, group: tbGroupTools, settings: true},
	{id: tbiInsertImage, action: actInsertImage, group: tbGroupTools, settings: false},

	{id: tbiUndo, action: actUndo, group: tbGroupEdit, defaultOn: true, settings: true},
	{id: tbiRedo, action: actRedo, group: tbGroupEdit, defaultOn: true, settings: true},
	{id: tbiSnap, action: actSnap, group: tbGroupEdit, settings: true},
	{id: tbiPrivacy, action: actPrivacy, group: tbGroupPrivacy, defaultOn: true, settings: true},

	{id: tbiDimensions, action: actDimensions, group: tbGroupCapture, settings: true},
	{id: tbiScroll, action: actScroll, group: tbGroupCapture, settings: true},

	{id: tbiApply, action: actApplyProject, group: tbGroupOutput, defaultOn: true, mandatory: true, settings: false},
	{id: tbiFitBoard, action: actFitBoard, group: tbGroupOutput, settings: false},
	{id: tbiRecognize, action: actRecognize, group: tbGroupOutput, defaultOn: true, settings: true},
	{id: tbiPin, action: actPin, group: tbGroupOutput, defaultOn: true, settings: true},
	{id: tbiSave, action: actSave, group: tbGroupOutput, defaultOn: true, settings: true},
	{id: tbiQuickSave, action: actQuickSave, group: tbGroupOutput, settings: true},
	{id: tbiPrint, action: actPrint, group: tbGroupOutput, settings: true},
	{id: tbiRounded, action: actRoundedCapture, group: tbGroupOutput, settings: true},
	{id: tbiCopy, action: actCopy, group: tbGroupPrimary, defaultOn: true, mandatory: true, settings: true},
}

func (g toolbarGroup) categoryLabel() string {
	switch g {
	case tbGroupTools:
		return "标注"
	case tbGroupEdit, tbGroupPrivacy:
		return "辅助"
	default:
		return "输出"
	}
}

func (e toolbarEntry) label() string {
	if e.action == actTool {
		return e.tool.label()
	}
	return (tbItem{action: e.action}).label()
}

func (e toolbarEntry) icon() icon {
	if e.action == actTool {
		return toolIcon(e.tool)
	}
	return actionIcon(e.action)
}

func (e toolbarEntry) supported() bool {
	if e.id == tbiPrint {
		return platform.PrintSupported()
	}
	return true
}

func (e toolbarEntry) available(ctx toolbarContext) bool {
	if !e.supported() {
		return false
	}
	switch e.id {
	case tbiApply:
		return ctx.pinned
	case tbiInsertImage, tbiFitBoard:
		return ctx.whiteboard
	case tbiDimensions, tbiScroll:
		return !ctx.pinned && !ctx.project
	case tbiRecognize, tbiPin, tbiSave, tbiQuickSave, tbiRounded, tbiCopy:
		return !ctx.pinned
	default:
		return true
	}
}

func toolbarEntryByID(id toolbarID) (toolbarEntry, bool) {
	for _, entry := range toolbarCatalog {
		if entry.id == id {
			return entry, true
		}
	}
	return toolbarEntry{}, false
}

func defaultToolbarOrder() []toolbarID {
	out := make([]toolbarID, 0, len(toolbarCatalog))
	for _, entry := range toolbarCatalog {
		if entry.settings && entry.defaultOn {
			out = append(out, entry.id)
		}
	}
	return out
}

func allToolbarOrder() []toolbarID {
	out := make([]toolbarID, 0, len(toolbarCatalog))
	for _, entry := range toolbarCatalog {
		if entry.settings && entry.supported() {
			out = append(out, entry.id)
		}
	}
	return out
}

func defaultToolbarItems() []string {
	ids := defaultToolbarOrder()
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = string(id)
	}
	return out
}

func allToolbarItems() []string {
	ids := allToolbarOrder()
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = string(id)
	}
	return out
}

func ensureMandatoryOrder(order []toolbarID) []toolbarID {
	out := make([]toolbarID, 0, len(order)+2)
	if !slices.Contains(order, tbiSelect) {
		out = append(out, tbiSelect)
	}
	for _, id := range order {
		if id != tbiCopy {
			out = append(out, id)
		}
	}
	return append(out, tbiCopy)
}

func toolbarOrder(raw []string) []toolbarID {
	if len(raw) == 0 {
		return defaultToolbarOrder()
	}
	out := make([]toolbarID, 0, len(raw)+3)
	seen := make(map[toolbarID]bool, len(raw))
	for _, value := range raw {
		id := toolbarID(value)
		if entry, ok := toolbarEntryByID(id); ok && entry.settings && entry.supported() && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return ensureMandatoryOrder(out)
}

func toolbarSelection(raw []string) map[toolbarID]bool {
	order := toolbarOrder(raw)
	sel := make(map[toolbarID]bool, len(order))
	for _, id := range order {
		sel[id] = true
	}
	return sel
}

func normalizeToolbarItems(raw []string) []string {
	if len(raw) == 0 {
		return nil
	}
	order := make([]toolbarID, 0, len(raw)+3)
	seen := make(map[toolbarID]bool, len(raw))
	var unknown []string
	seenUnknown := make(map[string]bool)
	for _, value := range raw {
		if value == "" {
			continue
		}
		if retiredToolbarIDs[toolbarID(value)] {
			continue
		}
		id := toolbarID(value)
		if entry, ok := toolbarEntryByID(id); ok {
			if entry.settings && !seen[id] {
				seen[id] = true
				order = append(order, id)
			}
			continue
		}
		if !seenUnknown[value] {
			seenUnknown[value] = true
			unknown = append(unknown, value)
		}
	}
	order = ensureMandatoryOrder(order)
	out := make([]string, len(order), len(order)+len(unknown))
	for i, id := range order {
		out[i] = string(id)
	}
	if len(unknown) == 0 && slices.Equal(out, defaultToolbarItems()) {
		return nil
	}
	return append(out, unknown...)
}

func encodeToolbarOrder(order []toolbarID, previous []string) []string {
	clean := make([]toolbarID, 0, len(order)+3)
	seen := make(map[toolbarID]bool, len(order))
	for _, id := range order {
		if entry, ok := toolbarEntryByID(id); ok && entry.settings && !seen[id] {
			seen[id] = true
			clean = append(clean, id)
		}
	}
	clean = ensureMandatoryOrder(clean)
	var unknown []string
	seenUnknown := make(map[string]bool)
	for _, value := range previous {
		if value == "" {
			continue
		}
		if retiredToolbarIDs[toolbarID(value)] {
			continue
		}
		if _, ok := toolbarEntryByID(toolbarID(value)); !ok && !seenUnknown[value] {
			seenUnknown[value] = true
			unknown = append(unknown, value)
		}
	}
	out := make([]string, len(clean), len(clean)+len(unknown))
	for i, id := range clean {
		out[i] = string(id)
	}
	if len(unknown) == 0 && slices.Equal(out, defaultToolbarItems()) {
		return nil
	}
	return append(out, unknown...)
}

func moveToolbarItem(order []toolbarID, from, to int) []toolbarID {
	if from < 0 || from >= len(order) || to < 0 || to >= len(order) || from == to {
		return order
	}
	next := slices.Clone(order)
	item := next[from]
	next = slices.Delete(next, from, from+1)
	next = slices.Insert(next, to, item)
	if at := slices.Index(next, tbiCopy); at >= 0 && at != len(next)-1 {
		next = append(slices.Delete(next, at, at+1), tbiCopy)
	}
	return next
}

func addToolbarItem(order []toolbarID, id toolbarID) []toolbarID {
	entry, ok := toolbarEntryByID(id)
	if !ok || !entry.settings || slices.Contains(order, id) {
		return order
	}
	next := slices.Clone(order)
	if len(next) > 0 && next[len(next)-1] == tbiCopy {
		return slices.Insert(next, len(next)-1, id)
	}
	return append(next, id)
}

func removeToolbarItem(order []toolbarID, id toolbarID) []toolbarID {
	entry, ok := toolbarEntryByID(id)
	if !ok || entry.mandatory {
		return order
	}
	idx := slices.Index(order, id)
	if idx < 0 {
		return order
	}
	next := slices.Clone(order)
	return slices.Delete(next, idx, idx+1)
}

func (p *prefs) toolbarOrder() []toolbarID {
	if p == nil {
		return toolbarOrder(nil)
	}
	return toolbarOrder(p.ToolbarItems)
}

func (p *prefs) toolbarSelection() map[toolbarID]bool {
	if p == nil {
		return toolbarSelection(nil)
	}
	return toolbarSelection(p.ToolbarItems)
}

func toolbarToolID(kind tool) toolbarID {
	for _, entry := range toolbarCatalog {
		if entry.action == actTool && entry.tool == kind {
			return entry.id
		}
	}
	return ""
}
