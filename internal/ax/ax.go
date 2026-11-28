// Package ax reads the accessibility tree of a Mac: the controls inside
// windows, which the window list does not show, with their roles, their
// names and where they are on the screen.
//
// Reading the tree needs the user's permission, the one System Settings
// calls Accessibility; Authorized reports whether the app has it, and
// Request asks for it with the system's prompt.
package ax

import (
	"errors"
	"image"
	"strings"
)

// ErrUnavailable is returned where the platform has no accessibility API.
var ErrUnavailable = errors.New("ax: the platform has no accessibility API")

// Element is one node of the accessibility tree: a control, or a part of
// one, as the app that draws it describes it.
type Element struct {
	// Role is the element's role, as AXRole names it: "AXButton",
	// "AXTextField".
	Role string
	// RoleLabel is what the system calls the role, in the user's language.
	RoleLabel string
	// Title says what the element is, from its title, its description or
	// its value, in that order.
	Title string
	// Bounds is where it is, in points in screen coordinates.
	Bounds image.Rectangle
}

// Name returns what to show of the element: the kind of control it is and
// what it says.
func (e Element) Name() string {
	label := e.RoleLabel
	if label == "" {
		label = RoleName(e.Role)
	}
	title := strings.TrimSpace(e.Title)
	if r := []rune(title); len(r) > 40 {
		title = string(r[:40]) + "…"
	}
	switch {
	case title == "":
		return label
	case label == "":
		return title
	}
	return label + " " + title
}

// RoleName names the roles a system may not describe, as the app's own
// messages are written.
func RoleName(role string) string {
	switch role {
	case "AXButton":
		return "按钮"
	case "AXTextField", "AXTextArea", "AXSearchField":
		return "输入框"
	case "AXStaticText":
		return "文字"
	case "AXCheckBox":
		return "复选框"
	case "AXRadioButton":
		return "单选"
	case "AXPopUpButton", "AXMenuButton":
		return "菜单"
	case "AXMenuItem":
		return "菜单项"
	case "AXSlider":
		return "滑块"
	case "AXImage":
		return "图像"
	case "AXLink":
		return "链接"
	case "AXTabGroup":
		return "标签页"
	case "AXTable", "AXOutline":
		return "列表"
	case "AXRow":
		return "行"
	case "AXCell":
		return "单元格"
	case "AXToolbar":
		return "工具栏"
	case "AXWindow":
		return "窗口"
	case "AXGroup":
		return "区域"
	case "AXScrollArea":
		return "滚动区"
	}
	return strings.TrimPrefix(role, "AX")
}

// Supported reports whether this platform provides an accessibility API for
// inspecting controls inside other apps' windows.
func Supported() bool { return supported() }

// Authorized reports whether the app may read the accessibility tree,
// without asking.
func Authorized() bool { return authorized() }

// Request asks the system for the permission, with its prompt, and reports
// whether the app has it now. macOS counts a grant to a running app from
// its next start.
func Request() bool { return request() }

func PathAt(pid, x, y int, parents bool) []Element { return pathAt(pid, x, y, parents) }
