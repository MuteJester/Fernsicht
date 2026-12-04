package wrap

import (
	"fmt"
	"io"
	"testing"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/parse"
)

// A pipeline that prints one "N of M steps" line every 12 s, between
// noise lines, must show progress from its second step on.
func TestPumpSlowSteps(t *testing.T) {
	clock := time.Unix(0, 0)
	old := nowFunc
	nowFunc = func() time.Time { return clock }
	defer func() { nowFunc = old }()

	var ns []int
	p := &Pump{
		Forward:    io.Discard,
		Registry:   parse.NewRegistry(),
		Confidence: parse.NewConfidence(parse.ConfidenceConfig{}),
		OnTick: func(tk parse.Tick) {
			if tk.Total != 20 {
				t.Errorf("tick total = %d, want 20", tk.Total)
			}
			ns = append(ns, tk.N)
		},
	}
	for i := 1; i <= 5; i++ {
		for n := 0; n < 30; n++ {
			fmt.Fprintf(p, "[M::mem_process_seqs] Processed %d reads in 0.800 CPU sec\n", (n+1)*40000)
		}
		clock = clock.Add(12 * time.Second)
		fmt.Fprintf(p, "%d of 20 steps (%d%%) done\n", i, i*5)
	}
	p.Flush()
	if fmt.Sprint(ns) != "[2 3 4 5]" {
		t.Errorf("ticks N = %v, want [2 3 4 5]", ns)
	}
}
