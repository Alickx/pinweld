//go:build darwin

package bridge

import "testing"

// TestStringOfOtherTypes covers the values an accessibility attribute holds
// that are not text: asking a number for its characters raises an
// Objective-C exception that aborts the process, which reading the control
// under the pointer did.
func TestStringOfOtherTypes(t *testing.T) {
	if err := load(); err != nil {
		t.Skipf("CoreFoundation is not available: %v", err)
	}

	// Short text comes back as a tagged pointer, long text as a plain
	// string: both are text.
	for _, want := range []string{"ok", "放大", "一个足够长的控件标题，超过标记指针的长度上限"} {
		str := NewString(want)
		if str == 0 {
			t.Fatalf("NewString(%q) gave nothing", want)
		}
		if got := String(str); got != want {
			t.Errorf("String = %q, want %q", got, want)
		}
		Release(str)
	}

	// A number is what a slider, a stepper or a text field holds.
	number := Send1(Class("NSNumber"), Sel("numberWithInt:"), 42)
	if number == 0 {
		t.Fatal("no NSNumber")
	}
	if got := String(number); got != "" {
		t.Errorf("String of a number = %q, want empty", got)
	}
}
