package main

import "testing"

func TestDefaultLabel(t *testing.T) {
	cases := []struct {
		name     string
		explicit string
		args     []string
		want     string
	}{
		{"explicit wins", "mine", []string{"x"}, "mine"},
		{"joined", "", []string{"python", "train.py"}, "python train.py"},
		{"multi-line python -c collapses", "", []string{"python3", "-c", "import time,sys\nfor i in range(30):\n    print(i)\n\tsys.exit(1)"},
			"python3 -c import time,sys for i in range(30): print(i) s..."},
		{"long is cut to 60", "", []string{"echo", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},
			"echo aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa..."},
		{"cut keeps utf-8 valid", "", []string{"echo", "ééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééé"},
			"echo éééééééééééééééééééééééééééééééééééééééééééééééééééé..."},
	}
	for _, tc := range cases {
		if got := defaultLabel(tc.explicit, tc.args); got != tc.want {
			t.Errorf("%s: got %q want %q", tc.name, got, tc.want)
		}
	}
}
