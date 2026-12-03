package main

import (
	"fmt"
	"os"
	"time"
)

func demoCommand(args []string) int {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Println("Usage: fernsicht demo\nOpen the viewer link or scan the QR code to watch a one-minute demo.")
		return 0
	}
	if len(args) != 0 {
		fmt.Fprintln(os.Stderr, "Usage: fernsicht demo")
		return 2
	}

	executable, err := os.Executable()
	if err != nil {
		fmt.Fprintf(os.Stderr, "fernsicht: could not start demo: %v\n", err)
		return 1
	}
	return runCommand([]string{
		"--strict", "--no-pty", "--qr", "--label", "Fernsicht demo",
		"--", executable, "__demo-worker",
	})
}

func runDemoWorker() {
	const steps = 30
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	fmt.Printf("__fernsicht__ progress 0/%d steps\n", steps)
	for step := 1; step <= steps; step++ {
		<-ticker.C
		fmt.Printf("__fernsicht__ progress %d/%d steps\n", step, steps)
	}
}
