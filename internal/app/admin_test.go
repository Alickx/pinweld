package app

import "testing"

func TestAdminWaitPIDArg(t *testing.T) {
	for _, test := range []struct {
		args []string
		pid  int
	}{
		{[]string{"--wait-for-pid", "42"}, 42},
		{[]string{"--wait-for-pid", "42", "file.png"}, 42},
		{[]string{"--wait-for-pid", "7", "--wait-for-pid", "9"}, 9},
		{[]string{"--wait-for-pid"}, 0},
		{[]string{"--wait-for-pid", "x"}, 0},
		{[]string{"--wait-for-pid", "0"}, 0},
		{[]string{"--other", "1"}, 0},
	} {
		if got := adminWaitPIDArg(test.args); got != test.pid {
			t.Errorf("adminWaitPIDArg(%v) = %d, want %d", test.args, got, test.pid)
		}
	}
}

func TestAdminTaskArgs(t *testing.T) {
	create := adminTaskCreateArgs(`C:\Program Files\Pinweld\Pinweld.exe`)
	want := []string{"/Create", "/F", "/SC", "ONLOGON", "/RL", "HIGHEST", "/IT",
		"/TN", "Pinweld (Run As Admin)", "/TR", `'C:\Program Files\Pinweld\Pinweld.exe'`}
	if len(create) != len(want) {
		t.Fatalf("create args = %q, want %q", create, want)
	}
	for i := range want {
		if create[i] != want[i] {
			t.Fatalf("create args = %q, want %q", create, want)
		}
	}
	if del := adminTaskDeleteArgs(); len(del) != 4 || del[3] != "Pinweld (Run As Admin)" {
		t.Fatalf("delete args = %q", del)
	}
	if query := adminTaskQueryArgs(); len(query) != 3 || query[2] != "Pinweld (Run As Admin)" {
		t.Fatalf("query args = %q", query)
	}
}
